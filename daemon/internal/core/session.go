package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Zaehler der laufenden Ladung ("Diese Ladung", PV-Anteil) ueberstehen einen
// Neustart oder ein Plugin-Update: session.json neben state.json, geschrieben
// jede Minute (wenn sich etwas geaendert hat) und beim Beenden.
//
// Nach dem Neustart gelten die Werte weiter, solange das Auto angesteckt
// bleibt. Meldet die Box zuerst "kein Auto", beginnt beim naechsten Anstecken
// wie bisher eine neue Ladung. Ab- und Anstecken waehrend der Dienst nicht
// laeuft, bemerkt er nicht; deshalb gilt die Datei nur sessionMaxAge lang.

const (
	sessionSaveEvery = time.Minute
	sessionMaxAge    = 12 * time.Hour
)

type sessionFile struct {
	SessionKWh  float64   `json:"session_kwh"`
	OwnWh       float64   `json:"own_wh"`
	PVWh        float64   `json:"pv_wh"`
	TotalWh     float64   `json:"total_wh"`
	SessionOver bool      `json:"session_over"`
	Saved       time.Time `json:"saved"`
}

func sessionPath(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "session.json")
}

func loadSession(statePath string, now time.Time) (sessionFile, bool) {
	var s sessionFile
	if statePath == "" {
		return s, false
	}
	data, err := os.ReadFile(sessionPath(statePath))
	if err != nil || json.Unmarshal(data, &s) != nil {
		return sessionFile{}, false
	}
	if s.Saved.IsZero() || now.Sub(s.Saved) > sessionMaxAge || s.Saved.After(now.Add(time.Hour)) {
		return sessionFile{}, false
	}
	return s, true
}

func saveSession(statePath string, s sessionFile) error {
	if statePath == "" {
		return nil
	}
	data, _ := json.Marshal(s)
	p := sessionPath(statePath)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// restoreSessionLocked uebernimmt die gesicherten Zaehler (beim Start).
func (e *Engine) restoreSessionLocked(now time.Time) {
	s, ok := loadSession(e.paths.State, now)
	if !ok {
		return
	}
	e.sessionKWh, e.sessOwnWh = s.SessionKWh, s.OwnWh
	e.sessPVWh, e.sessTotalWh = s.PVWh, s.TotalWh
	e.sessionOver = s.SessionOver
	e.sessSaved = s
	e.sessRestored = true
}

func (e *Engine) sessionSnapshotLocked() sessionFile {
	return sessionFile{
		SessionKWh:  e.sessionKWh,
		OwnWh:       e.sessOwnWh,
		PVWh:        e.sessPVWh,
		TotalWh:     e.sessTotalWh,
		SessionOver: e.sessionOver,
	}
}

// saveSessionLocked schreibt session.json, wenn sich seit dem letzten
// Schreiben etwas geaendert hat (force: immer, beim Beenden).
func (e *Engine) saveSessionLocked(now time.Time, force bool) {
	if e.paths.State == "" {
		return
	}
	if !force && now.Sub(e.sessSavedAt) < sessionSaveEvery {
		return
	}
	s := e.sessionSnapshotLocked()
	cmp := e.sessSaved
	cmp.Saved = time.Time{}
	if !force && s == cmp {
		e.sessSavedAt = now
		return
	}
	s.Saved = now
	if saveSession(e.paths.State, s) == nil {
		s.Saved = time.Time{}
		e.sessSaved = s
		e.sessSavedAt = now
	}
}
