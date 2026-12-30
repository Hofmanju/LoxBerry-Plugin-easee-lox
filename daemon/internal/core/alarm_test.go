package core

import (
	"os"
	"strings"
	"testing"
	"time"

	"easeelox/internal/config"
	"easeelox/internal/loxone"
)

func TestAlarmSoC(t *testing.T) {
	for name, want := range map[string]int{
		"Pendeln 30%": 30, "Wochenende 50 %": 50, "Fahrt Max": 100, "MAX": 100,
		"Fahrt 120%": 100, "5%": 10, "Wecker": 80, "Maxi": 80,
		"Pendeln 30": 30, "Wochenende 50": 50, "Fahrt 2 90": 90, "Fahrt 90 Max": 90,
	} {
		if got := alarmSoC(name, 80); got != want {
			t.Errorf("%q: %d, erwartet %d", name, got, want)
		}
	}
}

var weekProfile = []loxone.AlarmEntry{
	{ID: "1", Name: "Pendeln 30%", Active: true, TimeS: 7*3600 + 1800, Modes: []int{3, 4, 5, 6, 7}},
	{ID: "2", Name: "Wochenende 50%", Active: true, TimeS: 8*3600 + 1800, Modes: []int{8, 9}},
	{ID: "3", Name: "Fahrt 90%", Active: false, TimeS: 6 * 3600, Modes: []int{3, 4, 5, 6, 7, 8, 9}},
}

// nextAlarm: Ziel fuer die Anzeige ohne Fahrzeug-SoC.
func nextAlarm(now time.Time, es []loxone.AlarmEntry, def int) (alarmPlan, bool) {
	ts := alarmTargets(now, es, def, nil)
	if len(ts) == 0 {
		return alarmPlan{}, false
	}
	p, _ := testReg().pickTarget(regInput{Now: now, Targets: ts})
	return p, true
}

func TestNextAlarm(t *testing.T) {
	loc := time.Local
	// Fr 25.12.2026 06:00 -> Fr 07:30 30 %
	p, ok := nextAlarm(time.Date(2026, 12, 25, 6, 0, 0, 0, loc), weekProfile, 80)
	if !ok || p.SoC != 30 || !p.At.Equal(time.Date(2026, 12, 25, 7, 30, 0, 0, loc)) {
		t.Fatalf("Fr frueh: %+v %v", p, ok)
	}
	// Fr 09:00 -> Sa 08:30 50 %
	p, _ = nextAlarm(time.Date(2026, 12, 25, 9, 0, 0, 0, loc), weekProfile, 80)
	if p.SoC != 50 || !p.At.Equal(time.Date(2026, 12, 26, 8, 30, 0, 0, loc)) {
		t.Fatalf("Fr spaet: %+v", p)
	}
	// So 10:00 -> Mo 07:30 30 %
	p, _ = nextAlarm(time.Date(2026, 12, 27, 10, 0, 0, 0, loc), weekProfile, 80)
	if p.SoC != 30 || !p.At.Equal(time.Date(2026, 12, 28, 7, 30, 0, 0, loc)) {
		t.Fatalf("So: %+v", p)
	}
	// Fahrt aktiv: gleicher Tag, hoeheres Ziel gewinnt (06:00 90 %)
	es := append([]loxone.AlarmEntry{}, weekProfile...)
	es[2].Active = true
	p, _ = nextAlarm(time.Date(2026, 12, 24, 20, 0, 0, 0, loc), es, 80)
	if p.SoC != 90 || !p.At.Equal(time.Date(2026, 12, 25, 6, 0, 0, 0, loc)) {
		t.Fatalf("Fahrt: %+v", p)
	}
	if _, ok := nextAlarm(time.Now(), []loxone.AlarmEntry{{Name: "x", TimeS: 3600, Modes: []int{3}}}, 80); ok {
		t.Fatal("inaktiver Eintrag darf nicht zaehlen")
	}
}

func TestRegTargetFromAlarm(t *testing.T) {
	s := newSim(t, config.ModeTarget)
	s.now = time.Date(2026, 12, 25, 20, 0, 0, 0, time.Local) // Fr abends
	s.in.Targets, s.in.CarSoC, s.in.CarSoCValid = alarmTargets(s.now, weekProfile, 80, nil), 20, true
	// 20 -> 50 % = 23,1 kWh / 8,94 kW = 2,6 h + 30 min: Start ca. 05:24 fuer Sa 08:30
	if tg := s.run(0, time.Minute); tg.Charge || !strings.Contains(tg.Reason, "50 % bis 08:30, Netz ab 05:") {
		t.Fatalf("vor dem Start nur PV: %+v", tg)
	}
	s.now = time.Date(2026, 12, 26, 5, 40, 0, 0, time.Local)
	if tg := s.run(0, time.Minute); !tg.Charge || tg.Current != 16 {
		t.Fatalf("volle Leistung erwartet: %+v", tg)
	}
	// Kein aktiver Eintrag: nur PV
	s.in.TargetNone = true
	s.run(0, 6*time.Minute)
	if tg := s.run(0, time.Minute); tg.Charge || !strings.Contains(tg.Reason, "kein aktiver Weckeintrag") {
		t.Fatalf("ohne Eintrag nur PV: %+v", tg)
	}
}

func TestModesText(t *testing.T) {
	for want, m := range map[string][]int{"Mo-Fr": {3, 4, 5, 6, 7}, "Sa,So": {8, 9}, "Mo,Mi": {3, 5}, "Urlaub": {1}, "Mi,Freier Tag": {5, 2}, "Betriebsart 12": {12}, "Mo-So": {3, 4, 5, 6, 7, 8, 9}} {
		if got := modesText(m); got != want {
			t.Errorf("%v: %q, erwartet %q", m, got, want)
		}
	}
}

func TestEngineAlarmLabelAndPersist(t *testing.T) {
	e, p := testEngine(t)
	e.cfg.Loxone.AlarmEnabled = true
	if v := e.stateValues(); v["target_label"] != targetLabel(80, 7*60) {
		t.Fatalf("ohne Wecker-Daten gelten die Regler: %q", v["target_label"])
	}
	e.SetAlarmEntries(weekProfile)
	e.mu.Lock()
	e.regulateLocked(time.Date(2026, 12, 25, 20, 0, 0, 0, time.Local))
	e.mu.Unlock()
	v := e.stateValues()
	if v["target_label"] != "Ziel 50% 08:30" || v["target_soc"] != "50" {
		t.Fatalf("Label: %q %q", v["target_label"], v["target_soc"])
	}
	// Nach Neustart sind die Eintraege noch da
	e2 := New(e.cfg, p)
	if len(e2.alarmEntries) != 3 {
		t.Fatalf("nicht gespeichert: %+v", e2.alarmEntries)
	}
	e.SetAlarmEntries(nil)
	e.mu.Lock()
	e.regulateLocked(time.Now())
	e.mu.Unlock()
	if v := e.stateValues(); v["target_label"] != "Ziel: kein" {
		t.Fatalf("ohne Eintraege: %q", v["target_label"])
	}
	if !strings.Contains(readFile(t, p.Decisions), "Pendeln 30% 07:30 Mo-Fr (aktiv)") {
		t.Fatal("Protokoll ohne Wecker-Eintraege")
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, _ := os.ReadFile(p)
	return string(b)
}
