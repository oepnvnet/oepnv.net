#!/usr/bin/env bash
# Holt einen Stand von GitHub und rollt ihn aus: Tag holen, Dateien auf diesen Stand bringen, Bild sichern, ausrollen.sh aufrufen.
#
#   sudo bash aktualisieren.sh [<Tag>]
#
# <Tag> hat die Form vMAJOR.MINOR.PATCH (zum Beispiel v0.2.1). Ohne Angabe gilt das höchste Tag. Der Aufruf mit einem älteren Tag
# rollt diesen älteren Stand aus. Läuft im Ordner deploy des Repositorys; ist der Ordner noch kein Git-Checkout (etwa weil er per tar
# kam), legt das Skript beim ersten Lauf einen an. Dateien, die nicht im Repository stehen (deploy/.env, deploy/fahrtenschreiber.toml,
# Sicherungen), bleiben unberührt.
#
# Einstellungen (Umgebung oder /etc/default/fahrtenschreiber-wachter, Vorlage wachter.beispiel):
#   AKTUALISIEREN_QUELLE          Adresse des Repositorys (Vorgabe https://github.com/oepnvnet/server.git)
#   AKTUALISIEREN_AUSROLLEN       ja: danach ausrollen.sh aufrufen; nein: nur die Dateien holen (Vorgabe ja)
#   AKTUALISIEREN_BILD            Bild, das vor dem Ausrollen als Rückweg gesichert wird (Vorgabe fahrtenschreiber:lokal)
#   AKTUALISIEREN_BILDER_BEHALTEN so viele gesicherte Bilder (<Bild>-Name vor-aktualisierung-*) bleiben (Vorgabe 3)
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
# shellcheck disable=SC1091
. ./lib.sh
: "${AKTUALISIEREN_QUELLE:=https://github.com/oepnvnet/server.git}"
: "${AKTUALISIEREN_AUSROLLEN:=ja}"
: "${AKTUALISIEREN_BILD:=fahrtenschreiber:lokal}"
: "${AKTUALISIEREN_BILDER_BEHALTEN:=3}"

fehler() { echo "FEHLER: $*" >&2; exit 1; }

# Der ganze Ablauf steht in einer Funktion: Bash liest das Skript erst vollständig ein, bevor der Checkout diese Datei überschreibt.
haupt() {
  [[ "$AKTUALISIEREN_AUSROLLEN" == "ja" || "$AKTUALISIEREN_AUSROLLEN" == "nein" ]] \
    || fehler "AKTUALISIEREN_AUSROLLEN steht auf \"$AKTUALISIEREN_AUSROLLEN\". Erlaubt sind ja und nein."
  [[ "$AKTUALISIEREN_BILDER_BEHALTEN" =~ ^[1-9][0-9]*$ ]] \
    || fehler "AKTUALISIEREN_BILDER_BEHALTEN steht auf \"$AKTUALISIEREN_BILDER_BEHALTEN\". Erlaubt ist eine ganze Zahl ab 1."
  tag="${1:-}"
  if [[ -n "$tag" && ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    fehler "Das Tag \"$tag\" hat nicht die Form vMAJOR.MINOR.PATCH, zum Beispiel v0.2.1. Ohne Angabe nimmt das Skript das höchste Tag."
  fi

  wurzel="$(cd .. && pwd)"
  # Der Ordner gehört oft einem anderen Benutzer als root; safe.directory erlaubt Git den Zugriff nur für diesen Ordner.
  g() { git -c safe.directory="$wurzel" -C "$wurzel" "$@"; }

  if [ ! -e "$wurzel/.git" ]; then
    g init --quiet
    echo "Git-Checkout in $wurzel angelegt."
  fi
  if g remote get-url origin >/dev/null 2>&1; then
    g remote set-url origin "$AKTUALISIEREN_QUELLE"
  else
    g remote add origin "$AKTUALISIEREN_QUELLE"
  fi
  g fetch --quiet --force --tags origin \
    || fehler "Die Tags von $AKTUALISIEREN_QUELLE lassen sich nicht holen. Erreichbarkeit des Servers und die Adresse prüfen (AKTUALISIEREN_QUELLE)."

  if [ -z "$tag" ]; then
    tag="$(g tag --list 'v[0-9]*.[0-9]*.[0-9]*' | sort -V | tail -n 1)"
    [ -n "$tag" ] || fehler "In $AKTUALISIEREN_QUELLE gibt es kein Tag der Form vMAJOR.MINOR.PATCH."
  fi
  g rev-parse --quiet --verify "refs/tags/$tag^{commit}" >/dev/null \
    || fehler "Das Tag $tag gibt es in $AKTUALISIEREN_QUELLE nicht. Vorhanden sind: $(g tag --list 'v[0-9]*.[0-9]*.[0-9]*' | sort -V | tail -n 5 | tr '\n' ' ')"

  # Version aus der Datei VERSION; gibt es sie noch nicht (erster Lauf nach einem tar-Ausrollen), steht "unbekannt" da
  stand() { if [ -r "$wurzel/VERSION" ]; then tr -d '[:space:]' < "$wurzel/VERSION"; else printf 'unbekannt'; fi; }
  echo "Stand vorher: $(stand)"
  g checkout --quiet --force "refs/tags/$tag"
  echo "Stand jetzt: $(stand) ($tag)"

  if [ "$AKTUALISIEREN_AUSROLLEN" = "nein" ]; then
    echo "AKTUALISIEREN_AUSROLLEN=nein: Dateien sind auf $tag, ausgerollt wird nicht."
    exit 0
  fi

  # Rückweg: das laufende Bild unter einem Namen mit Zeitstempel sichern, ältere gesicherte Bilder aufräumen
  repo_name="${AKTUALISIEREN_BILD%%:*}"
  if command -v docker >/dev/null 2>&1 && docker image inspect "$AKTUALISIEREN_BILD" >/dev/null 2>&1; then
    sicherung="vor-aktualisierung-$(date +%Y%m%d-%H%M%S)"
    docker tag "$AKTUALISIEREN_BILD" "$repo_name:$sicherung"
    echo "Rückweg: docker tag $repo_name:$sicherung $AKTUALISIEREN_BILD && docker compose up -d --force-recreate (im Ordner deploy)"
    { docker image ls "$repo_name" --format '{{.Tag}}' | grep '^vor-aktualisierung-' || true; } | sort -r \
      | tail -n +"$((AKTUALISIEREN_BILDER_BEHALTEN + 1))" | while read -r alt; do docker rmi "$repo_name:$alt" >/dev/null; done
  fi

  exec bash ./ausrollen.sh
}

haupt "$@"; exit $?
