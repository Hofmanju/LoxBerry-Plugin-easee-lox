package core

import (
	"reflect"
	"testing"

	"easeelox/internal/config"
)

func TestForecast(t *testing.T) {
	d := config.Defaults()
	base := regInput{Now: at(30, 20, 0), Mode: config.ModeTarget, CarConnected: true, CarSoCValid: true, CarSoC: 32, BoxMaxA: 15,
		Targets: []alarmPlan{{At: at(31, 7, 30), SoC: 50}}}
	step := func(in regInput) (*regulator, livePlan) {
		r := newRegulator(d.Control, d.Charging)
		r.step(in)
		return r, r.forecast(in)
	}

	r, p := step(base)
	if p.State != planPlanned || p.SoC != 50 || p.At != "morgen 07:30" || p.StartInMin == nil {
		t.Fatalf("%+v", p)
	}
	// Dieselbe Startzeit wie der Regler (state/target_start)
	if want := whenText(base.Now, r.TargetStart); p.Start != want {
		t.Errorf("Start %q, Regler plant %q", p.Start, want)
	}
	// Die Prognose veraendert den Regler nicht.
	before := *r
	r.forecast(base)
	if !reflect.DeepEqual(before, *r) {
		t.Error("forecast hat den Reglerzustand geaendert")
	}

	run := base
	run.Now = at(31, 7, 0)
	if _, p = step(run); p.State != planRunning || *p.StartInMin > 0 {
		t.Errorf("faellig: %+v", p)
	}
	// Anderer Modus: Prognose bleibt sichtbar, laeuft aber nicht.
	pv := run
	pv.Mode = config.ModePV
	if _, p = step(pv); p.State != planPlanned {
		t.Errorf("PV: %+v", p)
	}
	away := base
	away.CarConnected = false
	if _, p = step(away); p.State != planPlanned || p.Start == "" {
		t.Errorf("ohne Fahrzeug: %+v", p)
	}
	full := base
	full.CarSoC = 50
	if _, p = step(full); p.State != planReached || p.Start != "" {
		t.Errorf("erreicht: %+v", p)
	}
	noSoC := base
	noSoC.CarSoCValid = false
	if _, p = step(noSoC); p.State != planNoSoC || p.StartInMin != nil {
		t.Errorf("ohne SoC: %+v", p)
	}
	none := base
	none.Targets, none.TargetNone = nil, true
	if _, p = step(none); p.State != planNone {
		t.Errorf("kein Wecker: %+v", p)
	}
}
