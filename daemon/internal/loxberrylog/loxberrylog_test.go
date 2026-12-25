package loxberrylog

import (
	"os"
	"path/filepath"
	"testing"
)

func watcherFor(t *testing.T, db string) *Watcher {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plugindatabase.json")
	if err := os.WriteFile(p, []byte(db), 0o644); err != nil {
		t.Fatal(err)
	}
	return NewWatcher("easeemqtt", p)
}

func TestLevelAsNumber(t *testing.T) {
	w := watcherFor(t, `{"plugins":{"a1":{"folder":"easeemqtt","loglevel":7,"loglevels_enabled":1}}}`)
	if w.Level() != LevelDebug {
		t.Fatalf("Level = %d", w.Level())
	}
}

func TestLevelAsString(t *testing.T) {
	w := watcherFor(t, `{"plugins":{"a1":{"folder":"easeemqtt","loglevel":"7","loglevels_enabled":"1"}}}`)
	if w.Level() != LevelDebug {
		t.Fatalf("Level als String nicht erkannt: %d", w.Level())
	}
}

// Ein fremder Eintrag mit unerwartetem Aufbau darf den eigenen nicht blockieren.
func TestOtherPluginWithOddValues(t *testing.T) {
	w := watcherFor(t, `{"plugins":{
		"x":{"folder":"other","loglevel":"abc","loglevels_enabled":[1]},
		"y":"kaputt",
		"a1":{"folder":"easeemqtt","loglevel":"7","loglevels_enabled":1}}}`)
	if w.Level() != LevelDebug {
		t.Fatalf("Level = %d", w.Level())
	}
}

func TestLevelsDisabledKeepsDefault(t *testing.T) {
	w := watcherFor(t, `{"plugins":{"a1":{"folder":"easeemqtt","loglevel":"7","loglevels_enabled":"0"}}}`)
	if w.Level() != defaultLevel {
		t.Fatalf("Level = %d, erwartet Default", w.Level())
	}
}

func TestMissingOrForeignFolder(t *testing.T) {
	w := watcherFor(t, `{"plugins":{"a1":{"folder":"knxmqtt","loglevel":7}}}`)
	if w.Level() != defaultLevel {
		t.Fatalf("Level = %d, erwartet Default", w.Level())
	}
}
