package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
)

// Verschluesselung der in config.json abgelegten Passwoerter (easee.password,
// mqtt.password) - AES-256-GCM aus der Go-Standardbibliothek, KEINE externe
// Abhaengigkeit noetig. Schluessel ist zufaellig, pro Installation einmalig
// erzeugt und liegt NICHT im Plugin-Repo, sondern lazy neben der jeweiligen
// config.json (gleiches Verzeichnis, Datei "secret.key", Modus 0600) - beim
// ersten encrypt()/decrypt()-Aufruf angelegt, falls noch nicht vorhanden.
//
// Bewusste Grenzen dieses Schemas (siehe README): der Schluessel liegt lokal
// neben der verschluesselten Datei, schuetzt also NICHT vor jemandem mit
// vollem Zugriff auf den config-Ordner selbst (root/loxberry-Nutzer auf der
// Box) - das ist mit Bordmitteln auf einem LoxBerry ohne TPM/HSM nicht
// erreichbar. Es schuetzt sehr wohl vor versehentlicher Weitergabe NUR der
// config.json (Screenshot, Support-Anfrage, Backup ohne den Schluessel).

const keyFileName = "secret.key"

func keyPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), keyFileName)
}

// loadKey liest den Schluessel und legt nie einen neuen an.
func loadKey(configPath string) ([]byte, error) {
	data, err := os.ReadFile(keyPath(configPath))
	if err != nil {
		return nil, err
	}
	if len(data) != 32 {
		return nil, fmt.Errorf("%s ist beschaedigt (%d statt 32 Byte)", keyFileName, len(data))
	}
	return data, nil
}

// loadOrCreateKey legt beim ersten Verschluesseln einen Schluessel an. Ein
// beschaedigter wird als secret.key.defekt aufgehoben und ersetzt: Damit
// verschluesselte Passwoerter sind ohnehin verloren und muessen neu
// eingegeben werden. Ist die Datei nur nicht lesbar (Rechte), bleibt sie.
func loadOrCreateKey(configPath string) ([]byte, error) {
	path := keyPath(configPath)
	data, err := os.ReadFile(path)
	switch {
	case err == nil && len(data) == 32:
		return data, nil
	case err == nil:
		if err := os.Rename(path, path+".defekt"); err != nil {
			return nil, fmt.Errorf("beschaedigter Schluessel %s laesst sich nicht ersetzen: %w", path, err)
		}
	case !os.IsNotExist(err):
		return nil, fmt.Errorf("Schluesseldatei nicht lesbar: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("Schluessel konnte nicht erzeugt werden: %w", err)
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, fmt.Errorf("Schluesseldatei %s konnte nicht geschrieben werden: %w", path, err)
	}
	return key, nil
}

// looksEncrypted: Base64 mit mindestens Nonce und Pruefsumme.
func looksEncrypted(s string) bool {
	data, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(data) >= 28
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt verschluesselt plaintext und liefert Base64(Nonce||Ciphertext||Tag)
// - eine einzelne Zeichenkette, direkt so in config.json ablegbar.
func Encrypt(configPath, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	key, err := loadOrCreateKey(configPath)
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt entschluesselt einen von Encrypt() erzeugten String. ok=false
// bedeutet "kein gueltiges Chiffrat" - der Aufrufer entscheidet dann selbst,
// ob der Rohwert stattdessen als (Alt-)Klartext behandelt wird (siehe
// config.go's Load() fuer die Migration von vor Einfuehrung dieser
// Verschluesselung bereits bestehenden config.json-Dateien mit
// Klartext-Passwoertern).
func Decrypt(configPath, stored string) (plaintext string, ok bool) {
	if stored == "" {
		return "", true
	}
	key, err := loadKey(configPath)
	if err != nil {
		return "", false
	}
	data, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return "", false
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", false
	}
	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", false
	}
	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	out, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", false
	}
	return string(out), true
}
