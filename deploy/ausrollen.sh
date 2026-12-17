#!/usr/bin/env bash
# Stand ausrollen: Image bauen, Oberfläche holen, ALLE Dienste auf den Stand der Dateien bringen, prüfen, Build-Cache kürzen.
# Aufruf auf dem Server im Ordner deploy (nach dem Kopieren der Dateien): sudo bash ausrollen.sh
#
# Alle Dienste lesen dieselbe fahrtenschreiber.toml. Ein Dienst mit altem Image bricht nach einem Neustart mit
# „unbekannte Einstellung“ ab, sobald dort ein neuer Schlüssel steht (so stand der Verarbeiter am 17.10.2026 still).
# Deshalb erstellt dieses Skript immer alle Dienste neu, die vom Stand der Dateien abweichen, und prüft danach,
# dass jeder Container dasselbe Image nutzt und jede Statusseite gesund antwortet.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
# shellcheck disable=SC1091
. ./lib.sh
: "${AUSROLLEN_CACHE:=3GB}"   # so viel Build-Cache bleibt nach dem Ausrollen (docker builder prune --keep-storage)
: "${AUSROLLEN_WARTEN:=180}"  # Sekunden, bis jede Statusseite gesund antworten muss

exec 9>"$WACHTER_SPERRE"
flock -w 900 9 || {
  echo "Ein anderes Ausrollen läuft seit mehr als 15 Minuten (Sperre $WACHTER_SPERRE). Es abwarten oder prüfen, ob der Prozess hängt." >&2
  exit 1
}

echo "Ausrollen beginnt: $(date '+%F %T %Z')"
docker compose build sammler >/dev/null
# die Oberfläche kommt als Release von github.com/oepnvnet/frontend; misslingt das, bleibt der bisherige Stand
bash ./oberflaeche.sh || echo "Ausrollen geht mit der bisherigen Oberfläche weiter."
ausgabe=$(docker compose up -d --remove-orphans 2>&1) || {
  echo "$ausgabe" >&2
  echo "FEHLER: docker compose up -d ist fehlgeschlagen. Meldung oben lesen; häufig fehlt eine Variable in deploy/.env oder compose.yml hat einen Fehler." >&2
  exit 1
}
printf '%s\n' "$ausgabe" | grep -E 'Recreat|Creat|Start|Stopp|Remov' || echo "Alle Dienste liefen schon mit diesem Stand."

# 1. Alle Container nutzen dasselbe Image
soll=$(docker image inspect -f '{{.Id}}' fahrtenschreiber:lokal)
fehler=0
for d in $FS_IMAGE_DIENSTE; do
  c=$(docker compose ps -q "$d" | head -1)
  ist=$([ -n "$c" ] && docker inspect -f '{{.Image}}' "$c" || echo fehlt)
  if [ "$ist" != "$soll" ]; then
    echo "FEHLER: $d nutzt nicht das neue Image (ist: ${ist:0:19}, soll: ${soll:0:19}). Mit 'docker compose up -d --force-recreate $d' neu erstellen." >&2
    fehler=1
  else
    echo "Image ok: $d"
  fi
done

# 2. Jede Statusseite antwortet gesund
ende=$(( $(date +%s) + AUSROLLEN_WARTEN ))
while read -r paar; do
  [ -z "$paar" ] && continue
  name=${paar%%=*}; url=${paar#*=}
  until curl -fsS --max-time 10 "$url" >/dev/null 2>&1; do
    if [ "$(date +%s)" -ge "$ende" ]; then
      echo "FEHLER: $name antwortet unter $url nicht gesund. Log ansehen: docker compose logs --tail 50 $name" >&2
      fehler=1
      break
    fi
    sleep 3
  done
  [ "$fehler" = 0 ] && echo "Gesund: $name"
done < <(gesundheit_urls)

# 3. Aufräumen, Wächter aktualisieren
docker builder prune -f --keep-storage "$AUSROLLEN_CACHE" >/dev/null
df -h / | tail -1
bash ./installiere-wachter.sh

if [ "$fehler" != 0 ]; then
  echo "Ausrollen mit Fehlern beendet: $(date '+%F %T %Z')" >&2
  exit 1
fi
echo "Ausrollen fertig: $(date '+%F %T %Z')"
