package desktop

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/hostcheck"
)

const maxHostKeySize = 64 * 1024
const maxHostKeyPassphraseSize = 4096
const encryptedHostKeyPrefix = "host-key-file-"

type hostKey struct {
	Key        []byte
	Passphrase string
}

func (key hostKey) auth() (ssh.AuthMethod, error) {
	if len(key.Key) == 0 || len(key.Key) > maxHostKeySize || len(key.Passphrase) > maxHostKeyPassphraseSize {
		return nil, errInvalidHostKey
	}
	var signer ssh.Signer
	var err error
	if key.Passphrase == "" {
		signer, err = ssh.ParsePrivateKey(key.Key)
	} else {
		passphrase := []byte(key.Passphrase)
		defer clear(passphrase)
		signer, err = ssh.ParsePrivateKeyWithPassphrase(key.Key, passphrase)
	}
	if err != nil {
		return nil, errInvalidHostKey
	}
	return ssh.PublicKeys(signer), nil
}

var errInvalidHostKey = errors.New("invalid private key or passphrase")

func hostCredentialError(auth string) string {
	if auth == "key" {
		return "key-invalid"
	}
	return "credentials"
}

func (form *hostForm) copyKeyDraft() hostKey {
	return hostKey{Key: append([]byte(nil), form.key.Get()...), Passphrase: form.keyPassphrase.Get()}
}

func (form *hostForm) clearCredentialDraft() {
	clear(form.key.Get())
	form.key.Set(nil)
	form.keyPassphrase.Set("")
	form.password.Set("")
}

func (a *App) selectHostKey(form *hostForm) {
	form.busy.Set(true)
	options := mygo.OpenDialogOptions{Parent: a.window, Title: a.t("选择私钥文件", "Choose private key file")}
	go func() {
		paths, err := mygo.Dialog.Open(options)
		var key []byte
		if err == nil && len(paths) == 1 {
			key, err = readHostKey(paths[0])
		}
		mygo.RunOnMain(func() {
			form.busy.Set(false)
			if a.hosts.form.Get() != form {
				clear(key)
				return
			}
			if err != nil {
				form.message.Set("key-invalid")
			} else if len(key) != 0 {
				form.clearCredentialDraft()
				form.key.Set(key)
				form.pending.Set(nil)
				form.message.Set("")
				form.result.Set(hostcheck.Result{})
			}
		})
	}()
}

func readHostKey(path string) ([]byte, error) {
	return readCredentialFile(path, maxHostKeySize)
}

func hostKeyFile(ref string) (string, error) {
	if !filepath.IsLocal(ref) || filepath.Base(ref) != ref {
		return "", errInvalidHostKey
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ref+".enc"), nil
}

func hostKeyCipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func saveHostKey(key hostKey) (string, error) {
	data, err := json.Marshal(key)
	if err != nil {
		return "", err
	}
	defer clear(data)
	if len(data) <= mygo.MaxSecretSize {
		ref := "host-" + rand.Text()
		return ref, mygo.Secrets.Set(ref, data)
	}
	ref := encryptedHostKeyPrefix + rand.Text()
	path, err := hostKeyFile(ref)
	if err != nil {
		return "", err
	}
	master := make([]byte, 32)
	defer clear(master)
	rand.Read(master)
	cipher, err := hostKeyCipher(master)
	if err != nil {
		return "", err
	}
	if err := mygo.Secrets.Set(ref, master); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, cipher.Seal(nil, nil, data, []byte(ref)), 0600); err != nil {
		_ = removeHostCredential(ref)
		return "", err
	}
	return ref, nil
}

func loadHostKey(ref string) (hostKey, error) {
	data, err := mygo.Secrets.Get(ref)
	if err != nil {
		return hostKey{}, err
	}
	defer clear(data)
	payload := data
	if strings.HasPrefix(ref, encryptedHostKeyPrefix) {
		path, err := hostKeyFile(ref)
		if err != nil {
			return hostKey{}, err
		}
		cipher, err := hostKeyCipher(data)
		if err != nil {
			return hostKey{}, err
		}
		// JSON escaping can take six bytes per input byte. Include space for
		// the object fields, GCM nonce, and authentication tag.
		limit := int64(base64.StdEncoding.EncodedLen(maxHostKeySize) + 6*maxHostKeyPassphraseSize + 128)
		ciphertext, err := readCredentialFile(path, limit)
		if err != nil {
			return hostKey{}, err
		}
		payload, err = cipher.Open(nil, nil, ciphertext, []byte(ref))
		if err != nil {
			return hostKey{}, err
		}
		defer clear(payload)
	}
	var key hostKey
	err = json.Unmarshal(payload, &key)
	return key, err
}

func readCredentialFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errInvalidHostKey
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		clear(data)
		return nil, errInvalidHostKey
	}
	return data, nil
}

func removeHostCredential(ref string) error {
	if strings.HasPrefix(ref, encryptedHostKeyPrefix) {
		path, err := hostKeyFile(ref)
		if err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return mygo.Secrets.Delete(ref)
}
