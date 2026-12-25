# Herkunft und Drittanbieter

## EaseeMQTT v0.1.12 (MIT)

Grundlage dieses Plugins: https://github.com/Holzmusik/LoxBerry-Plugin-EaseeMQTT
(Copyright (c) 2026 Sascha Ludwig, MIT-Lizenz, Text in `LICENSE`).

Übernommen und angepasst:

| Datei | Herkunft |
|---|---|
| `daemon/internal/easee/` (Login, Token-Refresh, REST, SignalR) | unverändert bis auf den Modulnamen |
| `daemon/internal/config/crypto.go` (AES-256-GCM für Passwörter) | unverändert |
| `daemon/internal/loxberrylog/` (LoxBerry-Log-Level) | unverändert bis auf den Modulnamen |
| `daemon/cmd/easeelox/main.go` | Login-Backoff und Krypto-Aufruf aus EaseeMQTT, Rest neu |
| `webfrontend/htmlauth/*.cgi` | Gestaltung, Hilfsfunktionen und Passwort-Behandlung aus EaseeMQTT, Seiten neu |
| `postroot.sh`, `preupgrade.sh` | Sicherung der Einstellungen beim Update aus EaseeMQTT, Installation ohne Go-Build neu |
| `icons/`, `favicon.ico` | neu (Wallbox-Motiv, Vorlage `icons/icon.svg`) |

Neu in Easee-Lox: `daemon/internal/core/` (Quellen, Überschuss, Batterievorrang,
Einstellungen, Statuswerte), `daemon/internal/config/config.go`.

## evcc

Die Abläufe von evcc dienen nur als Vorbild. Aus evcc wird kein Code übernommen.
Einige Kommentare in `daemon/internal/easee/` (aus EaseeMQTT) nennen evcc als
Quelle, gegen die API-Details geprüft wurden.

## pyeasee (MIT)

Die Namen der Rohwerte (`<präfix>raw/<name>`) und die Texte der Betriebszustände
sind aus der Tabelle `ChargerStreamData` in pyeasee abgeleitet:
https://github.com/nordicopen/pyeasee (Copyright (c) 2020 Niklas Fondberg, MIT).

## Go-Bibliotheken (statisch im Programm enthalten)

| Modul | Lizenz |
|---|---|
| github.com/eclipse/paho.mqtt.golang | EPL-2.0 / EDL-1.0 |
| github.com/philippseith/signalr | MIT |
| github.com/cenkalti/backoff/v4 | MIT |
| github.com/go-kit/log | MIT |
| github.com/gorilla/websocket | BSD-2-Clause |

Vollständige Liste: `cd daemon && go list -m all`.
