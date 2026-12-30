package core

import (
	"os"
	"testing"
	"time"

	"easeelox/internal/config"
	"easeelox/internal/easee"
)

// Neustart mit angestecktem Auto: "Diese Ladung" und PV-Anteil bleiben.
func TestSessionSurvivesRestart(t *testing.T) {
	e, p := testEngine(t)
	now := time.Now()
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "3", Timestamp: now})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsSessionKWh, Value: "15.09", Timestamp: now})
	e.mu.Lock()
	e.sessOwnWh, e.sessPVWh, e.sessTotalWh = 14950, 6000, 12000
	e.mu.Unlock()
	e.Close()

	cfg := *e.cfg
	e2 := New(&cfg, p)
	e2.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "3", Timestamp: now})
	v := e2.stateValues()
	if v["session_kwh"] != "15.09" {
		t.Errorf("session_kwh = %q, want 15.09", v["session_kwh"])
	}
	if v["session_pv_share"] != "50" {
		t.Errorf("session_pv_share = %q, want 50", v["session_pv_share"])
	}
}

// Nach dem Neustart meldet die Box "kein Auto": beim naechsten Anstecken
// beginnt eine neue Ladung.
func TestSessionRestartThenUnplug(t *testing.T) {
	e, p := testEngine(t)
	now := time.Now()
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "3", Timestamp: now})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsSessionKWh, Value: "8", Timestamp: now})
	e.Close()

	cfg := *e.cfg
	e2 := New(&cfg, p)
	e2.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "1", Timestamp: now})
	e2.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "2", Timestamp: now})
	if v := e2.stateValues()["session_kwh"]; v != "0.00" && v != "0" {
		t.Errorf("session_kwh = %q, want 0", v)
	}
}

// Abgestecktes Auto vor dem Neustart: Anstecken danach zaehlt neu.
func TestSessionOverSurvivesRestart(t *testing.T) {
	e, p := testEngine(t)
	now := time.Now()
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "3", Timestamp: now})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsSessionKWh, Value: "8", Timestamp: now})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "1", Timestamp: now})
	e.Close()

	cfg := *e.cfg
	e2 := New(&cfg, p)
	e2.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "2", Timestamp: now})
	if v := e2.stateValues()["session_kwh"]; v != "0.00" && v != "0" {
		t.Errorf("session_kwh = %q, want 0", v)
	}
}

// Zu alte oder kaputte Datei wird nicht uebernommen.
func TestSessionFileTooOld(t *testing.T) {
	_, p := testEngine(t)
	now := time.Now()
	if err := saveSession(p.State, sessionFile{SessionKWh: 9, Saved: now.Add(-13 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadSession(p.State, now); ok {
		t.Error("13 h alte Datei uebernommen")
	}
	os.WriteFile(sessionPath(p.State), []byte("{kaputt"), 0o644)
	if _, ok := loadSession(p.State, now); ok {
		t.Error("kaputte Datei uebernommen")
	}
	cfg := config.Defaults()
	_ = New(&cfg, p) // darf nicht abstuerzen
}

// Geschrieben wird hoechstens einmal pro Minute und nur bei Aenderung.
func TestSessionSaveThrottle(t *testing.T) {
	e, p := testEngine(t)
	now := time.Now()
	e.mu.Lock()
	e.sessionKWh = 1
	e.saveSessionLocked(now, false)
	e.sessionKWh = 2
	e.saveSessionLocked(now.Add(30*time.Second), false)
	e.mu.Unlock()
	s, ok := loadSession(p.State, now)
	if !ok || s.SessionKWh != 1 {
		t.Fatalf("nach 30 s: %+v %v, want 1", s, ok)
	}
	e.mu.Lock()
	e.saveSessionLocked(now.Add(61*time.Second), false)
	e.mu.Unlock()
	if s, _ := loadSession(p.State, now); s.SessionKWh != 2 {
		t.Errorf("nach 61 s: %v, want 2", s.SessionKWh)
	}
}
