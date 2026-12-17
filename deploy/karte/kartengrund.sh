#!/usr/bin/env bash
# Kartengrund für /karte: Vektorkacheln von Deutschland mit Rand (Land, Wasser, Wald, Orte, Straßen, Gleise, Grenzen,
# Namen) als eine PMTiles-Datei, ausgeliefert unter /kartengrund/ (Caddy liest daraus Teile per Range-Anfrage).
# Quelle: der tägliche Planet-Build von Protomaps (Basemap, aus OpenStreetMap und Natural Earth); pmtiles extract
# lädt per Range-Anfrage nur die Kacheln im Rahmen. Läuft auf der VM als root, einmal im Monat vom Timer
# oepnv-kartengrund.timer oder von Hand:
#   ssh oepnv sudo bash /opt/oepnv-karte/kartengrund.sh            neuester Build
#   ssh oepnv sudo bash /opt/oepnv-karte/kartengrund.sh 20261217   ein bestimmter Build (Protomaps hält nur wenige Tage)
# Schreibt nach /daten/oepnv/karte/kartengrund/: deutschland-<Build>.pmtiles und stand.json, das die Seite liest.
# Die vorige Datei bleibt liegen (eine offene Seite liest noch aus ihr), ältere gehen.
set -euo pipefail

ordner=/daten/oepnv/karte
ausgabe=$ordner/kartengrund
werkzeug=$ordner/werkzeug
# Zwei Teile in einer Datei: weit draußen (bis Zoom 7) Europa von Irland bis Weißrussland, damit die Ansicht von
# ganz Deutschland auch auf breiten Schirmen keinen leeren Rand hat (36 MB); ab Zoom 8 Deutschland mit Rand bis
# Amsterdam, Brüssel, Basel, Wien, Prag und Kopenhagen. Zoom 14 genügt, darüber vergrößert MapLibre die Kacheln von
# 14 (5,8 GB beim Build vom 17.12.2026; mit Zoom 15 wären es 12 GB).
weit=-12,40,32,62
weit_bis=7
rahmen=4.0,45.8,17.0,56.2
maxzoom=14
pmtiles_version=1.31.2
pmtiles_sha256=3ed7dbf4ec2e6dfe5e25b6f70d1ffc932729f93c86db353bf514dd71010a312f
quelle=https://build.protomaps.com
liste=https://build-metadata.protomaps.dev/builds.json

install -d -m 755 "$ordner" "$ausgabe" "$werkzeug"
exec > >(tee -a "$ordner/kartengrund.log") 2>&1
echo "== $(date -u +%FT%TZ) Kartengrund"

pmtiles=$werkzeug/pmtiles-$pmtiles_version
if [ ! -x "$pmtiles" ]; then
  tmp=$(mktemp -d)
  curl -fsSL -o "$tmp/p.tar.gz" "https://github.com/protomaps/go-pmtiles/releases/download/v$pmtiles_version/go-pmtiles_${pmtiles_version}_Linux_x86_64.tar.gz"
  echo "$pmtiles_sha256  $tmp/p.tar.gz" | sha256sum -c --quiet
  tar -xzf "$tmp/p.tar.gz" -C "$tmp" pmtiles
  install -m 755 "$tmp/pmtiles" "$pmtiles"
  rm -rf "$tmp"
fi

build=${1:-}
if [ -z "$build" ]; then
  # der neueste Build mit Version 4 der Basemap (die Ebenen, die der Stil der Seite kennt)
  build=$(curl -fsS "$liste" | grep -o '"key":"[0-9]\{8\}\.pmtiles"[^}]*"version":"4\.[^"]*"' | tail -1 | cut -c8-15)
fi
[[ "$build" =~ ^[0-9]{8}$ ]] || { echo "FEHLER: kein Build gefunden ($liste)." >&2; exit 1; }
datei=deutschland-$build.pmtiles
if [ -f "$ausgabe/$datei" ]; then
  echo "$datei ist schon da."
  exit 0
fi

# Leise: niedrigste CPU- und Platten-Priorität und zwei Verbindungen, damit der laufende Stapel nichts merkt
neu=$ausgabe/.$datei.neu
teile=$ordner/.teile
rm -rf "$neu" "$teile" && mkdir -p "$teile"
leise() { nice -n 19 ionice -c 3 "$@"; }
leise "$pmtiles" extract "$quelle/$build.pmtiles" "$teile/1-weit.pmtiles" \
  --bbox="$weit" --maxzoom="$weit_bis" --download-threads=2 --quiet
leise "$pmtiles" extract "$quelle/$build.pmtiles" "$teile/2-nah.pmtiles" \
  --bbox="$rahmen" --minzoom=$((weit_bis + 1)) --maxzoom="$maxzoom" --download-threads=2 --quiet
leise "$pmtiles" merge "$teile/1-weit.pmtiles" "$teile/2-nah.pmtiles" "$neu" --quiet
rm -rf "$teile"
"$pmtiles" verify "$neu" >/dev/null
groesse=$(stat -c %s "$neu")
# Eine Datei unter 3 GB ist abgeschnitten oder der Build lückenhaft; dann bleibt der bisherige Grund
[ "$groesse" -gt 3000000000 ] || { echo "FEHLER: $datei hat nur $groesse Bytes, behalte den bisherigen." >&2; rm -f "$neu"; exit 1; }
chmod 644 "$neu"
mv "$neu" "$ausgabe/$datei"

version=$("$pmtiles" show "$ausgabe/$datei" | sed -n 's/^version //p')
stand="${build:0:4}-${build:4:2}-${build:6:2}"
printf '{"datei":"%s","stand":"%s","basemap":"%s"}\n' "$datei" "$stand" "$version" > "$ausgabe/.stand.json"
chmod 644 "$ausgabe/.stand.json"
mv "$ausgabe/.stand.json" "$ausgabe/stand.json"

# die aktuelle und die vorige Datei behalten
ls -1 "$ausgabe"/deutschland-*.pmtiles | sort | head -n -2 | xargs -r rm -f
echo "fertig: $datei, $(( groesse / 1000000 )) MB, Basemap $version"
ls -l "$ausgabe"
