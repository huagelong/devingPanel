package desktop

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestHostKeyPassphrase(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const passphrase = "fixture-passphrase"
	block, err := ssh.MarshalPrivateKeyWithPassphrase(privateKey, "test only", []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	key := hostKey{Key: pem.EncodeToMemory(block), Passphrase: passphrase}
	if auth, err := key.auth(); err != nil || auth == nil {
		t.Fatalf("valid passphrase rejected: %v", err)
	}
	for _, invalid := range []string{"", "wrong"} {
		key.Passphrase = invalid
		if _, err := key.auth(); !errors.Is(err, errInvalidHostKey) {
			t.Fatalf("expected private key error, got %v", err)
		}
	}
}

func TestHostKeyCipherBindsPayloadToReference(t *testing.T) {
	aead, err := hostKeyCipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("test-key"), 1000)
	reference := []byte("host-key-file-test")
	ciphertext := aead.Seal(nil, nil, payload, reference)
	if plain, err := aead.Open(nil, nil, ciphertext, reference); err != nil || !bytes.Equal(plain, payload) {
		t.Fatal("encrypted credential could not be recovered")
	}
	if _, err := aead.Open(nil, nil, ciphertext, []byte("another-reference")); err == nil {
		t.Fatal("credential could be moved to another reference")
	}
}

func TestCredentialFileRejectsOversizedInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credential.enc")
	const limit = 32
	if err := os.WriteFile(path, make([]byte, limit+1), 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := readCredentialFile(path, limit); !errors.Is(err, errInvalidHostKey) || data != nil {
		t.Fatalf("oversized credential was accepted: size %d, error %v", len(data), err)
	}
}
