# Easee-Lox

LoxBerry-Plugin für die Easee-Wallbox. Easee-Lox regelt die Wallbox selbst:
Loxone wählt nur den Lademodus und zeigt Werte an, Überschuss-, Hausspeicher-,
Phasen- und Ziellogik laufen im Plugin. Das Plugin verbindet sich mit der
Easee-Cloud (SignalR), tauscht alle Werte über MQTT mit Loxone aus und liest
für die Zielladung den Wecker-Baustein direkt vom Miniserver.

Grundlage ist [EaseeMQTT v0.1.12](https://github.com/Holzmusik/LoxBerry-Plugin-EaseeMQTT)
(MIT). Herkunft der Teile: siehe `THIRD-PARTY-NOTICES.md`.

## Installation und Updates

1. Plugin-ZIP `easeelox-<version>.zip` aus dem neuesten
   [Release](https://github.com/Hofmanju/LoxBerry-Plugin-easee-lox/releases/latest) laden.
2. LoxBerry → Plugin-Verwaltung → ZIP installieren.

Das Programm liegt fertig kompiliert im ZIP (arm64, armhf, amd64); die
Installation braucht kein Go. Neue Versionen kommen über die automatischen
Updates von LoxBerry: In der Plugin-Verwaltung bei Easee-Lox die
automatischen Updates für Releases einschalten (oder nur benachrichtigen
lassen). Einstellungen bleiben bei Updates erhalten.

**Wichtig:** Andere Easee-Plugins (EaseeMQTT, easee_home) sollten nicht
gleichzeitig mit der Easee-Cloud verbunden sein (Rate-Limit pro IP).

## Ersteinrichtung

1. **Konto:** Easee-Zugang eintragen und „Testen“ (speichert sofort), Wallbox
   wählen. MQTT: lokalen LoxBerry-Broker verwenden.
2. **Quellen:** Netzleistung (Bezug positiv, sonst „Vorzeichen umkehren“),
   optional Hausspeicher-SoC/-Leistung und Fahrzeug-SoC. Jede Quelle kann ein
   beliebiges MQTT-Topic sein oder von Loxone kommen (`easeelox/in/...`).
   Ohne Fahrzeug-SoC lädt die Zielladung sicherheitshalber mit Mindeststrom.
3. **Regelung:** Akku des Fahrzeugs (kWh, Standard 77), Phasen. Die Regelung
   startet im **Trockenlauf** (rechnet und protokolliert, sendet nichts an die
   Wallbox); nach einer Kontrolle im Protokoll auf „live“ stellen. Die
   Phasenautomatik ebenfalls erst im Trockenlauf beobachten; sie setzt die
   Box auf Phasenmodus „automatisch“ voraus.
4. **Loxone:** Die Seite „Loxone-Import“ liefert die virtuellen Eingänge und
   Ausgangsbefehle. Im MQTT Gateway nur Topics abonnieren, für die es in der
   Loxone-Config einen passenden virtuellen Eingang gibt (die Firewall des
   Miniservers sperrt den LoxBerry sonst nach wiederholten 404).
   Das Gateway sendet nur Änderungen; nach dem Abonnieren eines neuen Topics
   den Wert im Datenverkehr einmal „neu senden“.
5. **Zielladung (optional):** Wecker-Baustein in Loxone anlegen (Standardname
   „Fahrzeug fertig um“), Einträge nach dem Muster „Pendeln 30“ oder
   „Fahrt Max“. Auf der Seite Regelung „Ziel und Uhrzeit aus dem
   Loxone-Wecker lesen“ einschalten; Miniserver und Zugang kommen aus den
   LoxBerry-Einstellungen oder werden eingetragen.

## Dokumentation

- [Regelung](docs/regelung.md): Lademodi, Überschuss, Hausspeicher, Phasen, Zielladung und Wecker
- [Loxone einrichten](docs/loxone.md): virtuelle Ein- und Ausgänge, Wallbox-Baustein, Wecker, KNX-Taster
- [Loxone-Beispiel-Config](beispiel/README.md): fertige Seite mit Wallbox-Baustein und Wecker, dazu Vorlagen für Ein- und Ausgänge
- [MQTT-Topics](docs/mqtt.md): vollständige Liste aller Topics
- [Einstellungen](docs/einstellungen.md): alle Werte der `config.json` mit Standardwerten
- [Dashboard](docs/dashboard.md): Live-Ansicht, auf Wunsch ohne Anmeldung
- [Fehlersuche](docs/fehlersuche.md): typische Probleme und Erfahrungen mit der Easee-Box
- [Änderungen](CHANGELOG.md)

## Lademodi

| Nr. | Modus | Verhalten des Reglers |
|---|---|---|
| 1 | PV-Überschuss | Start mit genug Überschuss für 6 A, Pause ohne, Neustart-Sperre |
| 2 | Min. Ladeleistung | immer Mindeststrom, Überschuss kommt dazu |
| 3 | Max. Ladeleistung | volle Leistung, 3-phasig (außer Phasen fest 1) |
| 4 | Manuell | fester Strom aus `set/manual_current` oder `set/manual_kw` (Loxone meldet 99) |
| 5 | Zielladung | PV-Überschuss bis zum errechneten Start, dann volle Leistung bis zum Ziel-SoC zur Uhrzeit (aus dem Loxone-Wecker oder `set/target_soc`/`set/target_time`) |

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
- Netzwert älter als 60 s: der letzte Überschuss gilt noch 5 min, danach kein
  Überschuss (`surplus_w` wird nicht gesendet).

## MQTT-Topics (Präfix `easeelox/`)

Die wichtigsten Topics; vollständige Liste in [docs/mqtt.md](docs/mqtt.md).

Von Loxone an das Plugin (retained empfohlen, die Loxone-Import-Seite nutzt `retain`):

| Topic | Wert |
|---|---|
| `set/mode` | 1–5 (99 = Manuell) |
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

Ein Tag `v<version>` (muss zu `VERSION` in `plugin.cfg` passen) baut über
GitHub Actions eine **Vorabversion** mit dem ZIP und `release.cfg`. LoxBerry
holt sie nicht automatisch. Nach dem Test auf GitHub beim Release „Set as a
pre-release“ aus- und „Set as the latest release“ einschalten, erst dann
verteilen es die automatischen Updates.
