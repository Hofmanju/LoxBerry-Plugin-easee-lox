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
- Netz, Überschuss, Hausspeicher, Fahrzeug, Diese Ladung

Werte, die älter als 60 s sind, erscheinen blass mit einem Hinweis.

## Zugriff von außen

Beide Seiten liegen auf demselben Webserver wie der LoxBerry. Wer den LoxBerry
schon von außen erreicht, nimmt dieselbe Adresse mit den Pfaden oben. Das
Plugin ändert nichts an Router, Portfreigaben oder Reverse Proxy.

Ohne Anmeldung sieht jeder, der die Adresse kennt, auch, ob das Fahrzeug da ist
und bis wann es geladen sein soll. Ausgegeben werden nur die Werte aus
`webfrontend/html/dashboard_common.php`: keine Zugangsdaten, keine
Seriennummer, keine Einstellungen.
