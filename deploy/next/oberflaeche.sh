#!/usr/bin/env bash
# Holt die neueste Oberfläche für next.oepnv.net, wenn es ein neues Release von oepnvnet/frontend gibt.
# Läuft alle 5 Minuten über den Timer oepnv-next-oberflaeche (systemd/); von Hand: sudo bash /opt/oepnv-next/oberflaeche.sh
#
# Wie deploy/oberflaeche.sh für die Auskunft: frontend.tar.gz (Inhalt von dist/, index.html oben) wird neben den
# aktuellen Stand entpackt, die Platzhalter %%…%% in index.html werden gesetzt (das tut sonst die Auskunft beim
# Ausliefern), dann zeigt der Verweis aktuell in einem Schritt auf den neuen Stand. Der Caddy von next liefert immer
# aktuell/ aus und braucht keinen Neustart. Ohne neues Release lädt das Skript nichts herunter.
set -euo pipefail
: "${OBERFLAECHE_REPO:=oepnvnet/frontend}"
: "${OBERFLAECHE_ORDNER:=/daten/oepnv/next/oberflaeche}"
: "${OBERFLAECHE_BEHALTEN:=2}"

# Platzhalter von index.html, Werte wie in vite.config.js der Oberfläche, Adresse von next
NAME="oepnv.net"
TITEL="oepnv.net: Wie pünktlich fahren Bus und Bahn?"
BESCHREIBUNG="Pünktlichkeit, Ausfälle und Gleiswechsel im öffentlichen Verkehr in Deutschland, aus den Daten jedes Tages."
ADRESSE="https://next.oepnv.net"
QUELLCODE="https://github.com/oepnvnet"

ziel=$OBERFLAECHE_ORDNER
install -d -m 755 "$ziel"
bisher=$(readlink "$ziel/aktuell" 2>/dev/null || echo keiner)

# Kennung des neuesten Release: Name und Zeitpunkt der Datei frontend.tar.gz
antwort=$(curl -fsSL --retry 2 --max-time 30 "https://api.github.com/repos/$OBERFLAECHE_REPO/releases/latest") || {
  echo "FEHLER: GitHub antwortet nicht auf die Frage nach dem neuesten Release; next bleibt auf $bisher." >&2
  exit 1
}
kennung=$(printf '%s' "$antwort" | python3 -c '
import json, sys
r = json.load(sys.stdin)
a = [x for x in r.get("assets", []) if x["name"] == "frontend.tar.gz"]
print(r["tag_name"] + " " + a[0]["updated_at"] + " " + a[0]["browser_download_url"] if a else "")')
[ -n "$kennung" ] || { echo "FEHLER: Das neueste Release von $OBERFLAECHE_REPO hat keine frontend.tar.gz." >&2; exit 1; }
release=${kennung%% *}
adresse=${kennung##* }
if [ -L "$ziel/aktuell" ] && [ "$(cat "$ziel/.release" 2>/dev/null)" = "${kennung% *}" ]; then
  exit 0
fi

arbeit=$(mktemp -d "$ziel/.laden-XXXXXX")
trap 'rm -rf "$arbeit"' EXIT
abbruch() {
  echo "FEHLER: $1 next bleibt auf dem bisherigen Stand ($bisher)." >&2
  exit 1
}
curl -fsSL --retry 2 --max-time 300 -o "$arbeit/frontend.tar.gz" "$adresse" || abbruch "frontend.tar.gz ließ sich nicht von $adresse holen."
mkdir "$arbeit/inhalt"
tar -xzf "$arbeit/frontend.tar.gz" -C "$arbeit/inhalt" --no-same-owner --no-same-permissions || abbruch "frontend.tar.gz ließ sich nicht entpacken."
[ -f "$arbeit/inhalt/index.html" ] || abbruch "In frontend.tar.gz liegt keine index.html auf oberster Ebene."

# Platzhalter setzen: Text für HTML maskiert, die strukturierten Daten als JSON (wie internal/oberflaeche)
NAME=$NAME TITEL=$TITEL BESCHREIBUNG=$BESCHREIBUNG ADRESSE=$ADRESSE QUELLCODE=$QUELLCODE python3 - "$arbeit/inhalt/index.html" <<'PY'
import html, json, os, sys
p = sys.argv[1]
e = os.environ
struktur = json.dumps({
    "@context": "https://schema.org", "@type": "WebApplication", "name": e["NAME"], "url": e["ADRESSE"] + "/",
    "description": e["BESCHREIBUNG"], "applicationCategory": "TravelApplication", "operatingSystem": "Web",
    "inLanguage": "de", "isAccessibleForFree": True, "image": e["ADRESSE"] + "/vorschau.png",
}, ensure_ascii=False).replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026")
s = open(p, encoding="utf-8").read()
for k in ("NAME", "TITEL", "BESCHREIBUNG", "ADRESSE", "QUELLCODE"):
    s = s.replace("%%" + k + "%%", html.escape(e[k]))
s = s.replace("%%STRUKTUR%%", struktur)
# kanonische Adresse und Vorschaubild: hier für jeden Weg die Startseite (die Auskunft setzt sie je Seite)
s = s.replace("%%KANON%%", html.escape(e["ADRESSE"] + "/")).replace("%%BILD%%", html.escape(e["ADRESSE"] + "/vorschau.png"))
open(p, "w", encoding="utf-8").write(s)
PY
chmod -R a+rX "$arbeit/inhalt"

neu="stand-$(date +%Y%m%d-%H%M%S)-$$"
mv "$arbeit/inhalt" "$ziel/$neu"
ln -sfn "$neu" "$ziel/.aktuell-neu"
mv -T "$ziel/.aktuell-neu" "$ziel/aktuell"
printf '%s\n' "${kennung% *}" >"$ziel/.release"
echo "next: Release $release in $neu (vorher $bisher)"

find "$ziel" -mindepth 1 -maxdepth 1 -type d -name 'stand-*' -printf '%f\n' | sort -r |
  tail -n +"$((OBERFLAECHE_BEHALTEN + 1))" | while read -r alt; do
    [ "$alt" = "$neu" ] || rm -rf "${ziel:?}/$alt"
  done
