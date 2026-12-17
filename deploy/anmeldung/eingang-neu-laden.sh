#!/usr/bin/env bash
# Neue Wege im Eingang (deploy/proxy/Caddyfile) übernehmen, ohne den Container neu zu starten, mit Rückweg.
# Aufruf auf dem Rechner mit dem Repo:  bash deploy/anmeldung/eingang-neu-laden.sh
# Ziel ist der SSH-Name oepnv (ZIEL=... für einen anderen).
#
# Ablauf auf der VM:
#  1. https://oepnv.net/ muss vorher mit 200 antworten, sonst bricht das Skript ab
#  2. die neue Datei im Container mit "caddy validate" prüfen
#  3. die laufende Datei nach /opt/oepnv-proxy/Caddyfile.vorher sichern, die neue an ihre Stelle schreiben (in die
#     bestehende Datei, nicht ersetzen: der Container hat die Datei selbst eingebunden und sähe eine neue nicht)
#  4. "caddy reload", danach https://oepnv.net/ prüfen und dass die Adresse des Besuchers ankommt
#  5. misslingt 4., die gesicherte Datei zurückschreiben und erneut laden
# Container und oepnv-proxy-eingang bleiben unberührt; laufende Verbindungen behalten ihren Weg.
set -euo pipefail

if [ "${1:-}" != "--auf-der-vm" ]; then
  cd "$(dirname "$0")"
  ziel=${ZIEL:-oepnv}
  tar -cf - eingang-neu-laden.sh -C ../proxy Caddyfile |
    ssh "$ziel" 'set -e; d=$(mktemp -d); tar -xf - -C "$d"; sudo bash "$d/eingang-neu-laden.sh" --auf-der-vm; rc=$?; rm -rf "$d"; exit $rc'
  exit $?
fi

# --- ab hier auf der VM, als root ---
neu=$(dirname "$(readlink -f "$0")")/Caddyfile
sed -i 's/\r$//' "$neu"
ordner=/opt/oepnv-proxy
cd "$ordner"

# öffentliche Seite: 200; Prüfweg auf status.oepnv.net: nennt die Adresse des Besuchers, also die der VM selbst
pruefen() {
  local code
  for _ in 1 2 3 4 5; do
    code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 20 https://oepnv.net/ || true)
    [ "$code" = 200 ] && break
    sleep 2
  done
  if [ "$code" != 200 ]; then
    echo "https://oepnv.net/ antwortet mit $code" >&2
    return 1
  fi
  # der Prüfweg status.oepnv.net/eingang-pruefen muss die öffentliche Adresse der VM nennen, keine aus dem VPN oder
  # einem Docker-Netz (sonst ginge X-Forwarded-For verloren)
  if grep -q '/eingang-pruefen' Caddyfile; then
    local adresse
    adresse=$(curl -s --max-time 10 https://status.oepnv.net/eingang-pruefen | sed -n 's/^Adresse des Besuchers: //p')
    if ! printf '%s' "$adresse" | grep -Eq '^[0-9a-f.:]+$' || printf '%s' "$adresse" | grep -Eq '^(10|172|100|127)\.'; then
      echo "status.oepnv.net nennt als Adresse des Besuchers '$adresse' statt der öffentlichen Adresse der VM" >&2
      return 1
    fi
  fi
}

if cmp -s "$neu" Caddyfile; then
  echo "Der Eingang hat diesen Stand schon."
  exit 0
fi
pruefen || { echo "FEHLER: schon vor dem Neuladen gestört, nichts geändert." >&2; exit 1; }

docker compose exec -T proxy sh -c 'cat > /config/Caddyfile.neu' <"$neu"
if ! docker compose exec -T proxy caddy validate --config /config/Caddyfile.neu --adapter caddyfile >/tmp/caddy-validate.log 2>&1; then
  cat /tmp/caddy-validate.log >&2
  echo "FEHLER: die neue Caddyfile ist ungültig (Meldung oben), nichts geändert." >&2
  exit 1
fi

cp -p Caddyfile Caddyfile.vorher
cp "$neu" "Caddyfile.$(date +%Y%m%d-%H%M%S)"
cat "$neu" >Caddyfile
neu_laden() { docker compose exec -T proxy caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile; }

if neu_laden && pruefen; then
  ls -1t Caddyfile.2* 2>/dev/null | tail -n +11 | xargs -r rm -f # die letzten zehn Stände bleiben
  echo "Eingang neu geladen, https://oepnv.net/ antwortet mit 200."
  exit 0
fi

echo "FEHLER nach dem Neuladen: alte Caddyfile wird wiederhergestellt." >&2
cat Caddyfile.vorher >Caddyfile
neu_laden || true
if pruefen; then
  echo "Alter Stand wieder aktiv, https://oepnv.net/ antwortet mit 200." >&2
else
  echo "ALARM: auch der alte Stand antwortet nicht. Direkter Weg: sudo systemctl stop oepnv-proxy-eingang" >&2
fi
exit 1
