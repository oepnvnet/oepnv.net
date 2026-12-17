#!/usr/bin/env bash
# next.oepnv.net ausrollen: Dateien auf die VM kopieren, Timer für die Oberfläche einrichten, Oberfläche holen,
# Caddy nach Digest holen, starten, prüfen.
# Aufruf auf dem Rechner mit dem Repo:  bash deploy/next/ausrollen.sh   (ZIEL=... für einen anderen SSH-Namen als oepnv)
# Den Weg im Eingang (forward_auth, dann dieser Container) legt deploy/proxy/Caddyfile fest, übernommen mit
# deploy/anmeldung/eingang-neu-laden.sh.
set -euo pipefail

if [ "${1:-}" != "--auf-der-vm" ]; then
  cd "$(dirname "$0")"
  ziel=${ZIEL:-oepnv}
  tar -cf - compose.yml Caddyfile oberflaeche.sh systemd ausrollen.sh zurueck.sh |
    ssh "$ziel" 'set -e; d=$(mktemp -d); tar -xf - -C "$d"; sudo bash "$d/ausrollen.sh" --auf-der-vm; rc=$?; rm -rf "$d"; exit $rc'
  exit $?
fi

# --- ab hier auf der VM, als root ---
neu=$(dirname "$(readlink -f "$0")")
ordner=/opt/oepnv-next
find "$neu" -type f -exec sed -i 's/\r$//' {} +

install -d -m 755 "$ordner" /daten/oepnv/next /daten/oepnv/karte/kartengrund
cd "$ordner"
if [ -f compose.yml ]; then
  rm -rf vorher && mkdir vorher
  cp -a compose.yml Caddyfile vorher/
fi
cp "$neu/compose.yml" "$neu/Caddyfile" "$neu/oberflaeche.sh" "$neu/ausrollen.sh" "$neu/zurueck.sh" .
chmod 644 compose.yml Caddyfile && chmod 755 oberflaeche.sh ausrollen.sh zurueck.sh

install -m 644 "$neu"/systemd/oepnv-next-oberflaeche.* /etc/systemd/system/
systemctl daemon-reload
systemctl start oepnv-next-oberflaeche.service || {
  echo "FEHLER: Die Oberfläche ließ sich nicht holen: journalctl -u oepnv-next-oberflaeche" >&2
  [ -L /daten/oepnv/next/oberflaeche/aktuell ] || exit 1
}
systemctl enable --now oepnv-next-oberflaeche.timer >/dev/null

fehler() {
  echo "FEHLER: $1 Zurück: sudo bash $ordner/zurueck.sh" >&2
  exit 1
}
docker compose config -q
docker compose pull -q
docker compose up -d --remove-orphans --wait --wait-timeout 60 || fehler "next startet nicht: docker compose -f $ordner/compose.yml logs"
# geänderte Caddyfile übernehmen (die Datei ist eingebunden, ein Neustart des Containers kostet nur next)
docker compose restart web >/dev/null
docker compose up -d --wait --wait-timeout 60 >/dev/null || fehler "next startet nach dem Neuladen nicht."

# über die Adresse, unter der der Eingang den Container erreicht
[ "$(curl -s -o /dev/null -w '%{http_code}' http://172.31.90.13:8080/)" = 200 ] || fehler "Die Oberfläche antwortet nicht mit 200."
[ "$(curl -s -o /dev/null -w '%{http_code}' http://172.31.90.13:8080/ort/Kassel)" = 200 ] || fehler "Tiefe Adressen bekommen nicht index.html."
[ "$(curl -s -o /dev/null -w '%{http_code}' http://172.31.90.13:8080/start/zahlen)" = 200 ] || fehler "Die Auskunft antwortet über next nicht."
curl -s http://172.31.90.13:8080/ | grep -q '%%' && fehler "index.html enthält noch Platzhalter %%…%%."
# jede Seite bekommt dieselbe index.html wie die Startseite, keine geht an die Auskunft (sonst fehlen ihre Dateien)
start=$(curl -s http://172.31.90.13:8080/ | grep -o 'assets/index-[^"]*\.js' | head -1)
for seite in /erkunden /lage /abfrage /karte /zahlen /verbindung; do
  [ "$(curl -s "http://172.31.90.13:8080$seite" | grep -o 'assets/index-[^"]*\.js' | head -1)" = "$start" ] || fehler "$seite bekommt nicht die index.html der Oberfläche."
done
# Skripte kommen komprimiert
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip' "http://172.31.90.13:8080/$start" | grep -qi '^content-encoding: gzip' ||
  fehler "Die Skripte der Oberfläche kommen nicht komprimiert."
# Kartengrund (deploy/karte): stand.json und ein Stück der Datei per Range-Anfrage, unkomprimiert
if [ -f /daten/oepnv/karte/kartengrund/stand.json ]; then
  datei=$(sed -n 's/.*"datei":"\([^"]*\)".*/\1/p' /daten/oepnv/karte/kartengrund/stand.json)
  [ "$(curl -s -o /dev/null -w '%{http_code}' http://172.31.90.13:8080/kartengrund/stand.json)" = 200 ] || fehler "/kartengrund/stand.json fehlt."
  [ "$(curl -s -o /dev/null -w '%{http_code} %{size_download}' -H 'Accept-Encoding: gzip' -r 0-126 "http://172.31.90.13:8080/kartengrund/$datei")" = "206 127" ] ||
    fehler "Der Kartengrund kommt nicht in Stücken (Range-Anfrage auf /kartengrund/$datei)."
else
  echo "Hinweis: Noch kein Kartengrund; die Karte zeigt die Fahrzeuge auf ruhiger Fläche. Holen: bash deploy/karte/ausrollen.sh"
fi
echo "next läuft: Oberfläche $(cat /daten/oepnv/next/oberflaeche/.release)"
