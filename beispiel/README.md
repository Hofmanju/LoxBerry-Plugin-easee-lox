# Loxone-Beispiel-Config

Vorlage für den Wallbox-Baustein, die virtuellen Ein- und Ausgänge und den
Wecker für die Zielladung. Erstellt mit Loxone Config 17.3.12.11, dort ohne
Fehler geöffnet. Auf einem Miniserver ist diese Zusammenstellung noch nicht
getestet.

| Datei | Inhalt |
|---|---|
| [Easee-Lox_Beispiel.Loxone](Easee-Lox_Beispiel.Loxone) | Seite „Easee-Lox Wallbox“, Seite „Energiemanager (optional)“ |
| [VI_Easee-Lox Status.xml](VI_Easee-Lox%20Status.xml) | Vorlage für die 8 Zahleneingänge. Der Empfang vom MQTT Gateway ist damit nicht getestet, normale virtuelle Eingänge sind der sichere Weg |
| [VO_Easee-Lox Befehle.xml](VO_Easee-Lox%20Befehle.xml) | Vorlage für den virtuellen Ausgang mit allen Befehlen |

**Herunterladen:** Datei anklicken, dann rechts oben „Download raw file“.

**Wichtig:**

- Das Beispielprojekt nicht in den eigenen Miniserver laden, es würde die
  vorhandene Config ersetzen. Bausteine in das eigene Projekt übernehmen.
- Am virtuellen Ausgang „LoxBerry MQTT“ die IP des eigenen LoxBerry eintragen,
  `192.0.2.10` ist ein Platzhalter.
- Erst die Config laden, danach im MQTT Gateway genau die Topics abonnieren,
  für die es einen Eingang gibt. Nicht `easeelox/#` abonnieren, sonst kann die
  Firewall des Miniservers (ab 17.3.11) den LoxBerry sperren.

Mehr dazu: [Loxone-Anbindung](../docs/loxone.md)
