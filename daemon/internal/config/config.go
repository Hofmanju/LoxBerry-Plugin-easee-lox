// Package config liest config.json, die einzige Konfigurationsdatei des
// Dienstes. Die Weboberflaeche (api.cgi) schreibt sie, der Dienst liest sie
// beim Start. Aufbau und Passwort-Verschluesselung stammen aus EaseeMQTT
// v0.1.12 (MIT), die Abschnitte sources/charging/control sind neu.
package config

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
)

type EaseeConfig struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	ChargerID   string `json:"charger_id"`
	ChargerName string `json:"charger_name"`
}

// MQTTConfig enthaelt immer die tatsaechlich zu verwendenden Broker-Werte.
// Ob sie vom lokalen LoxBerry-Broker stammen, entscheidet api.cgi beim
// Speichern; der Dienst selbst kennt general.json nicht.
type MQTTConfig struct {
	UseLocalBroker bool   `json:"use_local_broker"` // nur fuer die Oberflaeche
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	TopicPrefix    string `json:"topic_prefix"`
	ClientID       string `json:"client_id"`
	// PublishRaw: alle Easee-Rohwerte zusaetzlich unter <prefix>raw/<name>.
	PublishRaw bool `json:"publish_raw"`
}

// Source beschreibt einen Eingangswert, der von einem MQTT-Topic gelesen
// wird. JSONKey ist optional: leer = Payload ist direkt die Zahl, sonst ein
// Pfad mit Punkten in ein JSON-Objekt (z.B. "ENERGY.Power"). Invert dreht
// das Vorzeichen, Factor rechnet Einheiten um (z.B. 1000 fuer kW -> W).
type Source struct {
	Topic   string  `json:"topic"`
	JSONKey string  `json:"json_key"`
	Invert  bool    `json:"invert"`
	Factor  float64 `json:"factor"`
}

func (s Source) Enabled() bool { return strings.TrimSpace(s.Topic) != "" }

// SourcesConfig: Netzleistung (Bezug positiv, Einspeisung negativ - nach
// Invert/Factor), BYD-SoC in %, BYD-Leistung (Laden positiv, Entladen
// negativ - nach Invert/Factor), Auto-SoC in %.
type SourcesConfig struct {
	// SurplusMode: "grid" = Ueberschuss aus Netzleistung berechnen,
	// "loxone" = Loxone schickt den fertigen Ueberschuss auf
	// <prefix>in/surplus_w.
	SurplusMode  string `json:"surplus_mode"`
	GridPower    Source `json:"grid_power"`
	BatterySoC   Source `json:"battery_soc"`
	BatteryPower Source `json:"battery_power"`
	// CarSoCMode: "none", "loxone" (<prefix>in/car_soc) oder "topic".
	CarSoCMode string `json:"car_soc_mode"`
	CarSoC     Source `json:"car_soc"`
	// StaleAfterS: ein Eingang ohne neuen Wert gilt danach als ausgefallen.
	StaleAfterS int `json:"stale_after_s"`
}

// ChargingConfig: Grenzen des Autos/der Installation und Startwerte fuer
// die Einstellungen, die Loxone spaeter per MQTT aendern kann.
type ChargingConfig struct {
	Voltage      int `json:"voltage"`
	MinCurrent   int `json:"min_current"`    // A, Untergrenze fuer jede Ladung
	MaxCurrent1P int `json:"max_current_1p"` // A, Auto 1-phasig
	MaxCurrent3P int `json:"max_current_3p"` // A, Auto/Box 3-phasig
	ReserveW     int `json:"reserve_w"`

	// Startwerte (Loxone kann sie per easeelox/set/... aendern, der zuletzt
	// gesetzte Wert steht dann in state.json).
	DefaultMode          int  `json:"default_mode"`
	DefaultMinCurrent    int  `json:"default_min_current"`
	DefaultManualCurrent int  `json:"default_manual_current"`
	BatteryPriority      bool `json:"battery_priority"`
	BatterySoCThreshold  int  `json:"battery_soc_threshold"`
	BatteryHysteresis    int  `json:"battery_hysteresis"`
	// BatteryBoostW: Akku-Zuschuss ueber der Schwelle (W), 0 = aus.
	BatteryBoostW int `json:"battery_boost_w"`
	// ToleranceW: Spielraum ueber der Loxone-Empfehlung (Quelle
	// "recommend") unterhalb der Zuschuss-Schwelle.
	ToleranceW int `json:"tolerance_w"`
	// BatteryBoostSoC: ab diesem Akku-SoC (%) gilt der Zuschuss.
	BatteryBoostSoC int `json:"battery_boost_soc"`
	Phases          int `json:"phases"` // 0 = automatisch, 1, 3

	// Zielladung: Startwerte fuer Ziel-SoC und Uhrzeit (Minuten nach
	// Mitternacht), Akkugroesse des Fahrzeugs, Ladeverluste und Puffer.
	DefaultTargetSoC int     `json:"default_target_soc"`
	DefaultTargetMin int     `json:"default_target_min"`
	CarCapacityKWh   float64 `json:"car_capacity_kwh"`
	ChargeEfficiency float64 `json:"charge_efficiency"`
	TargetBufferMin  int     `json:"target_buffer_min"`
}

// ControlConfig: Zeiten und Schwellen des Reglers.
type ControlConfig struct {
	// Mode: "off" = Regler aus, "dry" = Trockenlauf (rechnet, protokolliert,
	// sendet nichts an die Wallbox), "live" = steuert die Wallbox.
	Mode              string `json:"mode"`
	LoopS             int    `json:"loop_s"`
	AverageS          int    `json:"average_s"`
	SendIntervalS     int    `json:"send_interval_s"`
	StartDelayS       int    `json:"start_delay_s"`
	StopDelayS        int    `json:"stop_delay_s"`
	RestartLockS      int    `json:"restart_lock_s"`
	To3PhaseW         int    `json:"to_3phase_w"`
	To3PhaseDelayS    int    `json:"to_3phase_delay_s"`
	To1PhaseW         int    `json:"to_1phase_w"`
	To1PhaseDelayS    int    `json:"to_1phase_delay_s"`
	PhaseSwitchLockS  int    `json:"phase_switch_lock_s"`
	PhaseSwitchMaxDay int    `json:"phase_switch_max_day"`
	// PhaseSwitchMethod: "circuit" (dynamische Stromkreis-Grenzen).
	// "phase_mode" schaltet im Live-Betrieb gar nicht um.
	PhaseSwitchMethod string `json:"phase_switch_method"`
	// PhaseAuto: Phasenautomatik im Modus PV. "off" = nur die Vorgabe
	// set/phases, "dry" = Trockenlauf (protokolliert, was die Automatik
	// taete, die Box bleibt bei der Vorgabe), "live" = Automatik schaltet
	// (set/phases wird dann ignoriert).
	PhaseAuto string `json:"phase_auto"`
	// StartBoostS: Jede Ladung startet mit vollem Strom, bis das Auto
	// 30 s laedt, laengstens so viele Sekunden (0 = aus). Der Skoda
	// startet mit 6 A oft sehr langsam.
	StartBoostS int `json:"start_boost_s"`
}

// LoxoneConfig: direkte Verbindung zum Miniserver, um den Wecker fuer die
// Zielladung zu lesen (Uhrzeit, Wochentage, Ziel im Namen).
type LoxoneConfig struct {
	AlarmEnabled bool   `json:"alarm_enabled"`
	AlarmName    string `json:"alarm_name"`
	// UseLoxBerry: Adresse und Zugang des Miniservers aus den
	// LoxBerry-Einstellungen (api.cgi traegt sie beim Speichern ein).
	UseLoxBerry bool   `json:"use_loxberry"`
	MSNo        int    `json:"ms_no"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"password"`
}

// DashboardConfig: Live-Ansicht. Public gibt sie ohne Anmeldung frei; das
// werten nur die Seiten in webfrontend aus, nicht der Dienst.
type DashboardConfig struct {
	Public bool `json:"public"`
}

type Config struct {
	Easee    EaseeConfig    `json:"easee"`
	Loxone   LoxoneConfig   `json:"loxone"`
	MQTT     MQTTConfig     `json:"mqtt"`
	Sources  SourcesConfig  `json:"sources"`
	Charging ChargingConfig `json:"charging"`
	Control  ControlConfig  `json:"control"`

	Dashboard DashboardConfig `json:"dashboard"`
}

// Defaults liefert eine vollstaendig mit Startwerten belegte Konfiguration.
func Defaults() Config {
	return Config{
		Loxone: LoxoneConfig{AlarmName: "Fahrzeug fertig um", UseLoxBerry: true, MSNo: 1, Port: 80},
		MQTT:   MQTTConfig{UseLocalBroker: true, Port: 1883, TopicPrefix: "easeelox/", ClientID: "easeelox"},
		Sources: SourcesConfig{
			SurplusMode: "grid",
			GridPower:   Source{Factor: 1}, BatterySoC: Source{Factor: 1},
			BatteryPower: Source{Factor: 1}, CarSoC: Source{Factor: 1},
			CarSoCMode: "loxone", StaleAfterS: 60,
		},
		Charging: ChargingConfig{
			Voltage: 230, MinCurrent: 6, MaxCurrent1P: 16, MaxCurrent3P: 16, ReserveW: 200,
			DefaultMode: ModePV, DefaultMinCurrent: 6, DefaultManualCurrent: 10,
			BatteryPriority: true, BatterySoCThreshold: 90, BatteryHysteresis: 3, BatteryBoostW: 700, BatteryBoostSoC: 90, ToleranceW: 200, Phases: 0,
			DefaultTargetSoC: 80, DefaultTargetMin: 7 * 60, CarCapacityKWh: 77, ChargeEfficiency: 0.9, TargetBufferMin: 30,
		},
		Control: ControlConfig{
			Mode: "dry", LoopS: 10, AverageS: 60, SendIntervalS: 30,
			StartDelayS: 180, StopDelayS: 300, RestartLockS: 300,
			To3PhaseW: 4400, To3PhaseDelayS: 600, To1PhaseW: 4000, To1PhaseDelayS: 300,
			PhaseSwitchLockS: 900, PhaseSwitchMaxDay: 6,
			PhaseSwitchMethod: "circuit", StartBoostS: 180, PhaseAuto: "dry",
		},
	}
}

// Lademodi - wie in der bisherigen Loxone-App.
const (
	ModePV     = 1 // PV-Ueberschuss
	ModeMin    = 2 // Min. Ladeleistung
	ModeMax    = 3 // Max. Ladeleistung
	ModeManual = 4 // Manuell
	ModeTarget = 5 // Zielladung: bis Uhrzeit X auf Y % Fahrzeug-SoC
)

var ModeNames = map[int]string{
	ModePV:     "PV-Überschuss",
	ModeMin:    "Min. Ladeleistung",
	ModeMax:    "Max. Ladeleistung",
	ModeManual: "Manuell",
	ModeTarget: "Zielladung",
}

func ValidMode(m int) bool { _, ok := ModeNames[m]; return ok }

// Load liest config.json. Fehlende Felder behalten die Startwerte aus
// Defaults(), weil json.Unmarshal in eine vorbelegte Struktur schreibt.
func Load(path string) (*Config, error) {
	c := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config.json konnte nicht gelesen werden (%s): %w", path, err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("config.json ist kein gueltiges JSON (%s): %w", path, err)
	}
	// Passwoerter liegen verschluesselt vor (crypto.go). Ein Wert, der kein
	// Chiffrat sein kann, gilt als Klartext. Fehlt der Schluessel oder ist er
	// defekt, bleibt das Passwort leer: das Chiffrat selbst darf nie als
	// Passwort an Easee oder den Broker gehen.
	_, keyErr := loadKey(path)
	for name, p := range map[string]*string{"Easee": &c.Easee.Password, "MQTT": &c.MQTT.Password, "Miniserver": &c.Loxone.Password} {
		if plain, ok := Decrypt(path, *p); ok {
			*p = plain
		} else if keyErr != nil && looksEncrypted(*p) {
			log.Printf("Passwort fuer %s nicht lesbar (%v) - bitte in der Weboberflaeche neu eingeben", name, keyErr)
			*p = ""
		}
	}
	c.normalize()
	return &c, nil
}

func (c *Config) normalize() {
	d := Defaults()
	if c.MQTT.Port == 0 {
		c.MQTT.Port = d.MQTT.Port
	}
	if c.MQTT.TopicPrefix == "" {
		c.MQTT.TopicPrefix = d.MQTT.TopicPrefix
	}
	if !strings.HasSuffix(c.MQTT.TopicPrefix, "/") {
		c.MQTT.TopicPrefix += "/"
	}
	if c.Loxone.Port <= 0 {
		c.Loxone.Port = 80
	}
	if c.Loxone.MSNo <= 0 {
		c.Loxone.MSNo = 1
	}
	if strings.TrimSpace(c.Loxone.AlarmName) == "" {
		c.Loxone.AlarmName = d.Loxone.AlarmName
	}
	if c.MQTT.ClientID == "" {
		c.MQTT.ClientID = d.MQTT.ClientID
	}
	for _, s := range []*Source{&c.Sources.GridPower, &c.Sources.BatterySoC, &c.Sources.BatteryPower, &c.Sources.CarSoC} {
		if s.Factor == 0 {
			s.Factor = 1
		}
	}
	if c.Sources.SurplusMode != "loxone" && c.Sources.SurplusMode != "recommend" {
		c.Sources.SurplusMode = "grid"
	}
	switch c.Sources.CarSoCMode {
	case "none", "loxone", "topic":
	default:
		c.Sources.CarSoCMode = "loxone"
	}
	if c.Sources.StaleAfterS <= 0 {
		c.Sources.StaleAfterS = d.Sources.StaleAfterS
	}
	ch := &c.Charging
	if ch.Voltage <= 0 {
		ch.Voltage = d.Charging.Voltage
	}
	ch.MinCurrent = clamp(ch.MinCurrent, 6, 32, 6)
	ch.MaxCurrent1P = clamp(ch.MaxCurrent1P, ch.MinCurrent, 32, 16)
	ch.MaxCurrent3P = clamp(ch.MaxCurrent3P, ch.MinCurrent, 32, 16)
	if !ValidMode(ch.DefaultMode) {
		ch.DefaultMode = ModePV
	}
	ch.DefaultMinCurrent = clamp(ch.DefaultMinCurrent, ch.MinCurrent, ch.MaxCurrent3P, ch.MinCurrent)
	ch.DefaultManualCurrent = clamp(ch.DefaultManualCurrent, ch.MinCurrent, ch.MaxCurrent3P, 10)
	ch.BatterySoCThreshold = clamp(ch.BatterySoCThreshold, 80, 100, 90)
	if ch.ToleranceW < 0 || ch.ToleranceW > 2000 {
		ch.ToleranceW = 200
	}
	if ch.BatteryBoostSoC < 50 || ch.BatteryBoostSoC > 100 {
		ch.BatteryBoostSoC = 90
	}
	if ch.BatteryBoostW < 0 || ch.BatteryBoostW > 3000 {
		ch.BatteryBoostW = 0
	}
	if ch.BatteryHysteresis < 0 || ch.BatteryHysteresis > 20 {
		ch.BatteryHysteresis = d.Charging.BatteryHysteresis
	}
	if ch.Phases != 1 && ch.Phases != 3 {
		ch.Phases = 0
	}
	if c.Control.LoopS <= 0 {
		c.Control.LoopS = d.Control.LoopS
	}
	if c.Control.AverageS < c.Control.LoopS {
		c.Control.AverageS = c.Control.LoopS
	}
	switch c.Control.Mode {
	case "off", "dry", "live":
	default:
		c.Control.Mode = "dry"
	}
	if c.Control.StartBoostS < 0 || c.Control.StartBoostS > 900 {
		c.Control.StartBoostS = d.Control.StartBoostS
	}
	switch c.Control.PhaseAuto {
	case "off", "dry", "live":
	default:
		c.Control.PhaseAuto = "dry"
	}
	if c.Control.PhaseSwitchMethod != "phase_mode" {
		c.Control.PhaseSwitchMethod = "circuit"
	}
}

// clamp begrenzt v auf [lo, hi]; 0 (= nicht gesetzt) wird zu def.
func clamp(v, lo, hi, def int) int {
	if v == 0 {
		v = def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Missing nennt, was fuer den Betrieb noch fehlt. Leer = startklar.
func (c *Config) Missing() []string {
	var m []string
	if c.Easee.Username == "" || c.Easee.Password == "" {
		m = append(m, "Easee-Zugangsdaten")
	}
	if c.Easee.ChargerID == "" {
		m = append(m, "Wallbox (Charger-ID)")
	}
	if c.MQTT.Host == "" {
		m = append(m, "MQTT-Broker")
	}
	return m
}
