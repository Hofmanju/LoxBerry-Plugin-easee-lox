# MQTT-Topics

Präfix Standard `easeelox/` (einstellbar). Alle Werte als Klartext, Zahlen mit Punkt.

## Vom Plugin (`state/…`, retained)

| Topic | Bedeutung |
|---|---|
| `state/mode` | aktiver Modus 1–5 |
| `state/mode_name` | Modus als Text |
| `state/status` | Status als Text |
| `state/status_code` | 0 kein Fahrzeug, 1 wartet, 2 lädt PV, 3 lädt Netz, 4 pausiert, 5 Phasenwechsel, 6 fertig, 9 Fehler |
| `state/power_w` | Ladeleistung W |
| `state/current_a` | Ladestrom-Vorgabe A |
| `state/phases` | aktive Phasen |
| `state/surplus_w` | Überschuss W (gemittelt) |
| `state/surplus_now_w` | Überschuss W (aktuell) |
| `state/session_kwh` | Energie dieser Ladung kWh, seit dem Anstecken. Bleibt nach dem Abstecken stehen, bis wieder ein Fahrzeug angesteckt wird |
| `state/session_pv_share` | PV-Anteil dieser Ladung % |
| `state/total_kwh` | Zählerstand Box |
| `state/car_connected` | Fahrzeug angesteckt 0/1 (ist die Box offline: letzter Stand) |
| `state/car_soc` | Fahrzeug-SoC % |
| `state/grid_w` | Netzleistung W |
| `state/battery_soc` | Hausspeicher-SoC % |
| `state/battery_w` | Hausspeicher-Leistung W |
| `state/battery_priority_active` | Hausspeicher-Vorrang gerade aktiv 0/1 (nur Quelle Netzleistung) |
| `state/battery_boost_active` | Hausspeicher-Zuschuss aktiv 0/1 |
| `state/spielraum_w` | aktueller Spielraum über der Empfehlung W |
| `state/target_kw` | Freigabe kW für den Wallbox-Baustein, nie unter der 3-phasigen Mindestleistung (4,2 kW), auch in Pause |
| `state/release_kw` | freigegebene Ladeleistung kW (echter Reglerwert, 0 in Pause) |
| `state/warning` | Warnung, wenn ein angestecktes Fahrzeug 10 min ohne guten Grund nicht lädt (Text, - = keine) |
| `state/test_surplus_w` | laufender Testüberschuss W, 0 = keiner |
| `state/op_mode` | Easee-Betriebszustand 1–6 |
| `state/power_kw` | Ladeleistung kW |
| `state/allow` | Laden erlaubt (von Loxone) 0/1 |
| `state/phase_auto` | Phasenautomatik off / dry / live |
| `state/phase_switches_today` | automatische Phasenwechsel heute (ohne Moduswechsel) |
| `state/control` | Regler: aus / trockenlauf / aktiv |
| `state/control_reason` | Begründung der letzten Entscheidung (Text) |
| `state/target_soc` | Zielladung: Ziel-SoC % |
| `state/target_time` | Zielladung: Uhrzeit (Text) |
| `state/target_label` | Zielladung als Text, immer 14 Zeichen (Ziel 80% 07:30), für KNX/Statusbaustein |
| `state/target_start` | Zielladung: Start volle Leistung (Text, - = keiner) |
| `state/target_when` | Zielladung: Zeitpunkt als Text (07:30, morgen 08:30, Mo 07:30) |
| `state/alarm_status` | Verbindung zum Loxone-Wecker (Text) |
| `state/target_charge` | Regler will laden 0/1 |
| `state/target_current_a` | Regler-Ziel Ladestrom A |
| `state/target_phases` | Regler-Ziel Phasen |

Zusätzlich das Echo der Vorgaben (`state/min_current`, `state/manual_current`, `state/battery_priority`, `state/battery_soc_threshold`, `state/battery_boost_w`, `state/battery_boost_soc`, `state/tolerance_w`, `state/phases_setting`).

## Verbindung (`bridge/…`)

| Topic | Bedeutung |
|---|---|
| `bridge/status` | 1 online / 0 offline (Last Will) |
| `bridge/signalr` | connected/disconnected |
| `bridge/heartbeat` | Unix-Zeit alle 60 s (Watchdog) |

## An das Plugin (`set/…` und `in/…`)

Vorgaben am besten retained senden (Loxone: `retain <topic> <v>`).

| Topic | Bedeutung | Werte |
|---|---|---|
| `set/mode` | Lademodus | 1–5, 99 = Manuell |
| `set/target_soc` | Zielladung: Ziel-SoC | 10–100 % |
| `set/target_time` | Zielladung: Uhrzeit | Stunden (7,5) oder 07:30 |
| `set/min_current` | Mindeststrom | 6–32 A |
| `set/manual_current` | Strom Manuell | 0, 6–32 A |
| `set/manual_kw` | Leistung Manuell (Wallbox-Baustein „Limit“) | 0 = Pause, kW |
| `set/battery_priority` | Hausspeicher-Vorrang (nur Quelle Netzleistung) | 0/1 |
| `set/battery_soc_threshold` | SoC-Schwelle Hausspeicher (nur Quelle Netzleistung) | 80–100 % |
| `set/battery_boost_soc` | Hausspeicher-Zuschuss ab SoC | 50–100 % |
| `set/battery_boost_w` | Hausspeicher-Zuschuss / erhöhter Spielraum | 0–3000 W |
| `set/tolerance_w` | Spielraum über Empfehlung | 0–2000 W |
| `in/recommend_kw` | Empfehlung Energiemanager (Quelle „Empfehlung“) | kW |
| `set/phases` | Phasen | 0 auto, 1, 3 |
| `set/allow` | Laden erlaubt (Wallbox-Baustein, Ausgang „Laden erlaubt“), 0 = Pause in jedem Modus | 0/1 |
| `in/grid_w` | Netzleistung (wenn kein Topic eingetragen) | W, Bezug + |
| `in/battery_soc` | Hausspeicher-SoC (wenn kein Topic) | 0–100 % |
| `in/battery_w` | Hausspeicher-Leistung (wenn kein Topic) | W, Laden + |
| `in/car_soc` | Fahrzeug-SoC | 0–100 % |
| `in/surplus_w` | Überschuss (nur wenn Loxone rechnet) | W |

## Befehle (`cmd/…`)

Nicht retained senden; retained Nachrichten ignoriert das Plugin.

| Topic | Bedeutung | Werte |
|---|---|---|
| `cmd/test_surplus` | Testüberschuss für 15 min, siehe [Regelung](regelung.md) | 500–11000 W, 0 = beenden |

## Rohwerte (optional)

Mit „Easee-Rohwerte senden“ (Konto) zusätzlich alle Easee-Beobachtungen unter `raw/<name>`. Personenbezogene Werte (RFID, ICCID, WLAN-Name, MAC) werden nie gesendet.
