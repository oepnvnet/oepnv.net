#!/usr/bin/env bash
# Holt die gebaute Oberfläche und legt sie in den Ordner, den die Auskunft liest. ausrollen.sh ruft das Skript vor dem
# Start der Dienste auf; von Hand im Ordner deploy: sudo bash oberflaeche.sh
#
# Die Datei frontend.tar.gz (Release von github.com/oepnvnet/frontend, Inhalt von dist/ mit index.html oben) wird nach
# ${FS_DATEN}/oberflaeche/stand-<Zeitstempel> entpackt; danach zeigt der Verweis aktuell in einem Schritt auf den neuen Stand.
# compose.yml bindet ${FS_DATEN}/oberflaeche unter /oberflaeche ein, auskunft.oberflaeche_ordner ist /oberflaeche/aktuell.
# Eine Anfrage sieht so nie einen halben Ordner, und die Auskunft braucht keinen Neustart. Der vorige Stand bleibt liegen,
# damit offene Seiten ihre Dateien unter /assets/ weiter finden. Misslingt der Abruf, bleibt der bisherige Stand.
#
# Einstellungen (Umgebung oder /etc/default/fahrtenschreiber-wachter, Vorlage wachter.beispiel):
#   OBERFLAECHE_QUELLE    Adresse der Datei (Vorgabe: frontend.tar.gz aus dem neuesten Release von oepnvnet/frontend)
#   OBERFLAECHE_BEHALTEN  so viele Stände bleiben liegen, der aktuelle eingeschlossen (Vorgabe 2)
#   OBERFLAECHE_ZIEL      Ordner der Stände (Vorgabe ${FS_DATEN}/oberflaeche; der zweite Stapel setzt seinen eigenen)
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
# shellcheck disable=SC1091
. ./lib.sh
: "${OBERFLAECHE_QUELLE:=https://github.com/oepnvnet/frontend/releases/latest/download/frontend.tar.gz}"
: "${OBERFLAECHE_BEHALTEN:=2}"

[[ "$OBERFLAECHE_BEHALTEN" =~ ^[1-9][0-9]*$ ]] || {
  echo "FEHLER: OBERFLAECHE_BEHALTEN steht auf \"$OBERFLAECHE_BEHALTEN\". Erlaubt ist eine ganze Zahl ab 1." >&2
  exit 1
}
ziel="${OBERFLAECHE_ZIEL:-$(env_wert FS_DATEN /srv/fahrtenschreiber/daten)/oberflaeche}"
install -d -m 755 "$ziel"
bisher="$(readlink "$ziel/aktuell" 2>/dev/null || echo keiner)"
arbeit="$(mktemp -d "$ziel/.laden-XXXXXX")"
trap 'rm -rf "$arbeit"' EXIT

abbruch() {
  echo "FEHLER: $1 Die Oberfläche bleibt auf dem bisherigen Stand ($bisher). Später erneut: sudo bash oberflaeche.sh im Ordner deploy." >&2
  exit 1
}
curl -fsSL --retry 2 --max-time 300 -o "$arbeit/frontend.tar.gz" "$OBERFLAECHE_QUELLE" \
  || abbruch "Die Oberfläche ließ sich nicht von $OBERFLAECHE_QUELLE holen; Erreichbarkeit und Adresse (OBERFLAECHE_QUELLE) prüfen."
mkdir "$arbeit/inhalt"
tar -xzf "$arbeit/frontend.tar.gz" -C "$arbeit/inhalt" --no-same-owner --no-same-permissions \
  || abbruch "frontend.tar.gz ließ sich nicht entpacken."
[ -f "$arbeit/inhalt/index.html" ] \
  || abbruch "In frontend.tar.gz liegt keine index.html auf oberster Ebene; das Archiv muss den Inhalt von dist/ enthalten (tar -czf frontend.tar.gz -C dist .)."
chmod -R a+rX "$arbeit/inhalt"

neu="stand-$(date +%Y%m%d-%H%M%S)-$$"
mv "$arbeit/inhalt" "$ziel/$neu"
# Verweis neu anlegen und über den alten benennen: rename ist ein Schritt
ln -sfn "$neu" "$ziel/.aktuell-neu"
mv -T "$ziel/.aktuell-neu" "$ziel/aktuell"
echo "Oberfläche: $neu (vorher $bisher)"

find "$ziel" -mindepth 1 -maxdepth 1 -type d -name 'stand-*' -printf '%f\n' | sort -r \
  | tail -n +"$((OBERFLAECHE_BEHALTEN + 1))" | while read -r alt; do
    [ "$alt" = "$neu" ] || rm -rf "${ziel:?}/$alt"
  done
