#!/usr/bin/env bash
# Statusseite auf den Stand vor dem letzten Ausrollen zurücksetzen (Abbild und compose.yml).
# Aufruf: ssh oepnv sudo bash /opt/oepnv-status/zurueck.sh
# Ganz abschalten: ssh oepnv sudo docker compose -f /opt/oepnv-status/compose.yml down
set -euo pipefail
ordner=/opt/oepnv-status
cd "$ordner"
[ -f compose.yml.vorher ] && [ -f .env.vorher ] || { echo "FEHLER: kein früherer Stand in $ordner." >&2; exit 1; }
cp -p compose.yml.vorher compose.yml
cp -p .env.vorher .env
docker compose up -d --remove-orphans --wait --wait-timeout 90
curl -fs --max-time 5 http://172.31.90.14:8080/gesund >/dev/null || { echo "FEHLER: die Statusseite antwortet auch mit dem früheren Stand nicht." >&2; exit 1; }
echo "$(date -u '+%F %T UTC') zurück auf $(sed -n 's/^STATUS_ABBILD=sha256://p' .env | cut -c1-12)" >> ausrollen.log
echo "Statusseite läuft wieder mit dem früheren Stand."
