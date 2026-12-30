#!/bin/bash
# Laeuft bei einem Update als User "loxberry", bevor LoxBerry den alten
# Plugin-Ordner loescht. LoxBerry entfernt dabei auch config/plugins/<folder>
# komplett - config.json, secret.key und state.json werden deshalb gesichert
# und von postroot.sh wiederhergestellt (Mechanismus aus EaseeMQTT).
# Parameter (plugininstall.pl): $1=tempfile $2=pname $3=pfolder $4=pversion
# $5=lbhomedir $6=tempfolder
LBHOMEDIR="${5:-/opt/loxberry}"
PFOLDER="${3:-easeelox}"
CFGDIR="$LBHOMEDIR/config/plugins/$PFOLDER"
BACKUP_DIR="/tmp/easeelox-preupgrade-backup"

mkdir -p "$BACKUP_DIR"
for f in config.json secret.key state.json alarm.json loxone_token.json session.json energy.json; do
  [ -f "$CFGDIR/$f" ] && cp -a "$CFGDIR/$f" "$BACKUP_DIR/$f"
done
DATAFILE="$LBHOMEDIR/data/plugins/$PFOLDER/decisions.log"
[ -f "$DATAFILE" ] && cp -a "$DATAFILE" "$BACKUP_DIR/decisions.log"
exit 0
