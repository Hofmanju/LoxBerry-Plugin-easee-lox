package core

import (
	"testing"
	"time"

	"easeelox/internal/config"
)

// runNow: Mittelwert avg, aktueller Wert now (Takt 5 s).
func (s *sim) runNow(avg, now float64, d time.Duration) Target {
	var tg Target
	for end := s.now.Add(d); !s.now.After(end); s.now = s.now.Add(5 * time.Second) {
		s.in.Now, s.in.Surplus, s.in.SurplusNow = s.now, avg, now
		var ev []string
		tg, ev = s.r.step(s.in)
		s.log = append(s.log, ev...)
	}
	return tg
}

func startedRec(t *testing.T) *sim {
	s := newSim(t, config.ModePV)
	s.in.Recommend = true
	if tg := s.run(3000, 4*time.Minute); !tg.Charge || tg.Current != 13 {
		t.Fatalf("Start mit 3000 W erwartet 13 A, ist %+v", tg)
	}
	return s
}

// Kurzer Einbruch der Empfehlung senkt nicht sofort ab, ein laengerer schon.
func TestRecommendDownHold(t *testing.T) {
	s := startedRec(t)
	if tg := s.runNow(3000, 1500, 15*time.Second); tg.Current != 13 {
		t.Fatalf("nach 15 s Einbruch schon abgesenkt: %+v", tg)
	}
	if tg := s.runNow(3000, 3000, 5*time.Second); tg.Current != 13 {
		t.Fatalf("nach Erholung: %+v", tg)
	}
	if tg := s.runNow(3000, 1500, 15*time.Second); tg.Current != 13 {
		t.Fatalf("zweiter Einbruch zaehlt von vorn: %+v", tg)
	}
	if tg := s.runNow(3000, 1500, 10*time.Second); tg.Current != 6 {
		t.Fatalf("nach mehr als 20 s erwartet 6 A, ist %+v", tg)
	}
}

// Echter Netzbezug ueber dem Spielraum senkt sofort ab.
func TestRecommendGuardImmediate(t *testing.T) {
	s := startedRec(t)
	s.in.GuardNow = true
	if tg := s.runNow(3000, 1500, 0); tg.Current != 6 {
		t.Fatalf("Netzbezug: sofort 6 A erwartet, ist %+v", tg)
	}
}

// Ohne Empfehlung als Quelle bleibt das schnelle Absenken.
func TestGridDownImmediate(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.run(3000, 4*time.Minute)
	if tg := s.runNow(3000, 1500, 0); tg.Current != 6 {
		t.Fatalf("Quelle Netz: sofort 6 A erwartet, ist %+v", tg)
	}
}

// Nach einer Pause startet es erst, wenn die Empfehlung 2 min ohne
// Einbruch reicht.
func TestRecommendRestartStable(t *testing.T) {
	s := startedRec(t)
	s.r.ctl.RestartLockS = 0 // Sperre hier nicht mitpruefen
	s.r.ctl.StartDelayS = 60 // wie in Rac16, kuerzer als recRestartStable
	if tg := s.run(500, 6*time.Minute); tg.Charge {
		t.Fatalf("Pause erwartet: %+v", tg)
	}
	// 110 s genug, dann 1 Einbruch, dann 110 s
	if tg := s.runNow(2500, 2500, 110*time.Second); tg.Charge {
		t.Fatalf("Start nach 110 s zu frueh: %+v", tg)
	}
	if tg := s.runNow(2500, 0, 0); tg.Charge {
		t.Fatalf("Start bei Einbruch: %+v", tg)
	}
	if tg := s.runNow(2500, 2500, 110*time.Second); tg.Charge {
		t.Fatalf("Einbruch muss von vorn zaehlen: %+v", tg)
	}
	if tg := s.runNow(2500, 2500, 15*time.Second); !tg.Charge {
		t.Fatalf("nach 2 min stabil Start erwartet: %+v", tg)
	}
}
