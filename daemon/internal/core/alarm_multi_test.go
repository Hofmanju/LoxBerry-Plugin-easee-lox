package core

import (
	"strings"
	"testing"
	"time"

	"easeelox/internal/config"
	"easeelox/internal/loxone"
)

// Eintraege wie am 29.12.2026 in der Rachelstr. 16.
var rac16 = []loxone.AlarmEntry{
	{ID: "1", Name: "Fahrt  100", TimeS: 8 * 3600, Modes: []int{3, 4, 5, 6, 7, 8, 9}},
	{ID: "2", Name: "Pendeln 30", Active: true, TimeS: 7*3600 + 1800, Modes: []int{3, 4, 5, 6, 7}},
	{ID: "3", Name: "Standardalarm", TimeS: 6 * 3600, Modes: []int{3, 4, 5, 6, 7, 8, 9}},
	{ID: "4", Name: "Wecker 50", Active: true, TimeS: 8 * 3600},
	{ID: "5", Name: "Wochenende 50", Active: true, TimeS: 8 * 3600, Modes: []int{8, 9}},
}

func at(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.Local) }

func plansText(ts []alarmPlan) string {
	var p []string
	for _, t := range ts {
		p = append(p, t.At.Format("02. 15:04 ")+itoa(t.SoC))
	}
	return strings.Join(p, ", ")
}

func TestAlarmTargetsOnce(t *testing.T) {
	es := fixOnce(at(29, 18, 0), nil, rac16)
	if got := plansText(alarmTargets(at(29, 18, 0), es, 80, nil)); !strings.HasPrefix(got, "30. 07:30 30, 30. 08:00 50, 31. 07:30 30, 01. 07:30 30, 02. 08:00 50") {
		t.Fatal(got)
	}
	// Nach dem Wecken rollt der einmalige Eintrag nicht weiter
	if got := plansText(alarmTargets(at(30, 8, 0), es, 80, nil)); !strings.HasPrefix(got, "31. 07:30 30, 01.") {
		t.Fatal(got)
	}
	// Eintrag nur mit Sondermodus: kein Wochentag, nicht einmalig
	odd := fixOnce(at(29, 18, 0), nil, []loxone.AlarmEntry{{ID: "x", Active: true, TimeS: 3600, Modes: []int{1}}})
	if ts := alarmTargets(at(29, 18, 0), odd, 80, nil); len(ts) != 0 || odd[0].OnceAt != 0 {
		t.Fatalf("%+v", ts)
	}
	// Taeglich (Nachtlicht)
	day := fixOnce(at(29, 18, 0), nil, []loxone.AlarmEntry{{ID: "x", Active: true, TimeS: 3600, NightLight: true, Daily: true}})
	if ts := alarmTargets(at(29, 18, 0), day, 80, nil); len(ts) != 7 {
		t.Fatalf("%+v", ts)
	}
}

func TestFixOnce(t *testing.T) {
	one := func(name string, active bool, h int) []loxone.AlarmEntry {
		return []loxone.AlarmEntry{{ID: "4", Name: name, Active: active, TimeS: h * 3600}}
	}
	a := fixOnce(at(29, 18, 0), nil, one("Wecker 50", true, 8))
	for _, c := range []struct {
		what string
		now  time.Time
		old  []loxone.AlarmEntry
		new  []loxone.AlarmEntry
		want time.Time
	}{
		{"heute noch", at(29, 6, 0), nil, one("Wecker 50", true, 8), at(29, 8, 0)},
		{"morgen", at(29, 18, 0), nil, one("Wecker 50", true, 8), at(30, 8, 0)},
		{"umbenannt", at(29, 20, 0), a, one("Wecker 60", true, 8), at(30, 8, 0)},
		{"Meldung beim Wecken", at(30, 8, 5), a, one("Wecker 50", true, 8), at(30, 8, 0)},
		{"danach weiter aktiv", at(30, 9, 30), a, one("Wecker 50", true, 8), at(31, 8, 0)},
		{"Zeit geaendert", at(30, 8, 5), a, one("Wecker 50", true, 9), at(30, 9, 0)},
		{"wieder eingeschaltet", at(30, 8, 5), fixOnce(at(30, 8, 2), a, one("Wecker 50", false, 8)), one("Wecker 50", true, 8), at(31, 8, 0)},
	} {
		if got := time.Unix(fixOnce(c.now, c.old, c.new)[0].OnceAt, 0); !got.Equal(c.want) {
			t.Errorf("%s: %v, erwartet %v", c.what, got, c.want)
		}
	}
	if fixOnce(at(29, 18, 0), a, one("x", false, 8))[0].OnceAt != 0 {
		t.Error("inaktiv ohne Zeitpunkt")
	}
}

func TestAlarmTargetsDST(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2027, 3, 27, 20, 0, 0, 0, loc) // Umstellung am 28.03.
	ts := alarmTargets(now, []loxone.AlarmEntry{{Active: true, TimeS: 7 * 3600, Modes: []int{9}}}, 80, nil)
	if len(ts) != 1 || ts[0].At.Format("02. 15:04") != "28. 07:00" {
		t.Fatal(plansText(ts))
	}
}

// drive simuliert den Dienst im 10-s-Takt mit einem Auto, das bei Ladung mit
// 8,94 kW (Annahme der Planung) laedt. Liefert den SoC zu den Zeitpunkten.
func drive(s *sim, es []loxone.AlarmEntry, end time.Time, marks ...time.Time) map[string]float64 {
	out := map[string]float64{}
	for s.now.Before(end) {
		t0 := s.now
		s.in.Targets = alarmTargets(s.now, es, 80, nil)
		s.in.TargetNone = len(s.in.Targets) == 0
		if tg := s.run(0, 10*time.Second); tg.Charge {
			if out["start"] == 0 {
				out["start"] = float64(s.now.Hour()*60 + s.now.Minute())
			}
			s.in.CarSoC += 8.94 * s.now.Sub(t0).Hours() / 77 * 100
		}
		for _, m := range marks {
			if k := m.Format("15:04"); !s.now.Before(m) && out[k] == 0 {
				out[k] = s.in.CarSoC
			}
		}
	}
	return out
}

func TestTargetsBothInTime(t *testing.T) {
	for _, c := range []struct {
		soc     float64
		t1, t2  int // Ziele 07:30 und 08:00
		t1Start string
		log     []string
	}{
		// Echter Fall: 30 % schon erreicht, 50 % muss trotzdem geplant werden
		{32, 30, 50, "05:5", []string{"Ziel 50 % bis 08:00", "Ziel 50 % erreicht"}},
		// Beide offen: Start richtet sich nach dem zweiten Ziel
		{20, 30, 50, "04:5", []string{"Ziel 50 % bis 08:00"}},
		// Erstes Ziel verlangt den frueheren Start, danach ohne Pause weiter
		{20, 50, 52, "04:2", []string{"Ziel 50 % bis 07:30", "Ziel 50 % erreicht (50 %), weiter mit voller Leistung: 52 % bis 08:00", "Ziel 52 % erreicht"}},
	} {
		s := newSim(t, config.ModeTarget)
		s.now = at(30, 0, 0)
		s.in.CarSoC, s.in.CarSoCValid = c.soc, true
		es := []loxone.AlarmEntry{
			{ID: "a", Name: "Pendeln " + itoa(c.t1), Active: true, TimeS: 7*3600 + 1800, Modes: []int{3, 4, 5, 6, 7}},
			{ID: "b", Name: "Wecker " + itoa(c.t2), Active: true, TimeS: 8 * 3600},
		}
		es = fixOnce(s.now, nil, es)
		got := drive(s, es, at(30, 8, 10), at(30, 7, 30), at(30, 8, 0))
		if got["07:30"] < float64(c.t1) || got["08:00"] < float64(c.t2) || got["08:00"] > float64(c.t2)+1.5 {
			t.Errorf("%+v: SoC %v\n%s", c, got, strings.Join(s.log, "\n"))
		}
		log := strings.Join(s.log, "\n")
		if st := clockText(int(got["start"])); !strings.HasPrefix(st, c.t1Start) {
			t.Errorf("%+v: Start %s", c, st)
		}
		for _, w := range c.log {
			if !strings.Contains(log, w) {
				t.Errorf("%+v: %q fehlt in\n%s", c, w, log)
			}
		}
		if n := strings.Count(log, "Start mit voller Leistung"); n != 1 {
			t.Errorf("%+v: %d Starts\n%s", c, n, log)
		}
	}
}

func TestPickTarget(t *testing.T) {
	r := testReg()
	in := regInput{Now: at(29, 18, 0), CarSoC: 32, CarSoCValid: true}
	in.Targets = alarmTargets(in.Now, fixOnce(in.Now, nil, rac16), 80, nil)
	p, st := r.pickTarget(in)
	if p.SoC != 50 || !p.At.Equal(at(30, 8, 0)) || st.Format("15:04")[:4] != "05:5" {
		t.Fatalf("%+v Start %v", p, st)
	}
	// Alles erreicht: hoechstes Ziel des Tages bleibt in der Anzeige
	in.CarSoC = 70
	if p, st = r.pickTarget(in); p.SoC != 50 || !p.At.Equal(at(30, 8, 0)) || !st.IsZero() {
		t.Fatalf("%+v %v", p, st)
	}
	// Ziel des Folgetags erst, wenn sein Start faellig ist
	in.Targets = []alarmPlan{{At: at(29, 23, 0), SoC: 40}, {At: at(30, 4, 0), SoC: 100}}
	in.CarSoC = 45
	if p, _ = r.pickTarget(in); p.SoC != 40 {
		t.Fatalf("zu frueh: %+v", p)
	}
	in.Now = at(29, 22, 55)
	if p, _ = r.pickTarget(in); p.SoC != 100 {
		t.Fatalf("Folgetag faellig: %+v", p)
	}
}

func TestTargetRemovedWhileCharging(t *testing.T) {
	s := newSim(t, config.ModeTarget)
	s.now = at(30, 6, 30)
	s.in.CarSoC, s.in.CarSoCValid = 32, true
	s.in.Targets = []alarmPlan{{At: at(30, 8, 0), SoC: 50}, {At: at(31, 7, 30), SoC: 40}}
	if tg := s.run(0, time.Minute); !tg.Charge {
		t.Fatalf("%+v", tg)
	}
	// Einmaliger Wecker geloescht: naechstes Ziel morgen, jetzt Pause
	s.in.Targets = s.in.Targets[1:]
	s.run(0, 6*time.Minute)
	if tg := s.run(0, time.Minute); tg.Charge || !strings.Contains(tg.Reason, "40 % bis Do 07:30") {
		t.Fatalf("%+v\n%v", tg, s.log)
	}
	if !strings.Contains(strings.Join(s.log, "\n"), "Ziel geändert auf 40 %") {
		t.Fatal(s.log)
	}
}

func TestEngineOnceAlarm(t *testing.T) {
	e, p := testEngine(t)
	e.cfg.Loxone.AlarmEnabled = true
	e.setAlarmEntries(at(29, 18, 0), rac16)
	reg := func(e *Engine, now time.Time) string {
		e.mu.Lock()
		e.regulateLocked(now)
		e.mu.Unlock()
		return e.stateValues()["target_label"]
	}
	if l := reg(e, at(29, 18, 0)); l != "Ziel 50% 08:00" {
		t.Fatal(l)
	}
	// Neustart nachts: Zeitpunkt bleibt; nach dem Wecken gilt er nicht mehr
	e2 := New(e.cfg, p)
	if l := reg(e2, at(30, 3, 0)); l != "Ziel 50% 08:00" {
		t.Fatal(l)
	}
	if l := reg(e2, at(30, 9, 30)); l != "Ziel 30% 07:30" {
		t.Fatal(l)
	}
	if !strings.Contains(readFile(t, p.Decisions), "Wecker 50 08:00 einmalig 30.12. (aktiv)") {
		t.Fatal(readFile(t, p.Decisions))
	}
	// alarm.json von 0.3.34 (ohne Zeitpunkt): gilt ab der ersten Meldung
	_ = saveAlarm(p.State, rac16)
	e3 := New(e.cfg, p)
	if l := reg(e3, at(29, 19, 0)); l != "Ziel 30% 07:30" {
		t.Fatal(l)
	}
	e3.setAlarmEntries(at(29, 19, 1), rac16)
	if l := reg(e3, at(29, 19, 1)); l != "Ziel 50% 08:00" {
		t.Fatal(l)
	}
	if es := loadAlarm(p.State); es[3].OnceAt != at(30, 8, 0).Unix() {
		t.Fatalf("Zeitpunkt nicht gespeichert: %+v", es)
	}
}

// Freier Tag: der Miniserver meldet den Eintrag mit Betriebsart als naechsten.
func TestAlarmTargetsSpecialDay(t *testing.T) {
	es := append([]loxone.AlarmEntry{}, rac16...)
	es[3].Modes = []int{2} // Wecker 50: Freier Tag/Schulferien
	secs := func(tm time.Time) float64 {
		return tm.Sub(time.Date(2009, 1, 1, 0, 0, 0, 0, tm.Location())).Seconds()
	}
	plan := func(now time.Time, id string, next time.Time) string {
		n, ok := resolveNext(es, id, secs(next), time.Local)
		if !ok {
			t.Fatalf("nicht auswertbar: %s %v", id, next)
		}
		return plansText(alarmTargets(now, es, 80, &n))
	}
	// Normaler Tag: nur Pendeln
	if got := plan(at(29, 18, 0), "2", at(30, 7, 30)); !strings.HasPrefix(got, "30. 07:30 30, 31. 07:30 30") {
		t.Fatal(got)
	}
	// Freier Tag morgen: 07:30 faellt weg, 08:00 gilt
	if got := plan(at(29, 18, 0), "4", at(30, 8, 0)); !strings.HasPrefix(got, "30. 08:00 50, 31. 07:30 30") {
		t.Fatal(got)
	}
	// Weitere Eintraege derselben Betriebsart gelten am selben Tag mit
	es = append(es, loxone.AlarmEntry{ID: "6", Name: "Ausflug 80", Active: true, TimeS: 11 * 3600, Modes: []int{2, 8}},
		loxone.AlarmEntry{ID: "7", Name: "Spaet 40", Active: true, TimeS: 12 * 3600, Modes: []int{5}})
	if got := plan(at(29, 18, 0), "4", at(30, 8, 0)); !strings.HasPrefix(got, "30. 08:00 50, 30. 11:00 80, 31. 07:30 30") {
		t.Fatal(got)
	}
	// Abgelaufene Meldung zaehlt nicht mehr
	if got := plan(at(30, 8, 0), "4", at(30, 8, 0)); !strings.HasPrefix(got, "30. 12:00 40, 31. 07:30 30") {
		t.Fatal(got)
	}
	// Unbekannter Eintrag oder unpassende Uhrzeit: nicht benutzen
	for id, s := range map[string]float64{"99": secs(at(30, 8, 0)), "4": secs(at(30, 8, 10)), "2": -1} {
		if n, ok := resolveNext(es, id, s, time.Local); ok {
			t.Errorf("%s: %+v", id, n)
		}
	}
	// Ortszeit oder UTC ab 2009
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	want := time.Date(2026, 12, 30, 8, 0, 0, 0, loc)
	epoch := time.Date(2009, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, s := range []float64{want.Sub(epoch).Seconds(), want.Sub(epoch).Seconds() + 3600} {
		if n, ok := resolveNext(es, "4", s, loc); !ok || !n.At.Equal(want) {
			t.Errorf("%.0f: %+v %v", s, n, ok)
		}
	}
}

func TestEngineAlarmNext(t *testing.T) {
	e, _ := testEngine(t)
	e.cfg.Loxone.AlarmEnabled = true
	es := append([]loxone.AlarmEntry{}, rac16...)
	es[3].Modes = []int{2}
	e.setAlarmEntries(at(29, 18, 0), es)
	step := func(now time.Time) (string, string) {
		e.mu.Lock()
		ev, _ := e.regulateLocked(now)
		e.mu.Unlock()
		return e.stateValues()["target_label"], strings.Join(ev, "\n")
	}
	if l, _ := step(at(29, 18, 0)); l != "Ziel 30% 07:30" {
		t.Fatal(l)
	}
	e.SetAlarmNext("4", at(30, 8, 0).Sub(time.Date(2009, 1, 1, 0, 0, 0, 0, time.Local)).Seconds())
	l, ev := step(at(29, 18, 1))
	if l != "Ziel 50% 08:00" || !strings.Contains(ev, "laut Miniserver: 30.12. 08:00, Wecker 50 (Freier Tag)") {
		t.Fatal(l, ev)
	}
	if _, ev = step(at(29, 18, 2)); strings.Contains(ev, "Weckzeit") {
		t.Fatal("nur bei Aenderung protokollieren: ", ev)
	}
}
