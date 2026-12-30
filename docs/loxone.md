# Loxone-Anbindung

Easee-Lox tauscht alle Werte über MQTT aus. Loxone bekommt Statuswerte über das
**LoxBerry MQTT Gateway** (virtuelle Eingänge) und schickt Vorgaben per UDP an
das Gateway (virtueller Ausgang). Die Seite **Loxone-Import** im Plugin zeigt
alle Zeilen fertig zum Kopieren, passend zum eingestellten Präfix.

## 1. Statuswerte in Loxone (Plugin → Loxone)

1. In Loxone Config je benötigtem Wert einen **virtuellen Eingang** anlegen.
   Name = Topic mit `_` statt `/`, z. B. `easeelox_state_power_kw`
   (Spalte 1 der Loxone-Import-Seite, dort Protokoll „HTTP“ wählen). Für Texte (`status`, `target_label`,
   `target_when`, `alarm_status`, `control_reason`) einen **virtuellen
   Texteingang** verwenden.
2. Config auf den Miniserver laden.
3. Erst danach im LoxBerry → MQTT Gateway → Abonnements genau diese Topics
   anhaken. Kein Wildcard-Abo auf `easeelox/#`.

> **Wichtig – Firewall des Miniservers:** Ab Firmware 17.3.11 sperrt die
> Application Firewall den LoxBerry, wenn das Gateway wiederholt an nicht
> vorhandene Eingänge sendet (404 → nach ca. 16 Fehlern 429 für *alle* Werte).
> Darum nur Topics abonnieren, für die es einen virtuellen Eingang gibt.

> Das Gateway sendet nur Änderungen. Nach dem Abonnieren eines neuen Topics
> den Wert unter MQTT Gateway → Datenverkehr einmal „neu senden“, sonst bleibt
> der Eingang leer, bis sich der Wert ändert. Das Plugin wiederholt alle Werte
> zwar jede Minute, das Gateway filtert unveränderte aber heraus.

Typische Auswahl für den Wallbox-Baustein und die Visualisierung:

| Virtueller Eingang | Verwendung |
|---|---|
| `easeelox_state_car_connected` | Wallbox-Baustein Eingang „Fahrzeug verbunden“ |
| `easeelox_state_power_kw` | Wallbox-Baustein Ladeleistung, Energiemanager |
| `easeelox_state_total_kwh` | Zählerstand |
| `easeelox_state_target_kw` | nur bei Bedarf: Wallbox-Baustein Modus-Wert PV (nie unter der 3-phasigen Mindestleistung, siehe unten) |
| `easeelox_state_release_kw` | nur zur Anzeige: Leistung, die der Regler gerade freigibt (0 in einer Pause) |
| `easeelox_state_warning` (Text) | `-` oder der Grund, warum das Fahrzeug nicht lädt, z. B. für eine Benachrichtigung |
| `easeelox_state_mode` | aktiver Modus (Rückmeldung) |
| `easeelox_state_op_mode` | Easee-Betriebszustand 1–6 (Status-Baustein) |
| `easeelox_state_status_code` | 0 kein Fahrzeug, 1 wartet, 2 lädt PV, 3 lädt Netz, 4 pausiert, 5 Phasenwechsel, 6 fertig, 9 Fehler |
| `easeelox_bridge_status` | 1 online / 0 offline (Last Will), z. B. für eine Benachrichtigung nach 2 min offline |
| `easeelox_state_target_label` (Text) | „Ziel 30% 07:30“ für Status-Baustein/KNX |

Vollständige Liste: [mqtt.md](mqtt.md).

## 2. Vorgaben an das Plugin (Loxone → Plugin)

1. **Virtueller Ausgang** „LoxBerry MQTT“, Adresse `/dev/udp/<LoxBerry-IP>/11884`.
2. Darunter je Vorgabe einen **virtuellen Ausgang Befehl**, Befehl bei EIN
   z. B. `retain easeelox/set/mode <v>`. `retain` sorgt dafür, dass die Vorgabe
   auch nach einem Neustart des Plugins gilt.
3. Bei digitalen Werten (z. B. `set/allow`) Befehl bei EIN `… 1`, bei AUS `… 0`.

Loxone sendet einen Ausgangsbefehl nur bei Wertänderung.

## 3. Loxone-Wallbox-Baustein

| Baustein | Verbindung |
|---|---|
| Ausgang Modus | → `retain easeelox/set/mode <v>` (1–5, Manuell meldet 99) |
| Ausgang Limit (kW) | → `retain easeelox/set/manual_kw <v.2>` (Leistung im Modus Manuell, 0 = Pause) |
| Ausgang Laden erlaubt | → `retain easeelox/set/allow 1/0` (Stopp-Knopf und App-Pause wirken in jedem Modus) |
| Eingang Fahrzeug verbunden | ← `easeelox_state_car_connected` |
| Eingang Leistung | ← `easeelox_state_power_kw` |
| Eingang Modus-Wert PV | offen lassen; nur wenn dort ein Wert angeschlossen sein soll: ← `easeelox_state_target_kw` |
| Eingang SoC | ← Fahrzeug-SoC (falls vorhanden; zusätzlich an `in/car_soc` senden) |

**Warum `target_kw` in einer Pause nicht 0 ist:** Liegt der Modus-Wert unter
der Mindestleistung des Bausteins, nimmt Loxone die Freigabe weg. Easee-Lox
wartet dann auf Loxone und Loxone auf Easee-Lox. `target_kw` meldet deshalb
immer mindestens 6 A × 3 Phasen, auf 0,1 kW aufgerundet (4,2 kW), auch bei
Pause, Stopp und 1-phasig. Den echten Wert zeigt `release_kw`; diesen nicht an
den Modus-Wert anschließen.

Modusplätze: 1 PV-Überschuss, 2 Min., 3 Max., 5 Zielladung, Manuell = 99.
„Modus beim Abstecken“ nicht auf Max. stellen, sonst überschreibt Loxone den
gewählten Modus.

Optional für Quellen, die nur in Loxone vorliegen: Netzleistung →
`in/grid_w`, Hausspeicher → `in/battery_soc` / `in/battery_w`, Fahrzeug-SoC →
`in/car_soc`, Empfehlung des Energiemanagers → `in/recommend_kw` (dafür auf
der Quellen-Seite das Topic leer lassen bzw. Quelle „Empfehlung“ wählen).

## 4. Zielladung mit dem Wecker-Baustein

1. In Loxone Config einen Baustein **Wecker** anlegen, Name z. B.
   „Fahrzeug fertig um“ (muss mit `loxone.alarm_name` übereinstimmen),
   Visualisierung an.
2. Einträge anlegen, das Ziel steht im Namen:

   | Name | Uhrzeit | Tage | aktiv |
   |---|---|---|---|
   | Pendeln 30 | 07:30 | Mo–Fr | ja |
   | Wochenende 50 | 08:30 | Sa–So | ja |
   | Fahrt 90 | nach Bedarf | nach Bedarf | nur bei Bedarf |

   „Max“ im Namen = 100 %. Die Loxone-App entfernt beim Bearbeiten ein
   `%`-Zeichen aus dem Namen – das Plugin erkennt die Zahl auch ohne.
   Einträge mit „Feiertag“, „Urlaub“ oder „Freier Tag/Schulferien“ zählen,
   wenn der Miniserver sie als nächste Weckzeit meldet. Ein Eintrag ohne Tage
   gilt einmalig. Mehrere Einträge am selben Tag sind
   erlaubt, jedes Ziel wird rechtzeitig eingeplant.
3. Wallbox dauerhaft auf **Zielladung** lassen: bis zum errechneten Start
   lädt sie wie im PV-Modus.
4. Plugin → Regelung → Zielladung: „Ziel und Uhrzeit aus dem Loxone-Wecker
   lesen“ einschalten. Miniserver und Zugang aus den LoxBerry-Einstellungen
   übernehmen oder einen eigenen Benutzer eintragen, der den Wecker sehen
   darf. Status und nächstes Ziel stehen darunter.

## 5. Beispiel: KNX-Glastaster (MDT)

Ein Taster mit Werteumschaltung 0/127/255 kann den Modus weiterschalten:

- KNX-Sensor (erweitert, Impuls) auf die Taster-Adresse → Baustein
  **Radiotasten** (Eingang +, Max 4) → Ausgänge 1–4 setzen die Modi
  PV/Min/Max/Zielladung.
- Rückmeldung über einen **Status-Baustein** an den Taster: Wert für die
  Symbolfarbe (z. B. PV 0, Min/Ziel 127, Max 255) und Text (DPT 16, max. 14
  Zeichen). Für Zielladung als Text `<v2>` mit `state/target_label` am
  Eingang 2 verwenden.
- Ein Sperrobjekt am Taster nur bewusst verwenden – ohne angestecktes
  Fahrzeug sperrt es sonst die Bedienung.

## Stolperfallen in Loxone Config

- Ein InputRef auf einen **digitalen** virtuellen Eingang gibt über `AQ` aus,
  nicht über `Q`; falsche Verbindungen verwirft Loxone beim Laden ohne
  Meldung. Nach dem Laden die Leitungen prüfen.
- Das Feld **Beschreibung** eines virtuellen Eingangs zeigt Loxone in App und
  Systemstatus als Namen – leer lassen.
- Ein neuer analoger Eingang ohne gespeicherten Wert startet mit 0; bei
  Mindestwert > 0 erscheint eine Bereichsmeldung („Standardwert bei Start“
  setzen).
- Parameter des Energiemanagers (Einschaltleistung, Mindest-SoC) übernimmt
  der Miniserver aus der App; in der App einstellen, nicht nur in der Config.
