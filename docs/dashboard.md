# Dashboard

Kleine Live-Ansicht der Wallbox für Handy, Tablet und PC. Sie zeigt nur an,
bedienen lässt sich dort nichts. Neue Werte kommen alle 5 s (der Dienst
schreibt sie im Reglertakt).

| Adresse | Zugang |
|---|---|
| Plugin-Oberfläche, Seite „Dashboard“ | LoxBerry-Anmeldung |
| `http://<LoxBerry>/admin/plugins/easeelox/dashboard.php` | LoxBerry-Anmeldung, eigene Seite im Vollbild |
| `http://<LoxBerry>/plugins/easeelox/` | ohne Anmeldung, nur wenn freigegeben |

Die Ansicht ohne Anmeldung ist nach der Installation ausgeschaltet. Einschalten:
Seite „Dashboard“ → „Zusätzlich ohne Anmeldung freigeben“ (`dashboard.public`
in `config.json`, wirkt sofort, der Dienst läuft weiter).

## Inhalt

- **Ladeleistung** und Status
- **Phasen:** Strom und Spannung je Phase; der Strich zeigt den freigegebenen
  Strom (kleinerer Wert aus Ladestrom der Box und Stromkreis-Grenze). Easee
  sendet nur Änderungen, deshalb steht die Uhrzeit der letzten Messung dabei
- **Zielladung:** voraussichtlicher Start mit voller Leistung, Ziel und
  Uhrzeit. Ist kein Start nötig oder möglich, steht der Grund da. Der Wert
  stammt aus derselben Rechnung wie `state/target_start` und verschiebt sich,
  wenn das Fahrzeug vorher mit PV lädt
- **Regelung:** Entscheidung des Reglers mit Begründung, zuletzt gesendeter
  Strom, Phasenwechsel heute
- **Ladeverlauf:** Ladeleistung der letzten 1, 6, 12 oder 24 Stunden, siehe unten
- Netz, Überschuss, Hausspeicher, Fahrzeug, Diese Ladung
- **Geladene Energie:** heute, diese Woche (ab Montag), dieser Monat, dieses Jahr

Das Aussehen folgt dem LoxBerry (`--lb-*` aus dessen `design-tokens.css`). Die
eigenen Seiten richten sich nach der Einstellung Hell/Dunkel des Geräts.

## Ladeverlauf

Violett ist 1-phasiges, grün 3-phasiges Laden. Darunter steht die geladene
Energie je Phasenzahl im gewählten Zeitraum. Antippen oder Überfahren zeigt
Uhrzeit, Leistung und Phasen. Der Zeitraum bleibt je Gerät gespeichert.

Der Dienst merkt sich je 30 s die mittlere Leistung und die Phasenzahl, 24
Stunden lang. Für 6, 12 und 24 Stunden fasst das Diagramm 1, 2 und 4 Minuten
zusammen; wechselt darin die Phasenzahl, gilt die mit mehr Energie. Graue
Bereiche heißen: nichts aufgezeichnet, weil der Dienst nicht lief oder die
Verbindung zur Easee-Cloud fehlte.

Die Werte liegen in `log/plugins/easeelox/history.json` (im RAM). Eine Kopie in
`config/plugins/easeelox/` entsteht stündlich und beim Beenden. Nach einem
Stromausfall kann deshalb bis zu eine Stunde fehlen.

## Geladene Energie

Der Dienst zählt die Ladeleistung über die Zeit, je Kalendertag, und gleicht
mit dem Gesamtzähler der Wallbox ab (kommt etwa stündlich). Lief der Dienst
nicht, trägt er die fehlende Energie so nach. Die Tageswerte liegen in
`config/plugins/easeelox/energy.json` und überstehen Neustart und Update.

Die Zeit vor der ersten Zählung holt er einmal aus den Ladevorgängen der
Easee-Cloud, ab Jahresbeginn. Diese zählen an dem Tag, an dem das Fahrzeug
abgesteckt wurde. Liefert die Cloud nichts, versucht er es alle 6 Stunden
wieder, und das Dashboard nennt den Tag, ab dem gezählt ist. Eine beim ersten
Start laufende Ladung zählt ganz zu diesem Tag.

Werte, die älter als 60 s sind, erscheinen blass mit einem Hinweis.

## Auf dem Home-Bildschirm (iPhone, iPad)

- **Ohne Anmeldung** (empfohlen): Adresse in Safari öffnen, Teilen, „Zum
  Home-Bildschirm“. Sie öffnet sich als eigene App.
- **Mit Anmeldung:** beim Hinzufügen den Schalter „Als Web-App öffnen“
  ausschalten (gibt es ab iOS 26, dort ist er eingeschaltet). Die Seite öffnet
  sich dann in Safari. Als Web-App fragt iOS das LoxBerry-Passwort nicht ab,
  die Seite bliebe leer. Ein früher abgelegtes Symbol löschen und neu anlegen.

Das Passwort nicht in die Adresse schreiben.

## Unterwegs

Nur über VPN ins Heimnetz, dann gelten dieselben Adressen. Den LoxBerry nicht
ins Internet stellen, also keine Portfreigabe und keinen Reverse Proxy
einrichten.

Ohne Anmeldung sieht jeder im Heimnetz auch, ob das Fahrzeug da ist, wann es in
den letzten 24 Stunden geladen hat und bis wann es geladen sein soll. Ausgegeben werden nur die Werte aus
`webfrontend/html/dashboard_common.php`: keine Zugangsdaten, keine
Seriennummer, keine Einstellungen.
