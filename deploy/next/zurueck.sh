#!/usr/bin/env bash
# next.oepnv.net auf den Stand vor dem letzten Ausrollen zurücksetzen (Container und Caddyfile).
# Aufruf: ssh oepnv sudo bash /opt/oepnv-next/zurueck.sh
# Die Oberfläche selbst wechselt der Timer; einen früheren Stand der Oberfläche setzt
#   sudo ln -sfn stand-<…> /daten/oepnv/next/oberflaeche/aktuell
# (der Timer überschreibt ihn erst beim nächsten Release).
set -euo pipefail
ordner=/opt/oepnv-next
cd "$ordner"
if [ ! -f vorher/compose.yml ]; then
  echo "FEHLER: $ordner/vorher fehlt, es gibt keinen früheren Stand." >&2
  exit 1
fi
cp vorher/compose.yml vorher/Caddyfile .
docker compose up -d --remove-orphans --force-recreate --wait --wait-timeout 60
[ "$(curl -s -o /dev/null -w '%{http_code}' http://172.31.90.13:8080/)" = 200 ] || {
  echo "FEHLER: next antwortet nach dem Zurücksetzen nicht: docker compose -f $ordner/compose.yml logs" >&2
  exit 1
}
echo "next läuft wieder mit dem früheren Stand."
