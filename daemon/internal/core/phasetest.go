package core

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// Phasentest: Befehle, die der Nutzer auf der Seite Regelung von Hand
// ausloest (<prefix>cmd/phasetest, nicht retained). Sie gehen auch im
// Trockenlauf an die Box, weil sie ausdruecklich angefordert werden.
//
//	current:N  Ladestrom der Box auf N A (0 = Pause)
//	phases:1   Stromkreis L1 = Grenze, L2/L3 = 0 -> Box laedt 1-phasig
//	phases:3   Stromkreis wie vor dem Test (bzw. Grenze auf allen Phasen)
func (e *Engine) phaseTestHandler(_ mqtt.Client, msg mqtt.Message) {
	if msg.Retained() {
		return // nie einen alten Befehl nach einem Neustart ausfuehren
	}
	cmd := strings.TrimSpace(string(msg.Payload()))
	go e.runPhaseTest(cmd)
}

func (e *Engine) runPhaseTest(cmd string) {
	e.mu.Lock()
	ctl := e.control
	e.mu.Unlock()
	if ctl == nil {
		e.decision("Phasentest: " + cmd + " nicht möglich, Easee nicht verbunden")
		return
	}
	name, arg, _ := strings.Cut(cmd, ":")
	n, err := strconv.Atoi(arg)
	if err != nil {
		e.decision(fmt.Sprintf("Phasentest: unbekannter Befehl %q", cmd))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var text string
	switch {
	case name == "current" && n >= 0 && n <= 32:
		text = fmt.Sprintf("Ladestrom %d A", n)
		if n == 0 {
			text = "Ladestrom 0 A (Pause)"
		}
		err = ctl.SetChargerCurrent(ctx, n)
	case name == "phases" && (n == 1 || n == 3):
		e.mu.Lock()
		if e.circuitBefore == nil {
			before := [3]int{int(e.circuitDyn[0]), int(e.circuitDyn[1]), int(e.circuitDyn[2])}
			e.circuitBefore = &before
		}
		before := *e.circuitBefore
		limit := e.cfg.Charging.MaxCurrent1P
		e.mu.Unlock()
		if n == 1 {
			text = fmt.Sprintf("Stromkreis %d/0/0 A (1-phasig)", limit)
			err = ctl.SetCircuitCurrent(ctx, limit, 0, 0)
		} else {
			p := before
			if p[0] <= 0 || p[1] <= 0 || p[2] <= 0 {
				p = [3]int{limit, limit, limit}
			}
			text = fmt.Sprintf("Stromkreis %d/%d/%d A (3-phasig, wie vor dem Test)", p[0], p[1], p[2])
			err = ctl.SetCircuitCurrent(ctx, p[0], p[1], p[2])
		}
	default:
		e.decision(fmt.Sprintf("Phasentest: unbekannter Befehl %q", cmd))
		return
	}
	if err != nil {
		e.decision("Phasentest: " + text + " FEHLER: " + err.Error())
		return
	}
	e.decision("Phasentest: gesendet " + text)
}
