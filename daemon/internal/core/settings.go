package core

import (
	"encoding/json"
	"os"
	"path/filepath"

	"easeelox/internal/config"
	"easeelox/internal/loxone"
)

// Settings sind die Werte, die Loxone (oder die Uebersichtsseite) zur
// Laufzeit per MQTT setzt. Sie ueberleben einen Neustart in state.json.
type Settings struct {
	Mode                int     `json:"mode"`
	MinCurrent          int     `json:"min_current"`
	ManualCurrent       float64 `json:"manual_current"` // A, 0,1-A-Schritte, 0 = Pause
	BatteryPriority     bool    `json:"battery_priority"`
	BatterySoCThreshold int     `json:"battery_soc_threshold"`
	BatteryBoostW       int     `json:"battery_boost_w"`   // Akku-Zuschuss in W, 0 = aus
	BatteryBoostSoC     int     `json:"battery_boost_soc"` // ab diesem SoC (%)
	ToleranceW          int     `json:"tolerance_w"`       // Spielraum ueber der Loxone-Empfehlung
	Phases              int     `json:"phases"`
	// Stopped: Loxone-Wallbox-Baustein meldet "Laden erlaubt" = 0
	// (Stopp-Knopf, App-Pause). Pausiert in jedem Modus.
	Stopped bool `json:"stopped"`
	// Zielladung: Ziel-SoC (%) und Uhrzeit (Minuten nach Mitternacht).
	TargetSoC int `json:"target_soc"`
	TargetMin int `json:"target_min"`
}

func defaultSettings(c *config.Config) Settings {
	return Settings{
		Mode:                c.Charging.DefaultMode,
		MinCurrent:          c.Charging.DefaultMinCurrent,
		ManualCurrent:       float64(c.Charging.DefaultManualCurrent),
		BatteryPriority:     c.Charging.BatteryPriority,
		BatterySoCThreshold: c.Charging.BatterySoCThreshold,
		BatteryBoostW:       c.Charging.BatteryBoostW,
		BatteryBoostSoC:     c.Charging.BatteryBoostSoC,
		ToleranceW:          c.Charging.ToleranceW,
		Phases:              c.Charging.Phases,
		TargetSoC:           c.Charging.DefaultTargetSoC,
		TargetMin:           c.Charging.DefaultTargetMin,
	}
}

// loadSettings liest state.json; fehlt die Datei oder ein Wert, gelten die
// Startwerte aus config.json. Ungueltige Werte werden korrigiert.
func loadSettings(path string, c *config.Config) Settings {
	s := defaultSettings(c)
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s.sanitize(c)
}

func (s Settings) sanitize(c *config.Config) Settings {
	d := defaultSettings(c)
	if !config.ValidMode(s.Mode) {
		s.Mode = d.Mode
	}
	if s.MinCurrent < c.Charging.MinCurrent || s.MinCurrent > c.Charging.MaxCurrent3P {
		s.MinCurrent = d.MinCurrent
	}
	if s.ManualCurrent != 0 && (s.ManualCurrent < float64(c.Charging.MinCurrent) || s.ManualCurrent > float64(c.Charging.MaxCurrent3P)) {
		s.ManualCurrent = d.ManualCurrent
	}
	if s.BatteryBoostSoC < 50 || s.BatteryBoostSoC > 100 {
		s.BatteryBoostSoC = d.BatteryBoostSoC
	}
	if s.ToleranceW < 0 || s.ToleranceW > 2000 {
		s.ToleranceW = d.ToleranceW
	}
	if s.BatteryBoostW < 0 || s.BatteryBoostW > 3000 {
		s.BatteryBoostW = d.BatteryBoostW
	}
	if s.BatterySoCThreshold < 80 || s.BatterySoCThreshold > 100 {
		s.BatterySoCThreshold = d.BatterySoCThreshold
	}
	if s.Phases != 0 && s.Phases != 1 && s.Phases != 3 {
		s.Phases = d.Phases
	}
	if s.TargetSoC < 10 || s.TargetSoC > 100 {
		s.TargetSoC = d.TargetSoC
	}
	if s.TargetMin < 0 || s.TargetMin >= 24*60 {
		s.TargetMin = d.TargetMin
	}
	return s
}

// saveSettings schreibt atomar (temp + rename), damit ein Stromausfall
// waehrend des Schreibens keine halbe Datei hinterlaesst.
func saveSettings(path string, s Settings) error {
	return writeFileAtomic(path, mustJSON(s, true))
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-"+filepath.Base(path))
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	_ = os.Chmod(tmp.Name(), 0o644)
	return os.Rename(tmp.Name(), path)
}

func mustJSON(v any, pretty bool) []byte {
	var b []byte
	if pretty {
		b, _ = json.MarshalIndent(v, "", "  ")
	} else {
		b, _ = json.Marshal(v)
	}
	return b
}

// Letzte bekannte Eintraege des Loxone-Weckers (alarm.json neben
// state.json). Sie gelten nach einem Neustart, bis der Miniserver wieder
// verbunden ist. nil = noch nie gelesen.
func alarmPath(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "alarm.json")
}

func loadAlarm(statePath string) []loxone.AlarmEntry {
	if statePath == "" {
		return nil
	}
	data, err := os.ReadFile(alarmPath(statePath))
	if err != nil {
		return nil
	}
	var a []loxone.AlarmEntry
	if json.Unmarshal(data, &a) != nil {
		return nil
	}
	if a == nil {
		a = []loxone.AlarmEntry{}
	}
	return a
}

func saveAlarm(statePath string, a []loxone.AlarmEntry) error {
	if statePath == "" {
		return nil
	}
	data, _ := json.Marshal(a)
	p := alarmPath(statePath)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
