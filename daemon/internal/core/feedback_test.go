package core

import (
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"easeelox/internal/config"
	"easeelox/internal/easee"
)

// Offline (0) ist kein Abstecken: Der Loxone-Stopp muss bleiben.
func TestStopSurvivesOffline(t *testing.T) {
	b := newSimBox(t)
	b.e.settings.Mode = config.ModeMax
	b.run(2 * time.Minute)
	b.e.setHandler("allow")(nil, fakeMsg{"x", "0"})
	b.run(time.Minute)
	if b.dyn != 0 {
		t.Fatalf("Stopp muss pausieren: %v A", b.dyn)
	}
	b.obs(obsOpMode, 0)
	b.e.tick(b.now)
	b.run(2 * time.Minute)
	if !b.e.settings.Stopped || b.dyn != 0 {
		t.Fatalf("nach Offline: gestoppt=%v, %v A", b.e.settings.Stopped, b.dyn)
	}
}

// SignalR getrennt, Befehle gehen noch durch: Die PV faellt aus, die letzte
// gemeldete Ladeleistung bleibt stehen.
func TestStalePowerNoGridCharge(t *testing.T) {
	for _, mode := range []string{"grid", "recommend"} {
		t.Run(mode, func(t *testing.T) {
			b := newSimBox(t)
			b.e.cfg.Sources.SurplusMode = mode
			b.pv = 11500
			b.recommend(11.5)
			b.run(25 * time.Minute)
			if b.power() < 9000 {
				t.Fatalf("Vorbereitung: %v W", b.power())
			}
			b.e.HandleSignalRState(false)
			b.pv = 0
			kwh := 0.0
			for i := 0; i < 300; i++ { // 50 min
				b.now = b.now.Add(10 * time.Second)
				if b.op == 3 && b.dyn < 6 {
					b.op = 2
				} else if b.op == 2 && b.dyn >= 6 {
					b.op = 3
				}
				b.e.grid = sample{v: b.power() - b.pv, t: b.now}
				kwh += b.power() / 1000 / 360
				b.e.tick(b.now)
			}
			t.Logf("%.2f kWh aus dem Netz, zuletzt %.0f W", kwh, b.power())
			if b.power() > 0 || kwh > 0.6 {
				t.Fatalf("laedt aus dem Netz: %.2f kWh, zuletzt %.0f W", kwh, b.power())
			}
		})
	}
}

func circuitObs(b *simBox, p1, p2, p3 int) {
	b.circuit = [3]int{p1, p2, p3}
	b.report()
}

// Fremde Stromkreis-Grenzen (Betreiber, Lastmanagement) bleiben unberuehrt.
func TestForeignCircuitUntouched(t *testing.T) {
	for _, op := range []int{-1, 0, 1, 2} { // -1 = noch nie gemeldet
		for _, auto := range []string{"off", "live"} {
			b := newSimBox(t)
			b.e.cfg.Control.PhaseAuto = auto
			if op < 0 {
				b.e.opModeKnown = false
				for i, id := range []int{obsDynCircuitP1, obsDynCircuitP2, obsDynCircuitP3} {
					b.obs(id, []float64{10, 0, 0}[i])
				}
			} else {
				b.op = op
				circuitObs(b, 10, 0, 0)
			}
			b.circuit = [3]int{10, 0, 0}
			for i := 0; i < 60; i++ {
				b.now = b.now.Add(10 * time.Second)
				b.e.tick(b.now)
			}
			if b.circuits != 0 {
				t.Errorf("Status %d, Automatik %s: Stromkreis auf %v gesetzt", op, auto, b.circuit)
			}
		}
	}
}

// Nach einem Neustart kommt zuerst nur die Grenze fuer L1 an.
func TestCircuitPartialAfterRestart(t *testing.T) {
	e, _ := testEngine(t)
	e.cfg.Control.Mode = "live"
	fc := &fakeControl{}
	e.SetControl(fc)
	now := time.Now()
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "1", Timestamp: now})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsDynCircuitP1, Value: "20", Timestamp: now})
	e.tick(now)
	if len(fc.circuit) != 0 {
		t.Fatalf("20/20/20 ueberschrieben: %v", fc.circuit)
	}
}

// Neustart waehrend einer 1-phasigen Ladung: Beim Abstecken kommen die
// urspruenglichen 20/20/20 A zurueck, nicht 16/16/16.
func TestCircuitOriginalSurvivesRestart(t *testing.T) {
	b := newSimBox(t)
	circuitObs(b, 20, 20, 20)
	b.pv = 2000
	b.recommend(2)
	b.run(12 * time.Minute)
	if b.circuit != [3]int{16, 0, 0} {
		t.Fatalf("1-phasig erwartet: %v", b.circuit)
	}
	e2 := New(b.e.cfg, b.paths)
	e2.signalr = "connected"
	e2.SetControl(b)
	b.e = e2
	b.report()
	b.run(time.Minute)
	b.op = 1
	b.run(5 * time.Minute)
	if b.circuit != [3]int{20, 20, 20} {
		t.Fatalf("Originalwerte erwartet: %v", b.circuit)
	}
}

// Auch waehrend der Ladung wird eine fremde Grenze nicht angehoben, weder mit
// einer noch mit drei Phasen.
func TestForeignCircuitWhileCharging(t *testing.T) {
	for _, mode := range []int{config.ModePV, config.ModeMax} {
		b := newSimBox(t)
		b.e.settings.Mode = mode
		b.pv = 3000
		b.recommend(3)
		circuitObs(b, 10, 0, 0)
		b.run(20 * time.Minute)
		if b.circuits != 0 || b.op != 3 {
			t.Errorf("Modus %d: Stromkreis %v, %d Befehle, op %d", mode, b.circuit, b.circuits, b.op)
		}
	}
	// 1-phasig umschalten hebt eine kleinere Grenze auf L1 nicht an.
	b := newSimBox(t)
	circuitObs(b, 10, 10, 10)
	b.pv = 2000
	b.recommend(2)
	b.run(12 * time.Minute)
	if b.circuit != [3]int{10, 0, 0} {
		t.Fatalf("10/0/0 erwartet: %v", b.circuit)
	}
	b.op = 1
	b.run(5 * time.Minute)
	if b.circuit != [3]int{10, 10, 10} {
		t.Fatalf("10/10/10 erwartet: %v", b.circuit)
	}
}

// Ein Betreiber aendert die Grenze, waehrend das Plugin 1-phasig laedt: Beim
// Abstecken bleibt sein Wert.
func TestForeignCircuitAfterOwnSwitch(t *testing.T) {
	b := newSimBox(t)
	b.pv = 2000
	b.recommend(2)
	b.run(12 * time.Minute)
	if b.circuit != [3]int{16, 0, 0} {
		t.Fatalf("1-phasig erwartet: %v", b.circuit)
	}
	n := b.circuits
	circuitObs(b, 8, 0, 0)
	b.run(5 * time.Minute)
	b.op = 1
	b.run(5 * time.Minute)
	if b.circuit != [3]int{8, 0, 0} || b.circuits != n {
		t.Fatalf("fremde Grenze ueberschrieben: %v", b.circuit)
	}
}

// Update von 0.3.42 (ohne circuit.json) mitten in einer 1-phasigen Ladung:
// Nach dem Abstecken gibt das Plugin wie bisher 16/16/16 frei.
func TestCircuitMigration(t *testing.T) {
	b := newSimBox(t)
	b.e.circuitKnown, b.e.circuitMem, b.e.circuitPhases = false, circuitFile{}, 0
	b.op = 1
	circuitObs(b, 16, 0, 0)
	b.run(5 * time.Minute)
	if b.circuit != [3]int{16, 16, 16} {
		t.Fatalf("16/16/16 erwartet: %v", b.circuit)
	}
	if b.e.circuitMem.Own {
		t.Fatal("nach der Bestaetigung nichts mehr gemerkt")
	}
}

// Begrenzt die Box die eigene Grenze (Absicherung 13 A), bleibt sie als eigene
// erkannt, auch nach einem Neustart.
func TestCircuitClampedByBox(t *testing.T) {
	b := newSimBox(t)
	circuitObs(b, 20, 20, 20)
	b.pv = 2000
	b.recommend(2)
	for i := 0; i < 80; i++ {
		b.run(10 * time.Second)
		if b.circuit == [3]int{16, 0, 0} {
			b.circuit[0] = 13
		}
	}
	e2 := New(b.e.cfg, b.paths)
	e2.signalr = "connected"
	e2.SetControl(b)
	b.e, b.op = e2, 1
	b.run(5 * time.Minute)
	if b.circuit != [3]int{20, 20, 20} {
		t.Fatalf("20/20/20 erwartet: %v", b.circuit)
	}
}

// Fehler (5) hebt den Stopp nicht auf, echtes Abstecken schon. Offline bleibt
// car_connected stehen, und ein Stopp in dieser Zeit zaehlt.
func TestPlugState(t *testing.T) {
	b := newSimBox(t)
	allow := func(v string) { b.e.setHandler("allow")(nil, fakeMsg{"x", v}) }
	allow("0")
	b.obs(obsOpMode, 5)
	b.obs(obsOpMode, 2)
	if !b.e.settings.Stopped {
		t.Fatal("Fehler ist kein Abstecken")
	}
	allow("1")
	b.obs(obsOpMode, 0)
	if v := b.e.stateValues(); v["car_connected"] != "1" || v["status_code"] != "9" {
		t.Fatalf("offline: %v %v", v["car_connected"], v["status_code"])
	}
	allow("0")
	b.obs(obsOpMode, 3)
	if !b.e.settings.Stopped {
		t.Fatal("Stopp waehrend Offline muss gelten")
	}
	b.obs(obsOpMode, 1)
	b.obs(obsOpMode, 2)
	if b.e.settings.Stopped {
		t.Fatal("echtes Anstecken hebt den Stopp auf")
	}
}

// Netzleistung ueber in/grid_w, ohne eingetragenes Topic.
func TestGridFromLoxoneInput(t *testing.T) {
	e, _ := testEngine(t)
	e.cfg.Sources.GridPower.Topic = ""
	now := time.Now()
	e.tick(now)
	if e.surplusValid {
		t.Fatal("ohne Wert kein Ueberschuss")
	}
	e.grid = sample{v: -3000, t: now}
	e.tick(now)
	if !e.surplusValid {
		t.Fatalf("in/grid_w muss reichen: %s", e.surplusReason)
	}
}

// Der Phasentest haelt sich an den eingestellten Hoechststrom.
func TestPhaseTestLimit(t *testing.T) {
	e, _ := testEngine(t)
	fc := &fakeControl{}
	e.SetControl(fc)
	e.cfg.Charging.MaxCurrent3P = 10
	e.runPhaseTest("current:32")
	e.runPhaseTest("current:10")
	if fc.calls != 1 {
		t.Fatalf("nur 10 A erlaubt: %d Befehle", fc.calls)
	}
}

type subClient struct {
	mqtt.Client
	subs map[string]mqtt.MessageHandler
}

func (c *subClient) Subscribe(t string, _ byte, h mqtt.MessageHandler) mqtt.Token {
	c.subs[t] = h // wie paho: ein Empfaenger je Topic
	return &mqtt.DummyToken{}
}

// Netz- und Speicherleistung aus demselben JSON-Topic.
func TestSourcesShareTopic(t *testing.T) {
	e, _ := testEngine(t)
	e.cfg.Sources.GridPower = config.Source{Topic: "haus", JSONKey: "netz", Factor: 1}
	e.cfg.Sources.BatteryPower = config.Source{Topic: "haus", JSONKey: "akku", Factor: 1}
	c := &subClient{subs: map[string]mqtt.MessageHandler{}}
	e.subscribe(c)
	c.subs["haus"](c, fakeMsg{"haus", `{"netz":-3000,"akku":500}`})
	if e.grid.v != -3000 || e.batPower.v != 500 {
		t.Fatalf("Netz %v, Speicher %v", e.grid.v, e.batPower.v)
	}
}
