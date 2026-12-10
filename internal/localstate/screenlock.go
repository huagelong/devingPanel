package localstate

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/pbkdf2"
)

const DefaultLockMinutes = 5

var ErrLockPassword = errors.New("invalid screen lock password")
var ErrLockNewPassword = errors.New("invalid new screen lock password")
var ErrLockInterval = errors.New("invalid screen lock interval")
var ErrLockChanged = errors.New("screen lock settings changed")

type ScreenLock struct {
	Minutes  int      `json:"minutes"`
	Salt     [16]byte `json:"salt"`
	Verifier [32]byte `json:"verifier"`
}

func validLockMinutes(minutes int) bool { return minutes >= 1 && minutes <= 1440 }

func validLockPassword(password string) bool {
	return utf8.ValidString(password) && utf8.RuneCountInString(password) >= 8 && utf8.RuneCountInString(password) <= 1024
}

func (lock ScreenLock) Matches(password string) bool {
	if lock.Minutes == 0 || !validLockPassword(password) {
		return false
	}
	key := pbkdf2.Key([]byte(password), lock.Salt[:], 600000, len(lock.Verifier), sha256.New)
	return subtle.ConstantTimeCompare(key, lock.Verifier[:]) == 1
}

func (s *Store) ScreenLock(ctx context.Context) (ScreenLock, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key = 'screen_lock'")
	if err != nil || len(rows.Values) == 0 {
		return ScreenLock{}, err
	}
	var lock ScreenLock
	value, _ := rows.Values[0][0].(string)
	if err := json.Unmarshal([]byte(value), &lock); err != nil || !validLockMinutes(lock.Minutes) ||
		lock.Salt == [16]byte{} || lock.Verifier == [32]byte{} {
		return ScreenLock{}, errors.New("invalid screen lock settings")
	}
	return lock, nil
}

// UpdateScreenLock changes the verifier only after the current password is checked.
// A zero interval disables an existing lock.
func (s *Store) UpdateScreenLock(ctx context.Context, previous ScreenLock, current, password string, minutes int) (ScreenLock, error) {
	if previous.Minutes != 0 && !previous.Matches(current) {
		return ScreenLock{}, ErrLockPassword
	}
	if minutes != 0 && !validLockMinutes(minutes) || previous.Minutes == 0 && minutes == 0 {
		return ScreenLock{}, ErrLockInterval
	}
	next := previous
	next.Minutes = minutes
	if minutes != 0 && (previous.Minutes == 0 || password != "") {
		if !validLockPassword(password) {
			return ScreenLock{}, ErrLockNewPassword
		}
		if _, err := rand.Read(next.Salt[:]); err != nil {
			return ScreenLock{}, err
		}
		copy(next.Verifier[:], pbkdf2.Key([]byte(password), next.Salt[:], 600000, len(next.Verifier), sha256.New))
	}
	oldJSON, _ := json.Marshal(previous)
	newJSON, _ := json.Marshal(next)
	const key = "screen_lock"
	query := "UPDATE settings SET value = ? WHERE key = ? AND value = ?"
	args := []any{string(newJSON), key, string(oldJSON)}
	if previous.Minutes == 0 {
		query, args = "INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)", []any{key, string(newJSON)}
	} else if minutes == 0 {
		query, args = "DELETE FROM settings WHERE key = ? AND value = ?", []any{key, string(oldJSON)}
	}
	result, err := s.db.Execute(ctx, query, args...)
	if err != nil {
		return ScreenLock{}, err
	}
	if result.Changes != 1 {
		return ScreenLock{}, ErrLockChanged
	}
	if minutes == 0 {
		return ScreenLock{}, nil
	}
	return next, nil
}
