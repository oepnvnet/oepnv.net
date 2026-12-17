#!/usr/bin/env bash
# Misst, was der zweite Stapel den laufenden kostet: Antwortzeit der laufenden Auskunft, CPU und Speicher aller
# Container, freier Speicher der VM und Auslastung der Datenplatte.
#
#   bash messen.sh aufzeichnen <Datei> [<Sekunden>]   alle 10 s eine Zeile, bis Strg+C oder <Sekunden> vorbei sind
#   bash messen.sh auswerten <Datei> [<von> <bis>]      p50/p95/max der Antwortzeiten, Mittel der übrigen Werte
#                                                       (<von>, <bis>: UTC wie 2026-12-17T05:00:00)
#
# Spalten: zeit, health_ms, zahlen_ms (GET /start/zahlen am internen Port), frei_mib (MemAvailable), last1,
# platte_prozent (Anteil der Zeit, in der /daten beschäftigt war), cpu_live, cpu_zweit (Kerne, Summe der Container),
# mem_live_mib, mem_zweit_mib.
set -euo pipefail
: "${LIVE_AUSKUNFT:=127.0.0.1:8082}"
: "${PLATTE:=sdb}"

aufzeichnen() {
  local datei=$1 dauer=${2:-0} ende ms_h ms_z io0 io1 t0 t1 frei last stats
  ende=$(( $(date +%s) + dauer ))
  [ -s "$datei" ] || printf 'zeit\thealth_ms\tzahlen_ms\tfrei_mib\tlast1\tplatte_prozent\tcpu_live\tcpu_zweit\tmem_live_mib\tmem_zweit_mib\n' > "$datei"
  while [ "$dauer" = 0 ] || [ "$(date +%s)" -lt "$ende" ]; do
    io0=$(awk -v p="$PLATTE" '$3==p{print $13}' /proc/diskstats); t0=$(date +%s%N)
    ms_h=$(curl -s -o /dev/null -w '%{time_total}' --max-time 10 "http://$LIVE_AUSKUNFT/health" | awk '{printf "%.0f", $1*1000}')
    ms_z=$(curl -s -o /dev/null -w '%{time_total}' --max-time 10 -H 'Accept-Encoding: gzip' "http://$LIVE_AUSKUNFT/start/zahlen" | awk '{printf "%.0f", $1*1000}')
    stats=$(docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' | awk '
      function mib(s) { if (s ~ /GiB/) return s*1024; if (s ~ /MiB/) return s+0; if (s ~ /kB|KiB/) return s/1024; return 0 }
      { sub(/%/, "", $2); c=$2/100; m=mib($3)
        if ($1 ~ /^deploy-/) { cl+=c; ml+=m } else if ($1 ~ /^oepnv-zweit-/) { cz+=c; mz+=m } }
      END { printf "%.2f\t%.2f\t%.0f\t%.0f", cl, cz, ml, mz }')
    io1=$(awk -v p="$PLATTE" '$3==p{print $13}' /proc/diskstats); t1=$(date +%s%N)
    frei=$(awk '/MemAvailable/{printf "%.0f", $2/1024}' /proc/meminfo)
    last=$(cut -d' ' -f1 /proc/loadavg)
    printf '%s\t%s\t%s\t%s\t%s\t%.0f\t%s\n' "$(date -u +%FT%T)" "$ms_h" "$ms_z" "$frei" "$last" \
      "$(awk -v a="$io0" -v b="$io1" -v t="$(( (t1 - t0) / 1000000 ))" 'BEGIN{ if (t>0) print 100*(b-a)/t; else print 0 }')" "$stats" >> "$datei"
    sleep 10
  done
}

auswerten() {
  local datei=$1 von=${2:-0000} bis=${3:-9999}
  awk -F'\t' -v von="$von" -v bis="$bis" 'NR>1 && $1>=von && $1<=bis' "$datei" > "$datei.ausschnitt"
  local n; n=$(wc -l < "$datei.ausschnitt")
  [ "$n" -gt 0 ] || { echo "Keine Zeilen zwischen $von und $bis."; return 1; }
  for spalte in 2:health_ms 3:zahlen_ms; do
    sort -n -t$'\t' -k"${spalte%%:*}","${spalte%%:*}" "$datei.ausschnitt" | cut -f"${spalte%%:*}" \
      | awk -v name="${spalte#*:}" '{v[NR]=$1} END {printf "%-10s p50 %5d  p95 %5d  max %5d  (n=%d)\n", name, v[int(NR*0.5+0.5)], v[int(NR*0.95+0.5)], v[NR], NR}'
  done
  awk -F'\t' '{f+=$4; l+=$5; p+=$6; cl+=$7; cz+=$8; ml+=$9; mz+=$10; if (min=="" || $4<min) min=$4}
    END {printf "Mittel: frei %d MiB (min %d), Last %.2f, Platte %.0f %%, CPU live %.2f / zweit %.2f Kerne, Speicher live %d / zweit %d MiB\n",
      f/NR, min, l/NR, p/NR, cl/NR, cz/NR, ml/NR, mz/NR}' "$datei.ausschnitt"
  rm -f "$datei.ausschnitt"
}

case "${1:-}" in
  aufzeichnen) aufzeichnen "${2:?Datei fehlt}" "${3:-0}" ;;
  auswerten) auswerten "${2:?Datei fehlt}" "${3:-}" "${4:-}" ;;
  *) sed -n '2,12p' "$0"; exit 1 ;;
esac
