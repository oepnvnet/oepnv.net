#!/usr/bin/env bash
# authentik auf den Stand vor dem letzten Ausrollen zurücksetzen.
# Aufruf: ssh oepnv sudo bash /opt/oepnv-anmeldung/zurueck.sh
#
# Stellt die Dateien aus /opt/oepnv-anmeldung/vorher wieder her. Hat das letzte Ausrollen das Abbild von authentik
# gewechselt, hat die neue Fassung die Datenbank womöglich schon umgebaut; dann spielt das Skript auch die Sicherung
# von vor dem Ausrollen ein (alles, was seitdem in authentik geändert wurde, geht dabei verloren).
set -euo pipefail
ordner=/opt/oepnv-anmeldung
sicherung=/daten/oepnv/anmeldung/sicherung/vor-ausrollen.sql.gz
cd "$ordner"

if [ ! -f vorher/compose.yml ]; then
  echo "FEHLER: $ordner/vorher fehlt, es gibt keinen früheren Stand." >&2
  exit 1
fi

abbild() { grep -m1 'goauthentik/server' "$1" | sed 's/.*image: *//'; }
alt=$(abbild vorher/compose.yml)
jetzt=$(abbild compose.yml)

# eingebundene Ordner nur leeren und füllen, nie ersetzen
find blueprints -mindepth 1 -delete && cp -a vorher/blueprints/. blueprints/
cp vorher/compose.yml .

if [ "$alt" != "$jetzt" ] && [ -s "$sicherung" ]; then
  echo "Abbild wechselt zurück auf $alt: Datenbank aus $sicherung einspielen."
  docker compose stop server worker
  docker compose up -d --wait postgresql
  gunzip -c "$sicherung" | docker compose exec -T postgresql psql -q -v ON_ERROR_STOP=1 -U authentik -d authentik
fi

docker compose up -d --remove-orphans --wait --wait-timeout 300
code=$(curl -s -o /dev/null -w '%{http_code}' http://172.31.90.10:9000/-/health/ready/ || true)
if [ "$code" != 200 ]; then
  echo "FEHLER: authentik antwortet nach dem Zurücksetzen mit $code. Protokoll: docker compose -f $ordner/compose.yml logs server worker" >&2
  exit 1
fi
echo "authentik läuft wieder mit dem früheren Stand ($alt)."
