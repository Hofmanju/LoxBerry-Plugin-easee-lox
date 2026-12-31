# Fehlersuche und Erfahrungen

Erste Anlaufstelle ist die Seite **Protokoll**: Jede Entscheidung des Reglers
steht dort mit Begründung (14 Tage, übersteht Neustarts). `state/control_reason`
zeigt die letzte Begründung auch in Loxone.

## Loxone / MQTT Gateway

| Beobachtung | Ursache / Abhilfe |
|---|---|
| Plötzlich fehlen viele Gateway-Werte in Loxone | Miniserver-Firewall hat den LoxBerry gesperrt (429), meist wegen Abos ohne passenden virtuellen Eingang. Fehlenden Eingang anlegen oder Abo entfernen; die Sperre baut sich nach einigen Minuten ab |
| Neuer virtueller Eingang bleibt leer | Gateway sendet nur Änderungen → im Datenverkehr „neu senden“ |
| Vorgabe aus Loxone kommt nicht an | Loxone sendet Ausgangsbefehle nur bei Änderung; `retain` verwenden, Wert einmal ändern |
| Text am KNX-Display springt in der Größe | DPT 16 hat 14 Zeichen; `state/target_label` ist immer genau 14 Zeichen lang |
| Taster schaltet nicht weiter | Sperrobjekt am Taster aktiv (z. B. ohne Fahrzeug) |
| Wecker-Status „Anmeldung abgelehnt“ | Benutzer/Passwort prüfen; das Plugin wartet 30 min bis zum nächsten Versuch |
| Wecker-Status „nicht gefunden (sichtbar: …)“ | Name des Bausteins stimmt nicht oder der Benutzer darf ihn nicht sehen |

## Fahrzeug lädt trotz Sonne nicht

| `control_reason` / `state/warning` | Ursache / Abhilfe |
|---|---|
| „Loxone: Laden nicht erlaubt (Stopp)“ | Der Wallbox-Baustein gibt nicht frei: Stopp-Knopf, Einschaltleistung im Energiemanager oder Mindestleistung im Baustein zu hoch |
| „kein gültiger Überschuss: …“ | Die genannte Quelle liefert keine Werte (Seite Quellen, MQTT Gateway) |
| „Wallbox startet nicht“ | Box nimmt den Startbefehl nicht an oder das Fahrzeug lädt nicht (Ladeplan im Fahrzeug, Akku voll) |
| „Wallbox wartet auf Freischaltung“ | Karte/Freigabe an der Box fehlt |

Ohne Sonne lässt sich der Start mit dem Testüberschuss prüfen (Seite Regelung).

## Easee-Wallbox

- Die Box nimmt nur ganze Ampere an (7,5 A wird 8 A).
- Fahrzeuge ziehen oft weniger als freigegeben (Beispiel: 13,8 A bei 15 A).
- Nach einer 0-A-Pause wartet die Box auf einen Startbefehl; das Plugin
  sendet Fortsetzen/Start selbst (siehe [Regelung](regelung.md)).
- Phasenwechsel im Laden funktionieren über die Stromkreis-Grenzen, wenn die
  Box auf Phasenmodus „automatisch“ steht (Test: 20 Wechsel ohne Hänger).
- Ein vom Betreiber festgelegter Maximalstrom wird gelesen und beachtet; das
  Plugin ändert keine dauerhaften Box-Einstellungen.
- Mehrere Programme, die gleichzeitig mit der Easee-Cloud verbunden sind,
  laufen in das Rate-Limit. Andere Easee-Plugins abschalten.
- Die SignalR-Verbindung trennt gelegentlich für einige Minuten und verbindet
  sich selbst neu (`bridge/signalr`).

- Beenden oder Deinstallieren während einer Pause lässt die Box auf 0 A.
  Vorher den Modus „Max. Ladeleistung“ wählen, oder danach in der Easee-App
  den Ladestrom wieder hochstellen.

## Hausspeicher

- Viele Wechselrichter melden Entladen positiv. Lädt die Wallbox trotz
  fehlender Sonne, in den Quellen bei der Hausspeicher-Leistung „Vorzeichen
  umkehren“ setzen.

## LoxBerry

- Logs im Log-Ordner liegen im RAM und sind nach einem Neustart weg; das
  Entscheidungsprotokoll liegt deshalb im Datenordner.
- „Anfrage abgelehnt“ in der Oberfläche: Die Seite war noch von vor einem
  Update geöffnet. Im Browser neu laden.
- „config.json ist beschädigt“: Datei aus einer LoxBerry-Sicherung
  zurückholen, oder löschen und neu einrichten.
- Bricht ein Update beim Zurückholen der Einstellungen ab, liegt die Sicherung
  in `data/plugins/.easeelox-update-backup`; das nächste Update holt sie.
- MQTT läuft unverschlüsselt. Einen Broker außerhalb des eigenen Netzes nur
  über VPN nutzen. Wer auf `easeelox/set/#` und `easeelox/cmd/#` schreiben
  darf, steuert die Wallbox.
- Updates: Plugin-Verwaltung → automatische Updates. Die Adresse steht in
  `plugin.cfg` (`RELEASECFG`) und zeigt auf das neueste normale
  GitHub-Release. Vorabversionen werden nicht automatisch geholt, sie lassen
  sich als ZIP von Hand installieren.
