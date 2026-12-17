#!/usr/bin/env bash
# Vergleicht den zweiten Stapel mit dem laufenden für einen UTC-Tag.
#
#   sudo bash /opt/oepnv-zweit/repo/deploy/zweit/vergleich.sh <JJJJ-MM-TT> [tabellen|anfragen|roh]
#
# Ohne zweite Angabe laufen alle drei Teile:
#   tabellen  Zeilen und Prüfsumme je Tabelle und Quelle in beiden ClickHouse-Datenbanken, über die stabilen Spalten
#             (ohne Einfügezeiten). Änderungsprotokolle: die Zeilen aus den Abrufen des Tages. Tabellen mit Endstand
#             (Replacing): der Stand je Schlüssel am Ende des Tages (argMax nach abgerufen), unabhängig davon, ob
#             ClickHouse schon zusammengeführt hat. Fakten (ankunft*): der Tag nach FINAL. GTFS: je Version, die der
#             zweite Stapel kennt. Nicht verglichen: Zustand (verarbeitung_stand), Besucher (nutzung), Zwischenspeicher
#             (reise_*), gtfs_fahrtinhalt (über den Inhalts-Hash in gtfs_fahrt erfasst).
#   anfragen  die Antworten der öffentlichen Lese-Schnittstellen beider Auskünfte auf die Anfragen in
#             vergleich-anfragen.txt, auf den Tag festgelegt; JSON wird sortiert und ohne Laufzeitfelder verglichen.
#   roh       Antworten je Quelle in beiden Rohspeichern, nur für die Quellen, die der zweite Stapel selbst abruft.
#             Die Abrufe liegen zeitlich versetzt, gleich heißt hier: Zahl der Antworten weicht höchstens 2 % ab.
#
# Ausgabe: je Teil eine Zeile „gleich / verschieden“, darunter jede Abweichung. Einzelheiten der Anfragen liegen in
# /opt/oepnv-zweit/vergleich/<Tag>/. Rückgabe 0 bei voller Gleichheit, 1 bei einer Abweichung, 2 bei einem Fehler.
#
# Kosten für den laufenden Stapel: lesende Abfragen mit readonly, max_threads 2 und höchstens 2 GB Speicher, Tabelle
# für Tabelle nacheinander; die Anfragen gehen einzeln an den internen Port der laufenden Auskunft.
#
# VERGLEICH_TABELLEN="tabelle1 tabelle2" beschränkt den Teil tabellen auf diese Tabellen.
#
# Prüfen, dass der Vergleich Abweichungen findet: VERGLEICH_STOERUNG=1 ändert bei jeder dritten Anfrage die Anfrage an
# den zweiten Stapel (anderer Tag) und muss „verschieden“ melden.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
# shellcheck disable=SC1091
. ./lib.sh
: "${LIVE_CLICKHOUSE:=deploy-clickhouse-1}"
: "${ZWEIT_CLICKHOUSE:=oepnv-zweit-clickhouse-1}"
: "${LIVE_AUSKUNFT:=127.0.0.1:8082}"
: "${ZWEIT_AUSKUNFT:=127.0.0.1:18192}"
: "${VERGLEICH_ORDNER:=$ZWEIT_WURZEL/vergleich}"
ROH_QUELLEN="callabike callabike_stammdaten dwd_warnungen openstation_netex openstation_siri"

tag="${1:-}"
[[ "$tag" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || { sed -n '2,25p' "$0"; exit 2; }
teile="${2:-tabellen anfragen roh}"
morgen=$(date -u -d "$tag +1 day" +%F)
ordner="$VERGLEICH_ORDNER/$tag"
install -d -m 755 "$ordner"
zusammenfassung="$ordner/zusammenfassung.tsv"
: > "$zusammenfassung"
abweichung=0

# sql <container> : SQL von stdin lesend ausführen, Ergebnis als TSV
sql() {
  docker exec -i "$1" sh -c 'p="${CLICKHOUSE_PASSWORD:-$CLICKHOUSE_PASSWORT}"; u="${CLICKHOUSE_USER:-fahrtenschreiber}"
    exec clickhouse-client --user "$u" --password "$p" -d fahrtenschreiber --readonly 1 --max_threads 2 \
      --max_memory_usage 2000000000 --max_execution_time 600 --format TSV'
}
beide() { local q; q=$(cat); zwei "$1" "$q" "$(zweit_sicht "$q")"; }
zwei() { printf '%s' "$2" | sql "$LIVE_CLICKHOUSE" > "$1.live" && printf '%s' "$3" | sql "$ZWEIT_CLICKHOUSE" > "$1.zweit"; }

# GTFS-Versionen: Die Version ist der Hash des ZIP. Der zweite Stapel liest ältere ZIP-Antworten neu gepackt aus dem
# Rohspeicher und vergibt so andere Versionen für denselben Abruf (oepnvnet/server#39). Zuordnung über Quelle, Strom
# und Abrufzeit; auf der Seite des zweiten Stapels werden version und fahrplan in die Werte des laufenden übersetzt.
versionen_zuordnen() {
  local q="SELECT concat(quelle, '|', strom, '|', toString(abgerufen)), quelle, version FROM gtfs_version FINAL"
  LC_ALL=C join -t $'\t' <(sql "$ZWEIT_CLICKHOUSE" <<<"$q" | LC_ALL=C sort) <(sql "$LIVE_CLICKHOUSE" <<<"$q" | LC_ALL=C sort) \
    | awk -F'\t' '$3 != $5 { print $2 "\t" $3 "\t" $5 }' > "$ordner/versionen.tsv"
  liste() { awk -F'\t' -v s="$1" 'BEGIN { printf "[" } { v = (s == 0) ? $2 : (s == 1) ? $3 : (s == 2) ? $1 " " $2 : $1 " " $3
    printf "%s\x27%s\x27", (NR > 1 ? "," : ""), v } END { printf "]" }' "$ordner/versionen.tsv"; }
  ZWEIT_VERSION="transform(version, $(liste 0), $(liste 1), version)"
  ZWEIT_FAHRPLAN="transform(fahrplan, $(liste 2), $(liste 3), fahrplan)"
  export ZWEIT_VERSION ZWEIT_FAHRPLAN
}
# zweit_sicht <SQL>: die Spalten version und fahrplan des zweiten Stapels in die Werte des laufenden übersetzen
zweit_sicht() {
  if [ ! -s "$ordner/versionen.tsv" ]; then printf '%s' "$1"; return; fi
  printf '%s' "$1" | perl -pe 's/(?<![\w.])version(?![\w\x27])/$ENV{ZWEIT_VERSION}/g; s/(?<![\w.])fahrplan(?![\w\x27])/$ENV{ZWEIT_FAHRPLAN}/g'
}

# vergleiche_tsv <name> <datei-stamm>: Zeilen "quelle<TAB>zeilen<TAB>summe" beider Seiten gegenüberstellen
vergleiche_tsv() {
  local name=$1 stamm=$2
  LC_ALL=C join -t $'\t' -a1 -a2 -e '-' -o '0,1.2,1.3,2.2,2.3' <(LC_ALL=C sort "$stamm.live") <(LC_ALL=C sort "$stamm.zweit") \
    | awk -F'\t' -v t="$name" 'BEGIN{OFS="\t"} { print "tabellen", t, $1, $2, $4, (($2==$4 && $3==$5) ? "gleich" : "verschieden") }' >> "$zusammenfassung"
}

spalten() { # spalten <tabelle> <ohne,komma,getrennt>: gemeinsame Spalten beider Seiten ohne die genannten
  local t=$1 ohne=$2 q
  q="SELECT name FROM system.columns WHERE database = 'fahrtenschreiber' AND table = '$t' AND name NOT IN ('$(sed "s/,/','/g" <<<"$ohne")') ORDER BY position"
  LC_ALL=C comm -12 <(sql "$LIVE_CLICKHOUSE" <<<"$q" | LC_ALL=C sort) <(sql "$ZWEIT_CLICKHOUSE" <<<"$q" | LC_ALL=C sort) | paste -sd, -
}
hat_quelle() { sql "$ZWEIT_CLICKHOUSE" <<<"SELECT count() FROM system.columns WHERE database = 'fahrtenschreiber' AND table = '$1' AND name = 'quelle'"; }

# art: log (Zeilen der Abrufe des Tages), stand (Endstand je Schlüssel am Tagesende), final (FINAL)
TABELLEN="
echtzeit_aenderung|log|toDate(abgerufen) = '$tag'|
iris_aenderung|log|toDate(abgerufen) = '$tag'|
gbfs_fahrzeug|log|toDate(abgerufen) = '$tag'|
gbfs_station_status|log|toDate(abgerufen) = '$tag'|
gbfs_station|log|toDate(abgerufen) = '$tag'|
anlage_status|log|toDate(abgerufen) = '$tag'|
anlage|log|toDate(abgerufen) = '$tag'|
autobahn_ereignis|log|toDate(abgerufen) = '$tag'|
dokument|log|toDate(abgerufen) = '$tag'|
netex_bahnhof|log|toDate(abgerufen) = '$tag'|
netex_steig|log|toDate(abgerufen) = '$tag'|
echtzeit_fahrt|stand|start_datum = '$tag'|abgerufen
iris_plan|stand|betriebstag = '$tag'|abgerufen
iris_meldung|stand|toDate(abgerufen) = '$tag'|abgerufen
meldung|stand|toDate(abgerufen) = '$tag'|abgerufen
dwd_warnung|stand|toDate(abgerufen) = '$tag'|abgerufen
betriebsereignis|final|toDate(zeit) = '$tag'|
quarantaene|final|tag = '$tag'|erfasst
ankunft|final|tag = '$tag'|geschrieben
ankunft_lauf|final|tag = '$tag'|geschrieben,bis
ankunft_bahnhof|log|tag = '$tag'|
ankunft_linie|log|tag = '$tag'|
ankunft_tag|log|tag = '$tag'|
"

nur() { [ -z "${VERGLEICH_TABELLEN:-}" ] || [[ " $VERGLEICH_TABELLEN " == *" $1 "* ]]; }

tabellen() {
  local t art bed ohne cols q schluessel quelle
  while IFS='|' read -r t art bed ohne; do
    [ -n "$t" ] || continue
    nur "$t" || continue
    cols=$(spalten "$t" "${ohne:-_}")
    [ -n "$cols" ] || { printf 'tabellen\t%s\t-\t-\t-\tfehlt\n' "$t" >> "$zusammenfassung"; abweichung=1; continue; }
    quelle=$([ "$(hat_quelle "$t")" = 1 ] && echo quelle || echo "'-'")
    case $art in
      log) q="SELECT $quelle, count(), sum(cityHash64(toString(tuple($cols)))) FROM $t WHERE $bed GROUP BY 1" ;;
      final) q="SELECT $quelle, count(), sum(cityHash64(toString(tuple($cols)))) FROM $t FINAL WHERE $bed GROUP BY 1" ;;
      stand)
        schluessel=$(sql "$ZWEIT_CLICKHOUSE" <<<"SELECT sorting_key FROM system.tables WHERE database = 'fahrtenschreiber' AND name = '$t'")
        q="SELECT q, count(), sum(cityHash64(k, h)) FROM (SELECT $quelle AS q, toString(tuple($schluessel)) AS k,
             argMax(toString(tuple($cols)), abgerufen) AS h FROM $t WHERE $bed AND abgerufen < '$morgen' GROUP BY q, k) GROUP BY q" ;;
    esac
    beide "$ordner/t-$t" <<<"$q" || { echo "FEHLER bei Tabelle $t" >&2; exit 2; }
    vergleiche_tsv "$t" "$ordner/t-$t"
  done <<<"$TABELLEN"

  # GTFS: alle Abrufe, die der zweite Stapel bis zum Ende des Tages verarbeitet hat, auf beiden Seiten. Die Größe in
  # gtfs_version ist die des ZIP und deshalb ebenso verschieden wie die Version (#39); sie zählt nicht.
  local abrufe
  abrufe=$(sql "$ZWEIT_CLICKHOUSE" <<<"SELECT DISTINCT concat(quelle, '|', strom, '|', toString(abgerufen)) FROM gtfs_version WHERE abgerufen < '$morgen'" \
    | awk 'BEGIN { printf "[" } { printf "%s\x27%s\x27", (NR > 1 ? "," : ""), $0 } END { printf "]" }')
  for t in gtfs_version gtfs_fahrt gtfs_haltestelle gtfs_linie gtfs_betreiber gtfs_kalender gtfs_kalender_ausnahme gtfs_fahrtverlauf gtfs_verlaufpunkt; do
    nur "$t" || continue
    ohne=_; [ "$t" = gtfs_version ] && ohne=groesse
    cols=$(spalten "$t" "$ohne")
    q="SELECT quelle, count(), sum(cityHash64(toString(tuple($cols)))) FROM $t FINAL
       WHERE (quelle, version) IN (SELECT quelle, version FROM gtfs_version FINAL
         WHERE has(${abrufe:-[]}, concat(quelle, '|', strom, '|', toString(abgerufen)))) GROUP BY quelle"
    beide "$ordner/t-$t" <<<"$q" || { echo "FEHLER bei Tabelle $t" >&2; exit 2; }
    vergleiche_tsv "$t" "$ordner/t-$t"
  done
}

anfragen() {
  local programm
  programm=$(cat <<'PY'
import gzip, hashlib, json, sys, urllib.request, urllib.error, datetime
tag, live, zweit, ordner, stoerung = sys.argv[1:6]
# GTFS-Versionen des zweiten Stapels -> laufender Stapel (versionen.tsv, oepnvnet/server#39)
ABBILD = {}
try:
    for z in open(ordner + "/versionen.tsv"):
        q, vz, vl = z.rstrip(chr(10)).split(chr(9))
        ABBILD[vz] = vl
except FileNotFoundError:
    pass
vortag = (datetime.date.fromisoformat(tag) - datetime.timedelta(days=1)).isoformat()
# Felder, die je Aufruf anders sind (Laufzeit, Zeitpunkt der Antwort), nicht der Inhalt
FLUECHTIG = {"millisekunden", "ms", "dauer_ms", "dauer", "sekunden", "erzeugt", "jetzt", "gerechnet", "zeitpunkt",
             "laufzeit", "abfrage_ms", "zwischengespeichert", "zwischenspeicher", "cache", "alter_s"}
# Listen ohne feste Reihenfolge: GeoJSON-Objekte der Karte; „wacklig“ von /karte/anschluesse (oepnvnet/server#27)
OHNE_REIHENFOLGE = {"features", "wacklig"}

def hole(adresse, methode, pfad, koerper):
    daten = koerper.encode() if koerper else None
    r = urllib.request.Request("http://" + adresse + pfad, data=daten, method=methode,
                               headers={"Accept-Encoding": "gzip", "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(r, timeout=300) as a:
            status, roh, enc = a.status, a.read(), a.headers.get("Content-Encoding", "")
    except urllib.error.HTTPError as e:
        status, roh, enc = e.code, e.read(), e.headers.get("Content-Encoding", "")
    if enc == "gzip":
        roh = gzip.decompress(roh)
    return status, roh

def normal(x):
    if isinstance(x, dict):
        return {k: (sorted((normal(e) for e in v), key=lambda e: json.dumps(e, sort_keys=True))
                    if k in OHNE_REIHENFOLGE and isinstance(v, list) else normal(v))
                for k, v in sorted(x.items()) if k not in FLUECHTIG}
    if isinstance(x, list):
        return [normal(v) for v in x]
    return x

def blaetter(x, pfad="", aus=None):
    aus = {} if aus is None else aus
    if isinstance(x, dict):
        for k, v in x.items(): blaetter(v, pfad + "." + k, aus)
    elif isinstance(x, list):
        for i, v in enumerate(x): blaetter(v, pfad + "[%d]" % i, aus)
    else:
        aus[pfad] = x
    return aus

def abbilden(x):
    if isinstance(x, dict):
        return {k: abbilden(v) for k, v in x.items()}
    if isinstance(x, list):
        return [abbilden(v) for v in x]
    if isinstance(x, str):
        for vz, vl in ABBILD.items():
            x = x.replace(vz, vl)
    return x

def form(status, roh, zweite=False):
    try:
        d = json.loads(roh)
        return status, normal(abbilden(d) if zweite else d)
    except ValueError:
        pass
    try:  # Text wie CSV (/erkunden/pivot): Zeile für Zeile vergleichen
        zeilen = roh.decode("utf-8").splitlines()
        return status, {"zeilen": abbilden(zeilen) if zweite else zeilen}
    except UnicodeDecodeError:
        return status, "sha256:" + hashlib.sha256(roh).hexdigest()

nr = 0
for zeile in sys.stdin:
    zeile = zeile.strip()
    if not zeile or zeile.startswith("#"):
        continue
    nr += 1
    teile = zeile.split(" ", 2)
    methode, pfad = teile[0], teile[1].replace("{tag}", tag).replace("{vortag}", vortag)
    koerper = teile[2].replace("{tag}", tag).replace("{vortag}", vortag) if len(teile) > 2 else ""
    pfad2, koerper2 = pfad, koerper
    if stoerung == "1" and nr % 3 == 0:
        pfad2, koerper2 = pfad.replace(tag, vortag), koerper.replace(tag, vortag)
    try:
        a = form(*hole(live, methode, pfad, koerper))
        b = form(*hole(zweit, methode, pfad2, koerper2), zweite=True)
    except Exception as e:
        print("anfragen\t%s %s\t-\t-\t-\tfehler: %s" % (methode, pfad, e))
        continue
    with open("%s/a-%02d.json" % (ordner, nr), "w") as f:
        json.dump({"anfrage": zeile, "live": {"status": a[0], "antwort": a[1]}, "zweit": {"status": b[0], "antwort": b[1]}}, f, ensure_ascii=False, indent=1)
    if a == b:
        print("anfragen\t%s %s\t-\t%d\t%d\tgleich" % (methode, pfad, a[0], b[0]))
        continue
    la, lb = blaetter(a[1]), blaetter(b[1])
    anders = sorted(k for k in set(la) | set(lb) if la.get(k) != lb.get(k))
    beispiel = ", ".join(anders[:3])
    print("anfragen\t%s %s\t%d Werte anders (%s)\t%d\t%d\tverschieden" % (methode, pfad, len(anders), beispiel, a[0], b[0]))
PY
)
  python3 -c "$programm" "$tag" "$LIVE_AUSKUNFT" "$ZWEIT_AUSKUNFT" "$ordner" "${VERGLEICH_STOERUNG:-0}" \
    < vergleich-anfragen.txt >> "$zusammenfassung"
}

roh() {
  local q args_l=() args_z=()
  for q in $ROH_QUELLEN; do
    args_l+=(-v "$QUELLE_DATEN/roh/$q:/daten/roh/$q:ro")
    args_z+=(-v "$ZWEIT_DATEN/daten/roh/$q:/daten/roh/$q:ro")
  done
  bericht() { docker run --rm --network none --read-only --cap-drop ALL --cpus 1 --memory 2g "$@" \
    -v "$ZWEIT_REPO/deploy/zweit/fahrtenschreiber.toml:/konfig/fahrtenschreiber.toml:ro" \
    -v "$QUELLE_DATEN/woerterbuecher:/daten/woerterbuecher:ro" \
    oepnv-zweit:aktuell rohbericht -konfig /konfig/fahrtenschreiber.toml -von "$tag" -bis "$tag" \
    | awk -F'|' 'NR>2 {gsub(/ /, "", $2); gsub(/ /, "", $5); gsub(/ /, "", $7); print $2 "\t" $5 "\t" $7}'; }
  # die NeTEx-Datei braucht beim Lesen rund 1,1 GiB; misslingt ein Bericht, steht das als Zeile da
  if ! { bericht "${args_l[@]}" | LC_ALL=C sort > "$ordner/r.live"; } || ! { bericht "${args_z[@]}" | LC_ALL=C sort > "$ordner/r.zweit"; }; then
    printf 'roh\trohbericht\t-\t-\t-\tfehler\n' >> "$zusammenfassung"
    return
  fi
  LC_ALL=C join -t $'\t' -a1 -a2 -e 0 -o '0,1.2,1.3,2.2,2.3' "$ordner/r.live" "$ordner/r.zweit" | awk -F'\t' 'BEGIN{OFS="\t"}
    { d = ($2 > 0) ? ($4 - $2) / $2 : 1; if (d < 0) d = -d
      print "roh", "Antworten (Fehler live " $3 ", zweit " $5 ")", $1, $2, $4, ((d <= 0.02 && $2 > 0) ? "gleich" : "verschieden") }' >> "$zusammenfassung"
}

versionen_zuordnen
for teil in $teile; do
  case $teil in tabellen|anfragen|roh) "$teil" ;; *) echo "Unbekannter Teil $teil (tabellen, anfragen, roh)." >&2; exit 2 ;; esac
done

echo "Vergleich $tag (UTC), laufender Stapel gegen zweiten Stapel ($(cut -c1-12 "$ZWEIT_WURZEL/stand" 2>/dev/null))"
printf '%-9s %7s %12s\n' Teil gleich verschieden
awk -F'\t' '{ n[$1]++; if ($6 == "gleich") g[$1]++ } END { for (t in n) printf "%-9s %7d %12d\n", t, g[t], n[t] - g[t] }' "$zusammenfassung" | sort
if awk -F'\t' '$6 != "gleich" { f = 1 } END { exit !f }' "$zusammenfassung"; then
  echo
  echo "Abweichungen (Teil, was, Quelle oder Hinweis, live, zweit):"
  awk -F'\t' 'BEGIN{OFS="  "} $6 != "gleich" { print $1, $2, $3, $4, $5 }' "$zusammenfassung"
  abweichung=1
fi
echo "Einzelheiten: $ordner"
exit $abweichung
