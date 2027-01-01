#!/bin/bash
# Laeuft bei einem Update als User "loxberry", bevor LoxBerry den alten
# Plugin-Ordner loescht. LoxBerry entfernt dabei auch config/plugins/<folder>
# komplett - config.json, secret.key und state.json werden deshalb gesichert
# und von postroot.sh wiederhergestellt (Mechanismus aus EaseeMQTT).
# Parameter (plugininstall.pl): $1=tempfile $2=pname $3=pfolder $4=pversion
# $5=lbhomedir $6=tempfolder
#
# Die Sicherung liegt neben dem Datenordner des Plugins, nicht in /tmp: dort
# kommt kein anderer Benutzer an sie heran, und sie uebersteht einen
# Stromausfall waehrend des Updates.
LBHOMEDIR="${5:-/opt/loxberry}"
PFOLDER="${3:-easeelox}"
CFGDIR="$LBHOMEDIR/config/plugins/$PFOLDER"
BACKUP_DIR="$LBHOMEDIR/data/plugins/.$PFOLDER-update-backup"
FILES="config.json secret.key state.json alarm.json loxone_token.json session.json energy.json circuit.json"

# Exit-Code 2 bricht das Update ab, die alte Version bleibt dann installiert.
fail() {
  echo "<FAIL> Sicherung der Einstellungen fehlgeschlagen ($1), Update abgebrochen." >&2
  [ -n "$NEW" ] && rm -rf "${NEW:?}"
  exit 2
}

# Rest eines abgebrochenen Updates: Solange die Einstellungen fehlen, ist er
# die einzige Kopie.
[ -f "$CFGDIR/config.json" ] || exit 0

NEW="$(mktemp -d "$LBHOMEDIR/data/plugins/.$PFOLDER-update-XXXXXXXX")" || fail "Ordner anlegen"
for f in $FILES; do
  [ -f "$CFGDIR/$f" ] || continue
  cp -p "$CFGDIR/$f" "$NEW/$f" && cmp -s "$CFGDIR/$f" "$NEW/$f" || fail "$f"
done
# Protokoll und Ladeverlauf sind entbehrlich, daran scheitert kein Update. Der
# aktuelle Verlauf liegt im Log-Ordner, die Kopie daneben ist bis 1 h alt.
for f in "$CFGDIR/history.json" "$LBHOMEDIR/log/plugins/$PFOLDER/history.json"; do
  [ -f "$f" ] && cp -p "$f" "$NEW/history.json"
done
DATAFILE="$LBHOMEDIR/data/plugins/$PFOLDER/decisions.log"
[ -f "$DATAFILE" ] && cp -p "$DATAFILE" "$NEW/decisions.log"
rm -rf "${BACKUP_DIR:?}" && mv "$NEW" "$BACKUP_DIR" || fail "Umbenennen"
exit 0
