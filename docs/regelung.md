# Regelung

Der Regler läuft im Takt `control.loop_s` (Standard 10 s) und entscheidet, ob,
mit wie viel Strom und mit wie vielen Phasen geladen wird. Jede Entscheidung
mit Begründung steht in `state/control_reason` und im Protokoll.

## Betriebsart

| `control.mode` | Wirkung |
|---|---|
| `dry` (Standard) | Trockenlauf: rechnet und protokolliert („würde senden“), sendet nichts an die Wallbox |
| `live` | steuert den Ladestrom über `set_dynamic_charger_current` (0 A = Pause) |
| `off` | nur Werte lesen und veröffentlichen |

Nach der Installation zuerst im Trockenlauf beobachten, dann auf `live` stellen.

## Lademodi

| Nr. | Modus | Verhalten |
|---|---|---|
| 1 | PV-Überschuss | Start, wenn der Überschuss `start_delay_s` lang für 6 A reicht; Pause, wenn er `stop_delay_s` lang fehlt; danach Neustart-Sperre `restart_lock_s`. Wechsel nach PV ohne Überschuss pausiert sofort |
| 2 | Min. Ladeleistung | immer mindestens `min_current`, Überschuss kommt dazu |
| 3 | Max. Ladeleistung | voller Strom, 3-phasig (außer Phasen fest 1) |
| 4 | Manuell | fester Strom aus `set/manual_current` (A) oder `set/manual_kw` (kW, wird mit der Phasenzahl in ganze A umgerechnet). 0 = Pause. Der Loxone-Wallbox-Baustein meldet Manuell als 99, das Plugin nimmt 99 als 4 |
| 5 | Zielladung | siehe unten |

Unabhängig vom Modus gilt:

- **Laden erlaubt** (`set/allow` = 0) pausiert in jedem Modus. Ohne angestecktes
  Fahrzeug wird 0 ignoriert (der Loxone-Baustein nimmt die Freigabe dann
  selbst zurück), beim Anstecken wird ein Stopp aufgehoben. Meldet die Box nur
  „offline“ oder einen Fehler, gilt das nicht als Abstecken.
- Die Box kennt nur ganze Ampere; Vorgaben unter 6 A (außer 0) sendet das
  Plugin nie. Der Maximalstrom der Box (z. B. vom Betreiber festgelegt) wird
  gelesen und nie überschritten.
- **Startschub:** Jede Ladung beginnt mit vollem Strom, bis das Fahrzeug 30 s
  lädt (höchstens `start_boost_s`), dann regelt der Regler herunter. Manche
  Fahrzeuge starten mit 6 A sehr langsam.
- **Nach einer Pause** wartet die Box auf einen Startbefehl. Das Plugin sendet
  nach 30 s abwechselnd „Fortsetzen“ und „Start“, 4 mal im Abstand von 2 min
  und danach alle 15 min, wenn in der Sitzung schon geladen wurde oder die Box „dynamischer
  Strom zu niedrig“ (Grund 52) meldet.
- **Rückmeldung:** Meldet die Box 60 s nach dem Senden einen anderen Ladestrom
  (Befehl verloren, Box neu gestartet), sendet das Plugin ihn erneut, auch die
  0 A einer Pause. Beim Stromkreis vergleicht es nach 90 s, welche Phasen frei
  sind. 5 Wiederholungen im Abstand von 2 min, danach alle 15 min.
- **Verbindung zu Easee getrennt:** Die letzte gemeldete Ladeleistung ist dann
  veraltet. Bis ein neuer Wert kommt, rechnet der Regler höchstens mit der
  Leistung, die er zuletzt freigegeben hat.
- **Sendefehler:** Der Abstand bis zum nächsten Versuch wächst von 10 s auf
  5 min, damit Easee den Zugang nicht sperrt.
- **Startwartezeit** (`start_delay_s`): Sie zählt bei genug Überschuss hoch und
  bei einem Einbruch genauso schnell herunter. Ohne gültigen Wert bleibt sie
  stehen und beginnt nach 5 min von vorn.
- Sinkt der Überschuss, wird sofort abgesenkt (kleinerer Wert aus Mittel und
  aktuellem Wert); erhöht wird höchstens alle `send_interval_s`.

## Überschuss

`sources.surplus_mode` wählt die Quelle:

| Wert | Rechnung |
|---|---|
| `grid` | aus der Netzleistung: `−Netz + Wallbox + Hausspeicher-Anteil − Reserve`, gemittelt über `average_s` |
| `loxone` | Loxone schickt den fertigen Überschuss auf `in/surplus_w` |
| `recommend` | Empfehlung des Loxone-Energiemanagers (`in/recommend_kw`) plus Spielraum (`tolerance_w`), begrenzt durch die eigene Netzmessung. Hausspeicher-Vorrang macht dann Loxone |

### Ruhige Regelung mit der Quelle `recommend`

- Sinkt die Empfehlung, sinkt der Ladestrom erst, wenn sie 20 s lang kleiner
  bleibt. Kurze Sprünge des Energiemanagers ändern den Strom also nicht.
- Echter Bezug (Netz plus Hausspeicher-Entladung) über dem Spielraum senkt
  sofort ab. Während der 20 s kann der Hausspeicher deshalb höchstens den
  Spielraum (200 W, mit Zuschuss 700 W) beisteuern.
- Nach einer Pause startet die Ladung erst wieder, wenn die Empfehlung 2 min
  ohne Einbruch reicht (oder `start_delay_s`, wenn das länger ist).

### Hausspeicher (Quelle `grid`)

- Netzleistung nach Umrechnung: Bezug positiv, Einspeisung negativ.
- Hausspeicher-Leistung nach Umrechnung: Laden positiv, Entladen negativ.
  Viele Geräte melden Entladen positiv, dann in den Quellen „Vorzeichen
  umkehren“ setzen.
- **Vorrang** (`battery_priority`, Schwelle `battery_soc_threshold`,
  Hysterese `battery_hysteresis`): Unter der Schwelle lädt der Hausspeicher
  zuerst, seine Ladeleistung zählt nicht als Überschuss. Ohne SoC gilt der
  Vorrang als aktiv.
- Entlädt der Hausspeicher, wird die Entladeleistung abgezogen; er wird nie für
  das Fahrzeug entladen.
- **Zuschuss** (`battery_boost_soc`, `battery_boost_w`): Ab diesem SoC darf der
  Hausspeicher bis zu `battery_boost_w` beisteuern, um die nächste
  Ampere-Stufe (3-phasig ≈ 690 W) zu erreichen; die Reserve entfällt dann.

### Messlücken

- Messwert älter als `stale_after_s`: Der zuletzt berechnete Überschuss gilt
  noch 5 min (`control_reason` zeigt „letzter Wert“), danach gibt es keinen
  gültigen Überschuss. Bei der Quelle `recommend` begrenzt die aktuelle
  Empfehlung den gehaltenen Wert.
- Quelle `recommend` ganz ohne Netzleistung: Die Empfehlung gilt 30 min, weil
  Loxone sie nur bei Änderung sendet. Mit Netzleistung gilt sie unbegrenzt.

### Warnung

`state/warning` und eine Protokollzeile melden mit Grund, wenn ein
angestecktes Fahrzeug im Modus PV oder Zielladung seit 10 min nicht lädt,
obwohl

- mehr als die Mindestleistung + 200 W eingespeist wird,
- oder kein aktueller Überschuss vorliegt,
- oder der Regler laden will und die Box nicht startet.

### Testüberschuss

Die Knöpfe auf der Seite Regelung (oder `cmd/test_surplus`) ersetzen den
Überschuss für 15 min durch einen festen Wert, um Start und Phasenwahl ohne
Sonne zu prüfen. Alles andere läuft wie im Betrieb, auch die Startwartezeit.
**Was die PV nicht liefert, kommt dabei aus dem Netz oder dem Hausspeicher.**
Am Ende pausiert der Regler sofort, wenn der echte Überschuss nicht reicht.
Ein Neustart des Dienstes beendet den Test.

## Phasen

- `set/phases`: 0 = automatisch, 1 oder 3 fest. Ohne Live-Phasenautomatik
  bedeutet „automatisch“ fest 3-phasig.
- Phasenwechsel laufen über die dynamischen Grenzen des Easee-Stromkreises
  (`phase_switch_method` = `circuit`) und setzen die Box auf Phasenmodus
  „automatisch“ voraus. 3 → 1 dauert im Test 11–33 s, 1 → 3 22–55 s, beides
  während des Ladens ohne Abstecken.
- **Phasenautomatik** (`control.phase_auto`, nur Modus PV): `off`, `dry`
  (protokolliert „würde …“), `live`. Unter `to_1phase_w` für
  `to_1phase_delay_s` → 1-phasig, ab `to_3phase_w` für `to_3phase_delay_s` →
  3-phasig, Sperre `phase_switch_lock_s`, höchstens `phase_switch_max_day`
  Wechsel am Tag.
- Wechsel, die der Lademodus verlangt (Min., Max., Manuell, volle Leistung der
  Zielladung), zählen weder für die Sperre noch für die Tagesgrenze.
- Ist die Tagesgrenze erreicht und reicht der Überschuss `stop_delay_s` lang
  nicht für 3 Phasen, pausiert der Regler und startet danach 1-phasig.
- Manuell lädt mit Live-Phasenautomatik 3-phasig, mit `set/phases` = 1
  1-phasig (wie bei der Umrechnung von `set/manual_kw`).
- Vor dem Wechsel auf 1 Phase merkt sich das Plugin die Stromkreis-Grenzen
  (`circuit.json`, übersteht Neustart und Update) und stellt sie für 3 Phasen
  und nach dem Abstecken wieder her. Sind sie unbekannt, gilt
  `max_current_1p` auf allen Phasen.
- Grenzen, die ein Betreiber oder Lastmanagement gesetzt hat, bleiben
  unberührt. Sperrt es Phasen, schaltet das Plugin die Phasen nicht um.

## Zielladung (Modus 5)

Bis zum errechneten Start lädt das Fahrzeug wie im Modus PV, danach mit voller
Leistung (3-phasig, auch aus dem Netz), bis Ziel-SoC oder Zielzeit erreicht
sind. Fällt der SoC vor der Zielzeit wieder unter das Ziel (z. B. durch
Vorheizen), wird nachgeladen. Nach Erreichen des Ziels geht es mit PV weiter.

```
Start = Zielzeit − (Ziel − SoC)/100 · car_capacity_kwh
                   / (Box-kW 3-phasig · 0,9 · charge_efficiency)
        − target_buffer_min
```

Der Faktor 0,9 berücksichtigt, dass Fahrzeuge oft weniger ziehen als
freigegeben. Ohne Fahrzeug-SoC lädt die Zielladung sicherheitshalber wie
Modus 2 (Mindeststrom).

### Ziel und Uhrzeit

- **Aus dem Loxone-Wecker** (empfohlen, `loxone.alarm_enabled`): Jeder aktive
  Eintrag des Wecker-Bausteins `loxone.alarm_name` ist ein Ladeziel. Uhrzeit
  und Wochentage kommen aus dem Eintrag, das Ziel aus dem Namen:
  „Pendeln 30“, „Pendeln 30%“, „Fahrt Max“ (= 100 %). Ohne Zahl gilt
  `default_target_soc` bzw. der zuletzt gesetzte Ziel-SoC. Einträge ohne
  Wochentag gelten einmalig, zum nächsten Auftreten der Uhrzeit. Ohne aktiven
  Eintrag lädt Zielladung nur mit PV.
- **Einträge mit Betriebsart** (Feiertag, Urlaub, Freier Tag/Schulferien):
  Das Plugin liest vom Miniserver, welcher Eintrag als nächster weckt. Hängt
  er an einer dieser Betriebsarten, gelten an dem Tag nur die Einträge mit
  derselben Betriebsart, nicht die nach Wochentag. Bekannt ist das nur, soweit
  der Miniserver es im Voraus weiß: Wird die Betriebsart erst nachts per Logik
  eingeschaltet, plant das Plugin ab dann um.
- **Mehrere Einträge an einem Tag:** Für jedes noch offene Ziel wird der
  späteste Start errechnet, der früheste davon gilt. Beispiel: 07:30 Uhr 30 %
  und 08:00 Uhr 50 %, Fahrzeug bei 32 %: geplant wird für 50 % um 08:00 Uhr.
  Beginnt das nächste Ziel höchstens 30 min nach dem letzten, lädt das
  Fahrzeug ohne Pause weiter. Ziele späterer Tage zählen, sobald ihr Start
  fällig ist. Die Anzeige (`state/target_label` usw.) nennt das Ziel, nach dem
  gerade geplant wird; sind alle erreicht, das höchste des nächsten Tages mit
  Zielen.
- **Ohne Wecker:** `set/target_soc` und `set/target_time` (Stunden wie `7,5`
  oder `07:30`).

Der Wecker wird direkt vom Miniserver gelesen (Websocket, Token-Anmeldung).
Das Token liegt in `config/plugins/easeelox/loxone_token.json`, die
zuletzt gelesenen Einträge in `alarm.json` (gelten nach einem Neustart, bis
der Miniserver wieder verbunden ist). Bei falschem Passwort wartet das Plugin
30 min bis zum nächsten Versuch, damit der Miniserver den LoxBerry nicht
sperrt.

`state/target_label` liefert einen festen Text mit 14 Zeichen für KNX-Displays
(DPT 16): `Ziel 30% 07:30`, `Ziel Max 07:30`, ohne Eintrag `Ziel: kein`.
