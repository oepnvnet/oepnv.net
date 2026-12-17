#!/usr/bin/env bash
# authentik (auth.oepnv.net) ausrollen: Dateien auf die VM kopieren, Abbilder nach Digest holen, starten, prüfen.
# Aufruf auf dem Rechner mit dem Repo:  bash deploy/anmeldung/ausrollen.sh
# Ziel ist der SSH-Name oepnv (ZIEL=... für einen anderen). /opt/oepnv-anmeldung/.env muss es schon geben
# (Vorlage .env.beispiel). Endet mit Fehler, wenn authentik nach dem Start nicht gesund ist.
#
# Vor jeder Änderung sichert das Skript die bisherigen Dateien nach /opt/oepnv-anmeldung/vorher und die Datenbank nach
# /daten/oepnv/anmeldung/sicherung/vor-ausrollen.sql.gz; zurueck.sh stellt beides wieder her.
set -euo pipefail

if [ "${1:-}" != "--auf-der-vm" ]; then
  cd "$(dirname "$0")"
  ziel=${ZIEL:-oepnv}
  tar -cf - compose.yml blueprints ausrollen.sh zurueck.sh |
    ssh "$ziel" 'set -e; d=$(mktemp -d); tar -xf - -C "$d"; sudo bash "$d/ausrollen.sh" --auf-der-vm; rc=$?; rm -rf "$d"; exit $rc'
  exit $?
fi

# --- ab hier auf der VM, als root ---
neu=$(dirname "$(readlink -f "$0")")
ordner=/opt/oepnv-anmeldung
daten=/daten/oepnv/anmeldung
: "${WARTEN:=300}" # Sekunden, bis Server und Worker gesund sein müssen

if [ ! -s "$ordner/.env" ]; then
  echo "FEHLER: $ordner/.env fehlt. Aus deploy/anmeldung/.env.beispiel anlegen (Rechte 600), dann erneut ausrollen." >&2
  exit 1
fi
chmod 600 "$ordner/.env"

# Datenordner: PostgreSQL läuft als 70, authentik als 1000
install -d -m 700 -o 70 -g 70 "$daten/postgres"
install -d -m 750 -o 1000 -g 1000 "$daten/daten"
install -d -m 700 "$daten/sicherung"

# Dateien aus einem Windows-Checkout können CRLF tragen
find "$neu" -type f \( -name '*.yml' -o -name '*.yaml' -o -name '*.sh' \) -exec sed -i 's/\r$//' {} +

cd "$ordner"
if [ -f compose.yml ]; then
  rm -rf vorher && mkdir vorher
  cp -a compose.yml blueprints vorher/
  if [ -n "$(docker compose ps -q --status running postgresql 2>/dev/null)" ]; then
    docker compose exec -T postgresql pg_dump -U authentik -d authentik --clean --if-exists |
      gzip >"$daten/sicherung/vor-ausrollen.sql.gz"
    echo "Datenbank gesichert: $daten/sicherung/vor-ausrollen.sql.gz"
  fi
fi

# Ordner, die in Container eingebunden sind, nur leeren und füllen, nie ersetzen: ein Container behielte sonst den
# gelöschten alten Ordner. Deshalb bindet compose.yml nur ganze Ordner ein, nie einen Unterordner.
ersetze_inhalt() { install -d "$2" && find "$2" -mindepth 1 -delete && cp -a "$1/." "$2/"; }
ersetze_inhalt "$neu/blueprints" blueprints
cp "$neu/compose.yml" "$neu/ausrollen.sh" "$neu/zurueck.sh" .
chmod -R go-w .

docker compose config -q
docker compose pull -q
ausgabe=$(docker compose up -d --remove-orphans 2>&1) || {
  echo "$ausgabe" >&2
  echo "FEHLER: docker compose up -d ist fehlgeschlagen (Meldung oben). Zurück: sudo bash $ordner/zurueck.sh" >&2
  exit 1
}
printf '%s\n' "$ausgabe" | grep -E 'Recreat|Creat|Start' || echo "Alle Dienste liefen schon mit diesem Stand."

ende=$((SECONDS + WARTEN))
for dienst in postgresql server worker; do
  until [ "$(docker inspect -f '{{.State.Health.Status}}' "$(docker compose ps -q "$dienst")" 2>/dev/null)" = healthy ]; do
    if [ $SECONDS -ge $ende ]; then
      docker compose logs --tail 30 "$dienst" >&2
      echo "FEHLER: $dienst ist nach $WARTEN s nicht gesund (Protokoll oben). Zurück: sudo bash $ordner/zurueck.sh" >&2
      exit 1
    fi
    sleep 5
  done
done

# über die Adresse, unter der der Eingang den Server erreicht
code=$(curl -s -o /dev/null -w '%{http_code}' http://172.31.90.10:9000/-/health/ready/ || true)
if [ "$code" != 200 ]; then
  echo "FEHLER: authentik antwortet dem Eingang mit $code statt 200. Zurück: sudo bash $ordner/zurueck.sh" >&2
  exit 1
fi
docker compose ps --format '{{.Service}}: {{.Status}}'
echo "authentik läuft."
