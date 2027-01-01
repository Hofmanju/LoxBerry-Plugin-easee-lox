#!/bin/bash
# Laeuft bei Installation/Update mit Root-Rechten, nachdem LoxBerry die
# Plugin-Dateien kopiert hat. Parameter (plugininstall.pl): $1=tempfile
# $2=pname $3=pfolder $4=pversion $5=lbhomedir $6=tempfolder.
# Die REPLACELBP*-Platzhalter ersetzt LoxBerry vor dem Aufruf durch die
# echten Pfade (Ordnername kann bei Namenskollision abweichen).
#
# Anders als EaseeMQTT baut dieses Skript NICHTS: das fertige Programm liegt
# vorkompiliert im ZIP (bin/easeelox-<arch>). Damit braucht die Installation
# weder Go noch Internetzugriff auf proxy.golang.org.

PSCRIPTFOLDER=$(dirname "$0")
BINDIR="REPLACELBPBINDIR"
CFGDIR="REPLACELBPCONFIGDIR"
LOGDIR="REPLACELBPLOGDIR"
DATADIR="REPLACELBPDATADIR"
# Falls LoxBerry die Platzhalter oben nicht ersetzt hat: aus den Parametern
# ableiten ($3=Plugin-Ordner, $5=LoxBerry-Verzeichnis).
case "$BINDIR" in REPLACE*) BINDIR="${5:-/opt/loxberry}/bin/plugins/${3:-easeelox}" ;; esac
case "$CFGDIR" in REPLACE*) CFGDIR="${5:-/opt/loxberry}/config/plugins/${3:-easeelox}" ;; esac
case "$LOGDIR" in REPLACE*) LOGDIR="${5:-/opt/loxberry}/log/plugins/${3:-easeelox}" ;; esac
case "$DATADIR" in REPLACE*) DATADIR="${5:-/opt/loxberry}/data/plugins/${3:-easeelox}" ;; esac
# Platzhalter-Namen fuer die Vorlagen zusammengesetzt, damit LoxBerrys
# Ersetzung in diesem Skript sie nicht schon vorher in Pfade verwandelt.
PH_BIN="REPLACE""LBPBINDIR"
PH_CFG="REPLACE""LBPCONFIGDIR"
PH_LOG="REPLACE""LBPLOGDIR"
PH_DATA="REPLACE""LBPDATADIR"
SYSTEMDUNIT="/etc/systemd/system/easeelox.service"

mkdir -p "$BINDIR" "$CFGDIR" "$LOGDIR" "$DATADIR"
chown loxberry:loxberry "$LOGDIR" "$DATADIR" 2>/dev/null || true

ARCH="$(dpkg --print-architecture 2>/dev/null || uname -m)"
case "$ARCH" in
  arm64|aarch64) BIN=easeelox-arm64 ;;
  armhf|armv7l|armv6l) BIN=easeelox-armhf ;;
  amd64|x86_64) BIN=easeelox-amd64 ;;
  *) echo "FEHLER: Architektur $ARCH wird nicht unterstuetzt." >&2; exit 1 ;;
esac
echo "Architektur: $ARCH -> $BIN"

SRC=""
for cand in "$PSCRIPTFOLDER/bin/$BIN" "$BINDIR/$BIN"; do
  if [ -f "$cand" ]; then SRC="$cand"; break; fi
done
if [ -z "$SRC" ]; then
  echo "FEHLER: $BIN fehlt im Plugin-ZIP." >&2
  exit 1
fi
systemctl stop easeelox.service 2>/dev/null || true
install -m 0755 "$SRC" "$BINDIR/easeelox.new" && mv -f "$BINDIR/easeelox.new" "$BINDIR/easeelox"
# Die Programme der anderen Architekturen werden nicht gebraucht.
rm -f "$BINDIR"/easeelox-arm64 "$BINDIR"/easeelox-armhf "$BINDIR"/easeelox-amd64
if ! "$BINDIR/easeelox" version >/dev/null 2>&1; then
  echo "FEHLER: $BINDIR/easeelox startet nicht auf diesem System." >&2
  exit 1
fi
echo "easeelox Version: $("$BINDIR/easeelox" version)"

# Von preupgrade.sh gesicherte Dateien zurueckholen. Die Sicherung wird erst
# geloescht, wenn alles nachweislich zurueck ist. Links werden nicht verfolgt,
# dieses Skript laeuft als root.
BACKUP_DIR="${5:-/opt/loxberry}/data/plugins/.${3:-easeelox}-update-backup"
RESTORED=1
if [ -d "$BACKUP_DIR" ] && [ ! -L "$BACKUP_DIR" ]; then
  for f in config.json secret.key state.json alarm.json loxone_token.json session.json energy.json circuit.json; do
    [ -f "$BACKUP_DIR/$f" ] && [ ! -L "$BACKUP_DIR/$f" ] || continue
    if ! { cp -p "$BACKUP_DIR/$f" "$CFGDIR/$f" && cmp -s "$BACKUP_DIR/$f" "$CFGDIR/$f"; }; then
      RESTORED=0
      echo "<ERROR> $f nicht zurueckgeholt." >&2
    fi
  done
fi
if [ -f "$BACKUP_DIR/history.json" ] && [ ! -L "$BACKUP_DIR/history.json" ]; then
  cp -p "$BACKUP_DIR/history.json" "$CFGDIR/history.json"
fi
# Entscheidungsprotokoll liegt dauerhaft im Datenordner (14 Tage). Gesichertes
# zurueckholen, beim ersten Mal das bisherige aus dem Log-Ordner uebernehmen.
if [ -f "$BACKUP_DIR/decisions.log" ] && [ ! -L "$BACKUP_DIR/decisions.log" ] && [ ! -s "$DATADIR/decisions.log" ]; then
  cp -a "$BACKUP_DIR/decisions.log" "$DATADIR/decisions.log"
fi
if [ ! -f "$DATADIR/decisions.log" ] && [ -f "$LOGDIR/decisions.log" ]; then
  cp -a "$LOGDIR/decisions.log" "$DATADIR/decisions.log"
fi
chown loxberry:loxberry "$DATADIR/decisions.log" 2>/dev/null || true
if [ "$RESTORED" = 1 ]; then
  rm -rf "${BACKUP_DIR:?}"
else
  echo "<ERROR> Einstellungen unvollstaendig zurueckgeholt. Die Sicherung bleibt in $BACKUP_DIR" >&2
fi

if [ ! -f "$CFGDIR/config.json" ]; then
  cp "$PSCRIPTFOLDER/config/config.json.default" "$CFGDIR/config.json"
fi
chown -R loxberry:loxberry "$CFGDIR" 2>/dev/null || true

# Platzhalter in der Unit selbst ersetzen - auf die Ersetzung durch
# LoxBerry ist bei kopierten Vorlagen kein Verlass (Erfahrung aus EaseeMQTT).
sed \
  -e "s#$PH_BIN#$BINDIR#g" \
  -e "s#$PH_CFG#$CFGDIR#g" \
  -e "s#$PH_LOG#$LOGDIR#g" \
  -e "s#$PH_DATA#$DATADIR#g" \
  "$PSCRIPTFOLDER/templates/system/etc/systemd/system/easeelox.service" > "$SYSTEMDUNIT"
sed -e "s#$PH_LOG#$LOGDIR#g" \
  "$PSCRIPTFOLDER/templates/system/etc/logrotate.d/easeelox" > /etc/logrotate.d/easeelox

systemctl daemon-reload
systemctl enable easeelox.service
systemctl restart easeelox.service

echo "Easee-Lox Installation abgeschlossen."
exit 0
