#!/usr/bin/env bash
# Statusseite ausrollen: Stand aus Git (HEAD) auf die VM, Abbild bauen, starten, prüfen; misslingt das, gilt
# von selbst wieder der vorige Stand.
# Aufruf auf dem Rechner mit dem Repo:  bash deploy/status/ausrollen.sh
# Ziel ist der SSH-Name oepnv (ZIEL=... für einen anderen). Gebaut wird der eingecheckte Stand, nicht die Arbeitskopie.
#
# Das Abbild heißt oepnv-status:<Commit> und steht in /opt/oepnv-status/.env als STATUS_ABBILD mit seiner ID
# (sha256:…). Gebaut wird in einem eigenen BuildKit mit einem Kern und 2 GB, damit das Bauen den Stapeln nichts nimmt;
# danach hält das Skript ihn an. Zurück: ssh oepnv sudo bash /opt/oepnv-status/zurueck.sh
set -euo pipefail

if [ "${1:-}" != "--auf-der-vm" ]; then
  cd "$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"
  pfade="go.mod go.sum cmd/statusseite internal/statusseite deploy/status"
  # shellcheck disable=SC2086
  if [ -n "$(git status --porcelain -- $pfade)" ]; then
    echo "Hinweis: nicht eingecheckte Änderungen unter $pfade gehen nicht mit, gebaut wird $(git rev-parse --short HEAD)." >&2
  fi
  sha=$(git rev-parse HEAD)
  ziel=${ZIEL:-oepnv}
  # shellcheck disable=SC2086
  git archive --format=tar HEAD $pfade |
    ssh "$ziel" "set -e; d=\$(mktemp -d); tar -xf - -C \"\$d\"; sudo bash \"\$d/deploy/status/ausrollen.sh\" --auf-der-vm \"\$d\" $sha; rc=\$?; rm -rf \"\$d\"; exit \$rc"
  exit $?
fi

# --- ab hier auf der VM, als root ---
quelle=$2
sha=$3
ordner=/opt/oepnv-status
bauer=oepnv-status-bau
bild="oepnv-status:${sha:0:12}"
fehler() { echo "FEHLER: $1" >&2; exit 1; }

install -d -m 755 "$ordner"
cd "$ordner"
find "$quelle/deploy/status" -type f -exec sed -i 's/\r$//' {} +

if ! docker image inspect "$bild" >/dev/null 2>&1; then
  if ! docker buildx inspect "$bauer" >/dev/null 2>&1; then
    docker buildx create --name "$bauer" --driver docker-container \
      --driver-opt "cpu-period=100000" --driver-opt "cpu-quota=100000" \
      --driver-opt "memory=2g" --driver-opt "memory-swap=2g" >/dev/null
  fi
  echo "Baue $bild (ein Kern, 2 GB)"
  nice -n 10 docker buildx build --builder "$bauer" --load --quiet -t "$bild" -f "$quelle/deploy/status/Dockerfile" "$quelle" >/dev/null ||
    fehler "Das Abbild ließ sich nicht bauen; die Statusseite läuft unverändert weiter."
  docker buildx prune --builder "$bauer" -f --keep-storage 1GB >/dev/null || true
  docker stop "buildx_buildkit_${bauer}0" >/dev/null 2>&1 || true
fi
id=$(docker image inspect -f '{{.Id}}' "$bild")

# Rückweg: bisherigen Stand sichern
if [ -f compose.yml ]; then
  cp -p compose.yml compose.yml.vorher
  cp -p .env .env.vorher
fi
stapel=$(sed -n 's/^STATUS_STAPEL=//p' .env 2>/dev/null || true)
cp "$quelle/deploy/status/compose.yml" "$quelle/deploy/status/zurueck.sh" .
{
  echo "# von ausrollen.sh geschrieben: Abbild ${bild} vom Commit ${sha}"
  echo "STATUS_ABBILD=${id}"
  echo "STATUS_STAPEL=${stapel:-live}"
} > .env
chmod 644 .env compose.yml

zurueck() {
  echo "$1" >&2
  if [ -f compose.yml.vorher ]; then
    echo "Stelle den vorigen Stand wieder her." >&2
    bash "$ordner/zurueck.sh" || true
  fi
  exit 1
}
docker compose config -q
docker compose up -d --remove-orphans --wait --wait-timeout 90 >/dev/null 2>&1 ||
  { docker compose logs --tail 30 status >&2; zurueck "FEHLER: Die Statusseite wird nicht gesund (Protokoll oben)."; }
# so, wie der Eingang sie erreicht; der erste Stand braucht ein paar Abfragen an Prometheus
for _ in $(seq 1 30); do
  curl -fs --max-time 5 http://172.31.90.14:8080/status.json | grep -q '"teile":\[{' && break
  sleep 2
done
curl -fs --max-time 5 http://172.31.90.14:8080/status.json | grep -q '"teile":\[{' ||
  zurueck "FEHLER: /status.json nennt nach 60 s keine Teile."
curl -fs --max-time 5 http://172.31.90.14:8080/ | grep -q 'id="stand"' || zurueck "FEHLER: Die Seite enthält keinen Stand."

# Abbilder aufräumen: das laufende, das vorige und die drei jüngsten bleiben
behalten="$id $(sed -n 's/^STATUS_ABBILD=//p' .env.vorher 2>/dev/null || true)"
docker image ls oepnv-status --format '{{.CreatedAt}}\t{{.ID}}\t{{.Tag}}' | sort -r | tail -n +4 | while IFS=$'\t' read -r _ i t; do
  case "$behalten" in *"$i"*) continue ;; esac
  docker rmi "oepnv-status:$t" >/dev/null 2>&1 || true
done
echo "$(date -u '+%F %T UTC') ${sha:0:12} ${id:7:12}" >> ausrollen.log
docker compose ps --format '{{.Service}}: {{.Status}}'
echo "Statusseite läuft mit ${sha:0:12}."
