package localstate

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

const MaxBackupSize = 5 * 1024 * 1024
const backupIterations = 600000
const backupFormat = "devingpanel-desktop-config"

var ErrBackupPassword = errors.New("invalid backup password or authentication failed")

type BackupEnvelope struct {
	Format     string    `json:"format"`
	Version    int       `json:"version"`
	CreatedAt  time.Time `json:"createdAt"`
	Cipher     string    `json:"cipher"`
	KDF        string    `json:"kdf"`
	Iterations int       `json:"iterations"`
	Salt       []byte    `json:"salt"`
	Nonce      []byte    `json:"nonce"`
	Ciphertext []byte    `json:"ciphertext,omitempty"`
}

func decodeBackupJSON(data []byte, target any) error {
	if len(data) > MaxBackupSize {
		return ErrBackupInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
		return ErrBackupInvalid
	}
	return nil
}

func ParseBackup(data []byte) (BackupEnvelope, error) {
	var envelope BackupEnvelope
	if err := decodeBackupJSON(data, &envelope); err != nil {
		return BackupEnvelope{}, err
	}
	if !envelope.valid() {
		return BackupEnvelope{}, ErrBackupInvalid
	}
	return envelope, nil
}

func (e BackupEnvelope) valid() bool {
	return e.Format == backupFormat && e.Version == 1 && !e.CreatedAt.IsZero() &&
		e.Cipher == "AES-256-GCM" && e.KDF == "PBKDF2-SHA-256" && e.Iterations == backupIterations &&
		len(e.Salt) == 16 && len(e.Nonce) == 12 && len(e.Ciphertext) >= 16 && len(e.Ciphertext) <= MaxBackupSize
}

func (e BackupEnvelope) aead(password string) (cipher.AEAD, []byte, error) {
	key := pbkdf2.Key([]byte(password), e.Salt, backupIterations, 32, sha256.New)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	e.Ciphertext = nil
	header, err := json.Marshal(e)
	return gcm, header, err
}

func EncryptBackup(backup BackupConfig, password string) ([]byte, error) {
	if !validLockPassword(password) {
		return nil, ErrBackupPassword
	}
	if err := backup.Validate(); err != nil {
		return nil, err
	}
	envelope := BackupEnvelope{
		Format: backupFormat, Version: 1, CreatedAt: time.Now().UTC(),
		Cipher: "AES-256-GCM", KDF: "PBKDF2-SHA-256", Iterations: backupIterations,
		Salt: make([]byte, 16), Nonce: make([]byte, 12),
	}
	if _, err := rand.Read(envelope.Salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(envelope.Nonce); err != nil {
		return nil, err
	}
	plaintext, err := json.Marshal(backup)
	if err != nil {
		return nil, err
	}
	defer clear(plaintext)
	if len(plaintext) > MaxBackupSize {
		return nil, ErrBackupInvalid
	}
	gcm, header, err := envelope.aead(password)
	if err != nil {
		return nil, err
	}
	envelope.Ciphertext = gcm.Seal(nil, envelope.Nonce, plaintext, header)
	data, err := json.Marshal(envelope)
	if len(data) > MaxBackupSize {
		return nil, ErrBackupInvalid
	}
	return data, err
}

func (e BackupEnvelope) Decrypt(password string) (BackupConfig, error) {
	if !e.valid() {
		return BackupConfig{}, ErrBackupInvalid
	}
	if !validLockPassword(password) {
		return BackupConfig{}, ErrBackupPassword
	}
	gcm, header, err := e.aead(password)
	if err != nil {
		return BackupConfig{}, err
	}
	plaintext, err := gcm.Open(nil, e.Nonce, e.Ciphertext, header)
	if err != nil {
		return BackupConfig{}, ErrBackupPassword
	}
	defer clear(plaintext)
	var backup BackupConfig
	if err := decodeBackupJSON(plaintext, &backup); err != nil {
		return BackupConfig{}, err
	}
	return backup, backup.Validate()
}
