# Easee-Lox

LoxBerry-Plugin für die Easee-Home-Wallbox. Easee-Lox soll die Wallbox selbst
regeln: Loxone wählt nur noch den Lademodus und zeigt Werte an, Überschuss-,
Batterie- und Phasenlogik laufen im Plugin.

**Stand 0.3.0 (Schritt 4 des Umsetzungsplans):** Das Plugin verbindet sich mit
der Easee-Cloud und dem MQTT-Broker, liest alle Eingangswerte, rechnet den
Überschuss und nimmt Modus und Vorgaben von Loxone entgegen. Der Regler läuft
standardmäßig im **Trockenlauf**: Er entscheidet über Strom und Phasen, zeigt
das in der Übersicht und schreibt es ins Protokoll, **sendet aber nichts an die
Wallbox**. Die bisherige Loxone-Logik läuft unverändert weiter.

Betriebsart (Seite Regelung, `control.mode`): `dry` Trockenlauf, `live` steuert
den Ladestrom über `set_dynamic_charger_current` (0 A = Pause), `off` nur lesen.

Regeln aus dem Phasentest (13.12.2026, ab 0.3.3):

- **Startschub:** Jede Ladung beginnt mit vollem Strom, bis das Auto 30 s
  lädt (höchstens `control.start_boost_s`, Standard 180 s), dann regelt der
  Regler herunter. Neue Sitzungen starten 3-phasig.
- **Phasen:** Wechsel über die Stromkreis-Grenzen (`dynamicCurrent` des
  Stromkreises, Box auf Phasenmodus „automatisch“). 3 → 1 geht während des
  Ladens (~5 min). Zurück auf 3 Phasen erst in einer neuen Sitzung
  (Abstecken); beim Abstecken werden die alten Grenzen wiederhergestellt.
- **Nach einer Pause** (auch nach dem Wechsel auf 1 Phase) wartet die Box
  auf Start. Der Regler sendet nach 30 s abwechselnd Fortsetzen und Start,
  aber nur, wenn in der Sitzung schon geladen wurde (höchstens 4 mal, alle
  2 min). Die Freischaltung per Karte bleibt beim Nutzer.

Grundlage ist [EaseeMQTT v0.1.12](https://github.com/Holzmusik/LoxBerry-Plugin-EaseeMQTT)
(MIT). Herkunft der Teile: siehe `THIRD-PARTY-NOTICES.md`.

## Installation

1. Plugin-ZIP `easeelox-<version>.zip` aus dem GitHub-Release (oder dem
   Build-Artefakt) herunterladen.
2. LoxBerry → Plugin-Verwaltung → ZIP installieren.

Das Programm liegt fertig kompiliert im ZIP (arm64, armhf, amd64). Die
Installation braucht weder Go noch Internetzugriff. Weil das Repo privat ist,
gibt es keine automatischen Updates: neue Versionen ebenfalls als ZIP
installieren. Einstellungen bleiben dabei erhalten.

**Wichtig:** EaseeMQTT und easee_home dürfen auf Dauer nicht parallel mit der
Easee-Cloud verbunden sein (Rate-Limit pro IP). Für den Testbetrieb in
Schritt 2 bis 4 geht es parallel, umgestellt wird in Schritt 7.

## Weboberfläche

| Seite | Inhalt |
|---|---|
| Übersicht | Verbindungsstatus, Lademodus umschalten, Live-Werte, Vorgaben wie aus Loxone |
| Konto | Easee-Login (ein erfolgreicher Test speichert sofort), Wallbox, MQTT-Broker |
| Quellen | MQTT-Topics für Netzleistung, BYD-SoC, BYD-Leistung, Auto-SoC mit JSON-Feld, Faktor, Vorzeichen. „Suchen“ liest alle Topics des Brokers 5 s mit. Daneben der zuletzt empfangene Wert |
| Regelung | Ströme, Reserve, Startwerte, Zeiten und Schwellen des Reglers |
| Loxone-Import | Fertige Zeilen für Virtuelle Eingänge und Ausgangsbefehle |
| Protokoll | Entscheidungen/Ereignisse, Dienst-Log, Easee-Rohwerte |

Ungespeicherte Änderungen werden am Feld, oben auf der Seite und im Menü
markiert.

## Lademodi

| Nr. | Modus | Verhalten des Reglers |
|---|---|---|
| 1 | PV-Überschuss | Start nach `start_delay_s` mit genug Überschuss für 6 A, Pause nach `stop_delay_s` ohne, Neustart-Sperre `restart_lock_s` |
| 2 | Min. Ladeleistung | immer Mindeststrom, Überschuss kommt dazu |
| 3 | Max. Ladeleistung | volle Leistung, 3-phasig (außer Phasen fest 1) |
| 4 | Manuell | fester Strom aus `set/manual_current` oder `set/manual_kw` |

## Überschuss

```
verfügbar = −Netzleistung + Ladeleistung Wallbox + Batterieanteil − Reserve
```

- Netzleistung nach Umrechnung: Bezug positiv, Einspeisung negativ.
- Batterieleistung nach Umrechnung: Laden positiv, Entladen negativ.
- Batterievorrang an und SoC unter Schwelle: Batterieanteil 0 (BYD lädt zuerst).
- SoC ab Schwelle oder Vorrang aus: Ladeleistung der BYD zählt als verfügbar.
- Entlädt die BYD, wird die Entladeleistung abgezogen.
- Hysterese (Standard 3 %): Vorrang endet bei Schwelle, beginnt wieder unter
  Schwelle − Hysterese. Ohne Batterie-SoC gilt der Vorrang als aktiv.
- Netzwert älter als 60 s: kein Überschuss (`surplus_w` wird nicht gesendet).

## MQTT-Topics (Präfix `easeelox/`)

Von Loxone an das Plugin (retained empfohlen, die Loxone-Import-Seite nutzt `retain`):

| Topic | Wert |
|---|---|
| `set/mode` | 1–4 |
| `set/min_current` | Mindeststrom in A |
| `set/manual_current` | Strom für Manuell in A |
| `set/manual_kw` | Leistung für Manuell in kW (z. B. vom Loxone-Wallbox-Baustein, Ausgang „Limit“); wird mit der Phasenzahl in A umgerechnet |
| `set/battery_priority` | 0/1 |
| `set/battery_soc_threshold` | 80–100 |
| `set/phases` | 0 = automatisch, 1, 3 |
| `in/grid_w` | Netzleistung in W (Bezug positiv), wenn auf der Quellen-Seite kein Topic eingetragen ist |
| `in/battery_soc` | BYD-SoC in %, wenn kein Topic eingetragen ist |
| `in/battery_w` | BYD-Leistung in W (Laden positiv), wenn kein Topic eingetragen ist |
| `in/car_soc` | Auto-SoC in %, wenn er aus Loxone kommt |
| `in/surplus_w` | fertiger Überschuss, nur wenn Loxone ihn rechnet |

Vom Plugin (alle retained, Klartext):

`state/mode`, `state/mode_name`, `state/status`, `state/status_code`
(0 kein Auto, 1 wartet, 2 lädt PV, 3 lädt Netz, 4 pausiert, 5 Phasenwechsel,
6 fertig, 9 Fehler), `state/power_w`, `state/power_kw` (für den Loxone-Wallbox-Baustein), `state/op_mode` (Easee-Betriebszustand 1 kein Auto, 2 wartet, 3 lädt, 4 fertig, 5 Fehler, 6 bereit), `state/current_a`, `state/phases`,
`state/surplus_w` (gemittelt), `state/surplus_now_w`, `state/battery_share_w`,
`state/session_kwh`, `state/session_pv_share`, `state/total_kwh`,
`state/car_connected`, `state/car_soc`, `state/grid_w`, `state/battery_soc`,
`state/battery_w`, `state/battery_priority_active`, `state/phase_switches_today`,
`state/control` (aus/an), Echo der Vorgaben (`state/min_current`, …),
`bridge/status` (1 online / 0 offline, Last Will; als Zahl, damit ein virtueller Eingang in Loxone ihn direkt versteht), `bridge/signalr`,
`bridge/heartbeat` (Unix-Zeit alle 60 s, nicht retained).

Optional (Konto → Rohwerte): alle Easee-Werte unter `raw/<name>`.
Personenbezogene Werte (RFID, ICCID, WLAN-Name, MAC) werden nie gesendet.

## Dateien auf dem LoxBerry

| Datei | Zweck |
|---|---|
| `config/plugins/easeelox/config.json` | Einstellungen der Weboberfläche (Passwörter verschlüsselt) |
| `config/plugins/easeelox/secret.key` | Schlüssel für die Passwörter |
| `config/plugins/easeelox/state.json` | zuletzt gesetzter Modus und Vorgaben |
| `log/plugins/easeelox/live.json` | Momentaufnahme für die Oberfläche (RAM) |
| `log/plugins/easeelox/decisions.log` | Protokoll |
| `log/plugins/easeelox/easeelox.log` | Dienst-Log |

## Entwicklung

```
cd daemon && go test ./...
./build.sh        # Tests + Programme für alle Architekturen + dist/easeelox-<version>.zip
```

Ein Tag `v<version>` baut über GitHub Actions ein Release mit dem ZIP.

## Umsetzungsplan

1. ✓ Konzept freigeben, Repo anlegen
2. ✓ Grundgerüst, Quellen-Seite, Live-Werte (dieser Stand)
3. ✓ Phasenumschaltung von Hand testen (Stromkreis-Grenzen)
4. ✓ Regler im Trockenlauf: rechnet und protokolliert, sendet nichts
5. Regler scharf schalten (PV-Überschuss, Min. Ladeleistung)
6. Auto-SoC einbinden
7. Loxone umbauen, easee_home und EaseeMQTT deinstallieren
