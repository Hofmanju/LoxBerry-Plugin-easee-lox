package core

import (
	"strings"
	"testing"
	"time"

	"easeelox/internal/config"
)

func testReg() *regulator {
	d := config.Defaults()
	d.Control.StartBoostS = 0 // eigener Test
	return newRegulator(d.Control, d.Charging)
}

type sim struct {
	t   *testing.T
	r   *regulator
	now time.Time
	in  regInput
	log []string
}

func newSim(t *testing.T, mode int) *sim {
	return &sim{t: t, r: testReg(), now: time.Date(2026, 12, 13, 12, 0, 0, 0, time.Local),
		in: regInput{Mode: mode, MinCurrent: 6, Manual: 10, CarConnected: true, SurplusValid: true, CanSwitch: true, BoxPhases: 1}}
}

// run laesst den Regler d lang im 10-s-Takt mit Ueberschuss w laufen.
func (s *sim) run(w float64, d time.Duration) Target {
	var tg Target
	for end := s.now.Add(d); !s.now.After(end); s.now = s.now.Add(10 * time.Second) {
		s.in.Now, s.in.Surplus, s.in.SurplusNow = s.now, w, w
		var ev []string
		tg, ev = s.r.step(s.in)
		s.log = append(s.log, ev...)
	}
	return tg
}

func TestRegPVStartStop(t *testing.T) {
	s := newSim(t, config.ModePV)
	if tg := s.run(1000, 10*time.Minute); tg.Charge {
		t.Fatalf("1000 W darf nicht starten: %+v", tg)
	}
	// 2000 W reicht fuer 6 A 1-phasig (1380 W), Start nach 180 s
	if tg := s.run(2000, 170*time.Second); tg.Charge {
		t.Fatalf("Start zu frueh: %+v", tg)
	}
	tg := s.run(2000, 20*time.Second)
	if !tg.Charge || tg.Phases != 1 || tg.Current != 8 {
		t.Fatalf("erwartet 8 A 1-phasig, ist %+v", tg)
	}
	// Wolke: 500 W fuer 4 min -> laedt mit 6 A weiter, nach 5 min Pause
	if tg := s.run(500, 4*time.Minute); !tg.Charge || tg.Current != 6 {
		t.Fatalf("waehrend Stop-Verzoegerung: %+v", tg)
	}
	if tg := s.run(500, 70*time.Second); tg.Charge {
		t.Fatalf("Pause erwartet: %+v", tg)
	}
	// Neustart-Sperre 300 s, auch wenn sofort wieder genug da ist
	if tg := s.run(3000, 200*time.Second); tg.Charge {
		t.Fatalf("Neustart-Sperre ignoriert: %+v", tg)
	}
	if tg := s.run(3000, 3*time.Minute); !tg.Charge {
		t.Fatalf("nach Sperre kein Start: %+v", tg)
	}
	joined := strings.Join(s.log, "\n")
	if !strings.Contains(joined, "Start:") || !strings.Contains(joined, "Pause:") {
		t.Errorf("Protokoll: %s", joined)
	}
}

func TestRegPhaseSwitch(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.run(2500, 4*time.Minute) // laeuft 1-phasig
	if tg := s.run(6000, 9*time.Minute); tg.Phases != 1 || tg.Current != 16 {
		t.Fatalf("vor Ablauf der 600 s noch 1-phasig mit max 16 A: %+v", tg)
	}
	tg := s.run(6000, 2*time.Minute)
	if tg.Phases != 3 || tg.Current != 8 {
		t.Fatalf("erwartet 3 Phasen 8 A: %+v", tg)
	}
	// Ueberschuss faellt: nach 300 s unter 4000 W zurueck auf 1, aber erst
	// nach der Sperre von 900 s seit dem letzten Wechsel
	tg = s.run(2500, 6*time.Minute)
	if tg.Phases != 3 || !tg.Charge {
		t.Fatalf("Sperre: noch 3 Phasen erwartet, laedt weiter: %+v", tg)
	}
	tg = s.run(2500, 10*time.Minute)
	if tg.Phases != 1 || tg.Current != 10 || !tg.Charge {
		t.Fatalf("erwartet 1 Phase 10 A: %+v", tg)
	}
	if s.r.SwitchesToday(s.now) != 2 {
		t.Errorf("Wechsel heute = %d", s.r.SwitchesToday(s.now))
	}
}

func TestRegMinAndFixed(t *testing.T) {
	s := newSim(t, config.ModeMin)
	s.in.PhaseSetting = 3
	s.in.MinCurrent = 8
	if tg := s.run(0, time.Minute); !tg.Charge || tg.Current != 8 || tg.Phases != 3 {
		t.Fatalf("Min ohne Ueberschuss: %+v", tg)
	}
	if tg := s.run(9000, time.Hour); tg.Current != 13 || tg.Phases != 3 {
		t.Fatalf("Min + 9 kW, fest 3-phasig: %+v", tg)
	}
	s.in.SurplusValid = false
	if tg := s.run(9000, time.Minute); !tg.Charge || tg.Current != 8 {
		t.Fatalf("ohne gueltigen Ueberschuss Mindeststrom: %+v", tg)
	}
}

func TestRegMaxManualNoCar(t *testing.T) {
	s := newSim(t, config.ModeMax)
	if tg := s.run(0, 10*time.Second); !tg.Charge || tg.Phases != 3 || tg.Current != 16 {
		t.Fatalf("Max: %+v", tg)
	}
	s.in.Mode = config.ModeManual
	s.in.Manual = 40
	if tg := s.run(0, 10*time.Second); tg.Current != 16 {
		t.Fatalf("Manuell auf Maximum begrenzt: %+v", tg)
	}
	s.in.CarConnected = false
	if tg := s.run(0, 10*time.Second); tg.Charge {
		t.Fatalf("ohne Auto: %+v", tg)
	}
}

func TestRegNoSwitchLive(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.in.CanSwitch = false
	s.in.BoxPhases = 3
	tg := s.run(8000, time.Hour)
	if tg.Phases != 3 || !tg.Charge {
		t.Fatalf("%+v", tg)
	}
	tg = s.run(2000, time.Hour)
	if tg.Phases != 3 || tg.Charge {
		t.Fatalf("ohne Phasenwechsel bleibt 3, 2 kW reicht nicht: %+v", tg)
	}
}

func TestRegBoxMax(t *testing.T) {
	s := newSim(t, config.ModeMax)
	s.in.BoxMaxA = 15
	if tg := s.run(0, 10*time.Second); tg.Current != 15 {
		t.Fatalf("Box erlaubt nur 15 A: %+v", tg)
	}
}

func TestRegStartBoost(t *testing.T) {
	s := newSim(t, config.ModeMin)
	s.r.ctl.StartBoostS = 180
	s.in.BoxPhases = 3
	tg := s.run(0, 0)
	if tg.Current != 16 || !strings.Contains(tg.Reason, "Startschub") {
		t.Fatalf("Start mit vollem Strom erwartet: %+v", tg)
	}
	// Auto laedt -> nach 30 s zurueck auf Mindeststrom
	s.in.BoxCharging = true
	if tg := s.run(0, 20*time.Second); tg.Current != 16 {
		t.Fatalf("Startschub zu frueh beendet: %+v", tg)
	}
	if tg := s.run(0, 20*time.Second); tg.Current != 6 {
		t.Fatalf("nach Startschub 6 A erwartet: %+v", tg)
	}
	// Auto laedt nie: Startschub endet nach StartBoostS
	s2 := newSim(t, config.ModeManual)
	s2.r.ctl.StartBoostS = 60
	if tg := s2.run(0, 50*time.Second); tg.Current != 16 {
		t.Fatalf("Startschub erwartet: %+v", tg)
	}
	if tg := s2.run(0, 20*time.Second); tg.Current != 10 {
		t.Fatalf("Manuell 10 A nach Ablauf erwartet: %+v", tg)
	}
	// Box laedt schon (z. B. Neustart des Dienstes): kein Startschub
	s3 := newSim(t, config.ModeMin)
	s3.r.ctl.StartBoostS = 180
	s3.in.BoxCharging = true
	if tg := s3.run(0, 0); tg.Current != 6 {
		t.Fatalf("kein Startschub bei laufender Ladung: %+v", tg)
	}
}

func TestRegPhaseAutoInSession(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.in.BoxPhases, s.in.BoxCharging = 3, true
	s.run(5000, 2*time.Minute) // laedt 3-phasig
	s.run(3000, 6*time.Minute) // wenig Ueberschuss -> 3 -> 1 ohne Pause
	if s.r.phases != 1 || !s.r.charging {
		t.Fatalf("1 Phase ohne Pause erwartet, phases=%d charging=%v", s.r.phases, s.r.charging)
	}
	// Test 16.12.: 1 -> 3 klappt auch in der laufenden Sitzung
	s.run(6000, 20*time.Minute)
	if tg := s.run(6000, 0); tg.Phases != 3 {
		t.Fatalf("zurueck auf 3 Phasen in der Sitzung erwartet: %+v", tg)
	}
	// Min. Ladeleistung bleibt 3-phasig
	s2 := newSim(t, config.ModeMin)
	s2.in.BoxPhases, s2.in.BoxCharging = 3, true
	if tg := s2.run(0, 30*time.Minute); tg.Phases != 3 || tg.Current != 6 {
		t.Fatalf("Min bleibt 3-phasig 6 A: %+v", tg)
	}
}

func TestRegRestartDuring1Phase(t *testing.T) {
	s := newSim(t, config.ModeMax)
	s.in.BoxPhases, s.in.BoxCharging = 1, true
	// Seit 16.12.: Max schaltet auch in der Sitzung auf 3 Phasen
	if tg := s.run(8000, 30*time.Minute); tg.Phases != 3 || tg.Current != 16 {
		t.Fatalf("Max auf 3 Phasen erwartet: %+v", tg)
	}
}

func TestRegFastDecrease(t *testing.T) {
	s := newSim(t, config.ModeMin)
	s.in.BoxPhases, s.in.PhaseSetting = 3, 3
	s.run(9000, time.Minute) // 13 A
	s.in.Now, s.in.Surplus, s.in.SurplusNow = s.now, 9000, 5000
	tg, _ := s.r.step(s.in)
	if tg.Current != 7 {
		t.Fatalf("sofort auf den aktuellen Wert absenken: %+v", tg)
	}
	s.in.Surplus, s.in.SurplusNow = 5000, 9000
	if tg, _ := s.r.step(s.in); tg.Current != 7 {
		t.Fatalf("erhoehen nur ueber den Mittelwert: %+v", tg)
	}
}

func TestRegManualZeroPauses(t *testing.T) {
	s := newSim(t, config.ModeManual)
	s.in.PhaseSetting = 3
	if tg := s.run(0, 10*time.Second); !tg.Charge || tg.Current != 10 {
		t.Fatalf("Manuell 10 A: %+v", tg)
	}
	s.in.Manual = 0
	if tg := s.run(0, 0); tg.Charge {
		t.Fatalf("Manuell 0 muss sofort pausieren: %+v", tg)
	}
	s.in.Manual = 8
	if tg := s.run(0, 0); !tg.Charge || tg.Current != 8 {
		t.Fatalf("danach wieder laden: %+v", tg)
	}
}

func TestRegSwitchToPVPausesAtOnce(t *testing.T) {
	s := newSim(t, config.ModeManual)
	s.in.PhaseSetting = 3
	if tg := s.run(0, 20*time.Second); !tg.Charge {
		t.Fatalf("Manuell laedt: %+v", tg)
	}
	s.in.Mode = config.ModePV
	if tg := s.run(1000, 0); tg.Charge {
		t.Fatalf("Wechsel auf PV ohne Ueberschuss muss sofort pausieren: %+v", tg)
	}
}

func TestRegBoostRoundsUp(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.in.PhaseSetting = 3
	// 5800 W reichen fuer 8 A (5520 W); mit 700 W Zuschuss 9 A (6210 W).
	if tg := s.run(5800, 3*time.Minute); tg.Current != 8 {
		t.Fatalf("ohne Zuschuss 8 A: %+v", tg)
	}
	s.in.BoostW = 700
	if tg := s.run(5800, time.Minute); tg.Current != 9 {
		t.Fatalf("mit Zuschuss 9 A: %+v", tg)
	}
}

func TestRegStoppedPausesEveryMode(t *testing.T) {
	for _, m := range []int{config.ModePV, config.ModeMin, config.ModeMax, config.ModeManual} {
		s := newSim(t, m)
		s.in.PhaseSetting, s.in.BoxPhases, s.in.BoxCharging = 3, 3, true
		s.run(9000, 5*time.Minute)
		s.in.Stopped = true
		if tg := s.run(9000, 0); tg.Charge || !strings.Contains(tg.Reason, "nicht erlaubt") {
			t.Fatalf("Modus %d: Stopp muss pausieren: %+v", m, tg)
		}
		s.in.Stopped = false
		if m != config.ModePV {
			if tg := s.run(9000, 0); !tg.Charge {
				t.Fatalf("Modus %d: nach Freigabe sofort laden: %+v", m, tg)
			}
		}
	}
}

func TestRegTargetCharge(t *testing.T) {
	s := newSim(t, config.ModeTarget)
	s.now = time.Date(2026, 12, 23, 18, 0, 0, 0, time.Local)
	// 40 % -> 80 % bei 77 kWh = 30,8 kWh; 16 A*3*230*0,9*0,9 = 8,94 kW -> 3,44 h
	// + 30 min Puffer: Start ca. 03:03 fuer 07:00
	s.in.TargetSoC, s.in.TargetMin, s.in.CarSoC, s.in.CarSoCValid = 80, 7*60, 40, true
	if tg := s.run(0, time.Minute); tg.Charge || !strings.Contains(tg.Reason, "Netz ab 03:0") {
		t.Fatalf("vor dem Start nur PV: %+v", tg)
	}
	s.now = time.Date(2026, 12, 24, 3, 10, 0, 0, time.Local)
	tg := s.run(0, time.Minute)
	if !tg.Charge || tg.Current != 16 || tg.Phases != 3 {
		t.Fatalf("volle Leistung erwartet: %+v", tg)
	}
	// SoC steigt, Plan verschiebt sich - es bleibt bei voller Leistung
	s.in.CarSoC = 60
	if tg := s.run(0, time.Minute); !tg.Charge || tg.Current != 16 {
		t.Fatalf("muss weiterladen: %+v", tg)
	}
	// Ziel erreicht -> nur noch PV, ohne Ueberschuss Pause nach StopDelay
	s.in.CarSoC = 80
	s.run(0, 6*time.Minute)
	if tg := s.run(0, time.Minute); tg.Charge || !strings.Contains(tg.Reason, "erreicht") {
		t.Fatalf("Pause nach Ziel erwartet: %+v", tg)
	}
	if !strings.Contains(strings.Join(s.log, "\n"), "Ziel 80 % erreicht") {
		t.Fatalf("Protokoll: %v", s.log)
	}
}

func TestRegTargetDeadlineAndNoSoC(t *testing.T) {
	s := newSim(t, config.ModeTarget)
	s.now = time.Date(2026, 12, 24, 6, 50, 0, 0, time.Local)
	s.in.TargetSoC, s.in.TargetMin, s.in.CarSoC, s.in.CarSoCValid = 80, 7*60, 50, true
	if tg := s.run(0, time.Minute); !tg.Charge {
		t.Fatalf("knapp vor Zielzeit: volle Leistung erwartet: %+v", tg)
	}
	// Zielzeit vorbei: naechstes Ziel morgen 07:00 -> wieder PV
	s.now = time.Date(2026, 12, 24, 7, 0, 10, 0, time.Local)
	s.run(0, 6*time.Minute)
	if tg := s.run(0, time.Minute); tg.Charge {
		t.Fatalf("nach Zielzeit nur PV: %+v", tg)
	}
	s.in.CarSoCValid = false
	if tg := s.run(0, time.Minute); !tg.Charge || tg.Current != 6 {
		t.Fatalf("ohne SoC Mindeststrom: %+v", tg)
	}
}

func TestParseClock(t *testing.T) {
	for in, want := range map[string]int{"7:30": 450, "07:00": 420, "7,5": 450, "6.25": 375, "24": 0} {
		if m, ok := parseClock(in); !ok || m != want {
			t.Fatalf("%s -> %d %v", in, m, ok)
		}
	}
	if _, ok := parseClock("25:00"); ok {
		t.Fatal("25:00 gueltig?")
	}
}

func TestRegTargetNoRestartAfterReached(t *testing.T) {
	s := newSim(t, config.ModeTarget)
	s.now = time.Date(2026, 12, 24, 6, 58, 0, 0, time.Local)
	s.in.TargetSoC, s.in.TargetMin, s.in.CarSoC, s.in.CarSoCValid = 80, 7*60+30, 79, true
	if tg := s.run(0, time.Minute); !tg.Charge {
		t.Fatalf("volle Leistung erwartet: %+v", tg)
	}
	s.in.CarSoC = 80
	s.run(0, 3*time.Minute)
	s.in.CarSoC = 79 // Fahrzeug meldet nach Ladeende wieder 79 %
	if tg := s.run(0, 20*time.Minute); tg.Charge {
		t.Fatalf("kein erneuter Netzstart: %+v", tg)
	}
}
