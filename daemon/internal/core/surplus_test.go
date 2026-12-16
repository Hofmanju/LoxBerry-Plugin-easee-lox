package core

import (
	"testing"

	"easeelox/internal/config"
)

func TestParseSource(t *testing.T) {
	cases := []struct {
		src     config.Source
		payload string
		want    float64
		wantErr bool
	}{
		{config.Source{}, "123.5", 123.5, false},
		{config.Source{}, " -42 ", -42, false},
		{config.Source{}, "1,5", 1.5, false},
		{config.Source{Invert: true}, "300", -300, false},
		{config.Source{Factor: 1000}, "1.2", 1200, false},
		{config.Source{JSONKey: "ENERGY.Power"}, `{"ENERGY":{"Power":512}}`, 512, false},
		{config.Source{JSONKey: "p"}, `{"p":"77"}`, 77, false},
		{config.Source{JSONKey: "x"}, `{"p":1}`, 0, true},
		{config.Source{}, "abc", 0, true},
		{config.Source{}, "", 0, true},
	}
	for _, c := range cases {
		got, err := parseSource(c.src, []byte(c.payload))
		if (err != nil) != c.wantErr {
			t.Errorf("%+v %q: err=%v, wantErr=%v", c.src, c.payload, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("%+v %q: got %v want %v", c.src, c.payload, got, c.want)
		}
	}
}

func TestBatteryFirstHysteresis(t *testing.T) {
	p := BatteryPolicy{Priority: true, Threshold: 90, Hysteresis: 3}
	steps := []struct {
		soc  float64
		want bool
	}{
		{85, true},  // unter Schwelle: Batterie zuerst
		{89, true},  // noch unter 90
		{90, false}, // Schwelle erreicht: Wallbox darf
		{88, false}, // innerhalb Hysterese: bleibt
		{87, false}, // 87 = 90-3: noch nicht darunter
		{86.9, true},
		{89.5, true},
		{90, false},
	}
	prev := true
	for i, s := range steps {
		prev = batteryFirst(p, s.soc, true, prev)
		if prev != s.want {
			t.Fatalf("Schritt %d (SoC %.1f): got %v want %v", i, s.soc, prev, s.want)
		}
	}
	if batteryFirst(BatteryPolicy{Priority: false, Threshold: 90}, 10, true, true) {
		t.Error("Vorrang aus muss false liefern")
	}
	if !batteryFirst(p, 0, false, false) {
		t.Error("ohne SoC muss der Vorrang aktiv sein")
	}
}

func TestSurplus(t *testing.T) {
	// 3 kW Einspeisung, Wallbox aus, Batterie laedt 2 kW mit Vorrang.
	in := SurplusInput{GridW: -3000, BatteryW: 2000, BatteryValid: true, ReserveW: 200}
	if got, share := Surplus(in, true); got != 2800 || share != 0 {
		t.Errorf("Vorrang: got %v/%v", got, share)
	}
	// Gleiche Lage ohne Vorrang: Batterieladung zaehlt mit.
	if got, _ := Surplus(in, false); got != 4800 {
		t.Errorf("ohne Vorrang: got %v", got)
	}
	// Wallbox laedt 4 kW, Netz 0, Batterie entlaedt 1 kW: nur 3 kW sind PV.
	in = SurplusInput{GridW: 0, WallboxW: 4000, BatteryW: -1000, BatteryValid: true, ReserveW: 200}
	if got, share := Surplus(in, false); got != 2800 || share != -1000 {
		t.Errorf("Entladen: got %v/%v", got, share)
	}
	// Batteriewerte fehlen: Anteil 0.
	in = SurplusInput{GridW: 500, WallboxW: 2000, BatteryW: 3000, ReserveW: 0}
	if got, _ := Surplus(in, false); got != 1500 {
		t.Errorf("ohne Batterie: got %v", got)
	}
}

func TestAvgWindow(t *testing.T) {
	a := newAvgWindow(3)
	if _, ok := a.mean(); ok {
		t.Fatal("leeres Fenster darf keinen Wert liefern")
	}
	for _, v := range []float64{1, 2, 3, 10} {
		a.add(v)
	}
	if m, _ := a.mean(); m != 5 {
		t.Errorf("mean=%v want 5", m)
	}
}

func TestSurplusBoost(t *testing.T) {
	// Akku gibt 400 W fuer die Wallbox ab, Zuschuss 700 W: zaehlt nicht als
	// fehlender Ueberschuss, Reserve entfaellt.
	in := SurplusInput{GridW: 0, WallboxW: 6200, BatteryW: -400, BatteryValid: true, ReserveW: 100, BoostW: 700}
	if got, share := Surplus(in, false); got != 6200 || share != 0 {
		t.Fatalf("mit Zuschuss: %v / %v", got, share)
	}
	// Entlaedt mehr als der Zuschuss: nur der Rest zaehlt.
	in.BatteryW = -1000
	if got, _ := Surplus(in, false); got != 5900 {
		t.Fatalf("Entladung ueber Zuschuss: %v", got)
	}
}
