# Einstellungen (`config.json`)

Die Weboberfläche schreibt `config/plugins/easeelox/config.json`; der Dienst
startet nach „Speichern“ neu. Passwörter liegen verschlüsselt vor (Schlüssel
`secret.key` im selben Ordner). Fehlende Werte ergänzt der Dienst mit den
Standardwerten unten (`easeelox defaults` gibt sie vollständig aus).

Werte, die Loxone zur Laufzeit per `set/…` ändert (Modus, Ströme,
Hausspeicher-Werte, Phasen, Ziel), stehen zusätzlich in `state.json` und haben
dort Vorrang; die Werte hier sind dann nur Startwerte.

## `easee`

| Feld | Standard | Bedeutung |
|---|---|---|
| `username`, `password` | – | Easee-Konto (Login-Test auf der Seite Konto speichert sofort) |
| `charger_id`, `charger_name` | – | gewählte Wallbox (bei genau einer Box automatisch) |

## `mqtt`

| Feld | Standard | Bedeutung |
|---|---|---|
| `use_local_broker` | true | Broker aus den LoxBerry-Einstellungen |
| `host`, `port`, `username`, `password` | –, 1883 | eigener Broker |
| `topic_prefix` | `easeelox/` | Präfix aller Topics |
| `client_id` | `easeelox` | MQTT-Client-ID |
| `publish_raw` | false | alle Easee-Rohwerte unter `raw/` |

## `sources`

| Feld | Standard | Bedeutung |
|---|---|---|
| `surplus_mode` | `grid` | `grid`, `loxone` (`in/surplus_w`) oder `recommend` (`in/recommend_kw` + Spielraum) |
| `grid_power`, `battery_soc`, `battery_power`, `car_soc` | leer | je Quelle: `topic`, `json_key` (Pfad mit Punkten), `invert`, `factor`. Leeres Topic = Wert kommt von Loxone (`in/grid_w`, `in/battery_soc`, `in/battery_w`) |
| `car_soc_mode` | `loxone` | `none`, `loxone` (`in/car_soc`) oder `topic` |
| `stale_after_s` | 60 | Leistungswerte gelten so lange; SoC-Werte 30 min |

## `charging`

| Feld | Standard | Bedeutung |
|---|---|---|
| `voltage` | 230 | Netzspannung für kW ↔ A |
| `min_current` | 6 | kleinster Ladestrom |
| `max_current_1p`, `max_current_3p` | 16, 16 | Grenzen Fahrzeug/Installation (der Box-Maximalstrom gilt zusätzlich) |
| `reserve_w` | 200 | Abstand zum Überschuss (Quelle `grid`), darf negativ sein |
| `default_mode` | 1 | Startmodus |
| `default_min_current`, `default_manual_current` | 6, 10 | Startwerte Min./Manuell |
| `battery_priority`, `battery_soc_threshold`, `battery_hysteresis` | true, 90, 3 | Hausspeicher-Vorrang (Quelle `grid`) |
| `battery_boost_soc`, `battery_boost_w` | 90, 700 | Hausspeicher-Zuschuss ab SoC |
| `tolerance_w` | 200 | Spielraum über der Empfehlung (Quelle `recommend`) |
| `phases` | 0 | 0 automatisch, 1, 3 |
| `default_target_soc`, `default_target_min` | 80, 420 | Zielladung: Ziel-SoC und Uhrzeit (Minuten nach Mitternacht); Ziel für Weckereinträge ohne Zahl |
| `car_capacity_kwh` | 77 | nutzbare Akkugröße des Fahrzeugs – **an das eigene Fahrzeug anpassen** |
| `charge_efficiency` | 0.9 | Ladewirkungsgrad |
| `target_buffer_min` | 30 | Puffer vor der Zielzeit |

## `control`

| Feld | Standard | Bedeutung |
|---|---|---|
| `mode` | `dry` | `dry` Trockenlauf, `live`, `off` |
| `loop_s`, `average_s`, `send_interval_s` | 10, 60, 30 | Takt, Mittelung, Mindestabstand fürs Erhöhen |
| `start_delay_s`, `stop_delay_s`, `restart_lock_s` | 180, 300, 300 | PV-Start, PV-Pause, Sperre nach Pause |
| `start_boost_s` | 180 | Startschub mit vollem Strom (0 = aus) |
| `phase_auto` | `dry` | Phasenautomatik `off`, `dry`, `live` |
| `to_1phase_w`, `to_1phase_delay_s` | 4000, 300 | Schwelle/Zeit für 3 → 1 |
| `to_3phase_w`, `to_3phase_delay_s` | 4400, 600 | Schwelle/Zeit für 1 → 3 |
| `phase_switch_lock_s`, `phase_switch_max_day` | 900, 6 | Sperre, Wechsel pro Tag |
| `phase_switch_method` | `circuit` | `circuit` (Stromkreis-Grenzen). Mit `phase_mode` schaltet das Plugin die Phasen im Live-Betrieb nicht um |

## `loxone` (Wecker für die Zielladung)

| Feld | Standard | Bedeutung |
|---|---|---|
| `alarm_enabled` | false | Ziel und Uhrzeit aus dem Wecker lesen |
| `alarm_name` | `Fahrzeug fertig um` | Name des Wecker-Bausteins |
| `use_loxberry`, `ms_no` | true, 1 | Adresse und Zugang des Miniservers aus LoxBerry übernehmen |
| `host`, `port`, `username`, `password` | –, 80 | sonst eigener Zugang (Benutzer braucht nur Sichtrecht auf den Wecker) |

## `dashboard`

| Schlüssel | Standard | Bedeutung |
|---|---|---|
| `public` | false | [Dashboard](dashboard.md) auch ohne Anmeldung unter `/plugins/easeelox/` zeigen |

## Dateien auf dem LoxBerry

| Datei | Zweck |
|---|---|
| `config/plugins/easeelox/config.json` | Einstellungen |
| `config/plugins/easeelox/secret.key` | Schlüssel für die Passwörter |
| `config/plugins/easeelox/state.json` | zuletzt gesetzter Modus und Vorgaben |
| `config/plugins/easeelox/alarm.json` | zuletzt gelesene Weckereinträge |
| `config/plugins/easeelox/circuit.json` | eigene 1-phasige Umschaltung und die Stromkreis-Grenzen davor |
| `config/plugins/easeelox/session.json` | Zähler der laufenden Ladung („Diese Ladung“, PV-Anteil), übersteht Neustart und Update |
| `config/plugins/easeelox/energy.json` | Geladene Energie je Tag für das Dashboard, übersteht Neustart und Update |
| `config/plugins/easeelox/history.json` | Kopie des Ladeverlaufs (24 h) für das Dashboard, aktuell in `log/plugins/easeelox/` |
| `config/plugins/easeelox/loxone_token.json` | Token für den Miniserver |
| `data/plugins/easeelox/decisions.log` | Entscheidungsprotokoll, 14 Tage |
| `log/plugins/easeelox/easeelox.log` | Dienst-Log |
| `log/plugins/easeelox/live.json` | Momentaufnahme für die Oberfläche |
