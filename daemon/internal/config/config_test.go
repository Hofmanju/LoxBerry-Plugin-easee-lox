package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeCfg(t *testing.T, pass string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	enc := pass
	if pass != "klartext" {
		var err error
		if enc, err = Encrypt(p, pass); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(p, []byte(`{"easee":{"password":"`+enc+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func loadPass(t *testing.T, p string) string {
	t.Helper()
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c.Easee.Password
}

func TestPasswordRoundTrip(t *testing.T) {
	if got := loadPass(t, writeCfg(t, "Gehäuse§ß")); got != "Gehäuse§ß" {
		t.Fatalf("Passwort = %q", got)
	}
	if got := loadPass(t, writeCfg(t, "klartext")); got != "klartext" {
		t.Fatalf("Klartext = %q", got)
	}
}

// Defekter oder fehlender Schluessel: Das Chiffrat gilt nicht als Passwort,
// und Lesen legt keinen neuen Schluessel an.
func TestDamagedKey(t *testing.T) {
	p := writeCfg(t, "geheim")
	key := keyPath(p)
	if err := os.WriteFile(key, []byte("kaputt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadPass(t, p); got != "" {
		t.Fatalf("Passwort = %q", got)
	}
	if data, _ := os.ReadFile(key); string(data) != "kaputt" {
		t.Fatal("Lesen darf den Schluessel nicht ersetzen")
	}
	if _, err := Encrypt(p, "neu"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(key + ".defekt"); string(data) != "kaputt" {
		t.Fatal("defekter Schluessel muss aufgehoben werden")
	}
	os.Remove(key)
	if got := loadPass(t, p); got != "" {
		t.Fatalf("ohne Schluessel: %q", got)
	}
}
