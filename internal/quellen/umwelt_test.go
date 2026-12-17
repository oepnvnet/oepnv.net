package quellen

import (
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

func TestZeitreiheHoltJedenZeitpunktEinmal(t *testing.T) {
	e := einstellungen.Vorgaben().Quellen["dwd_radolan"]
	basis := "https://opendata.dwd.de/climate_environment/CDC/grids_germany/hourly/radolan/recent/bin/raa01-rw_10000-"
	h := &erfolgsHoler{erfolgreich: map[string]bool{basis + "2612170700-dwd---bin.gz": true}}
	q, err := Baue("dwd_radolan", e, h)
	if err != nil {
		t.Fatal(err)
	}
	// 17.12.2026 08:39: die Datei für 08:00 ist erst 40 Minuten nach der Stunde da; 07:00 kam schon
	a, err := q.Anfragen(ctx, time.Date(2026, 12, 17, 8, 39, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 22 || a[0].URL != basis+"2612160900-dwd---bin.gz" || a[21].URL != basis+"2612170600-dwd---bin.gz" {
		t.Fatalf("%d Abrufe von %s bis %s, erwartet 22 von 16.12. 09:00 bis 17.12. 06:00 ohne 07:00", len(a), a[0].URL, a[len(a)-1].URL)
	}
	n, err := q.(Nachtrag).NachtragAnfragen(ctx, time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 17, 8, 39, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 48 || n[0].URL != basis+"2610060000-dwd---bin.gz" || n[47].URL != basis+"2610072300-dwd---bin.gz" {
		t.Fatalf("Nachtrag: %d Abrufe, %s … %s", len(n), n[0].URL, n[len(n)-1].URL)
	}
	if u := ZeitAdresse("x/{JJJJ}/m_{JJJJ}{MM}{TT}", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)); u != "x/2026/m_20260102" {
		t.Fatal(u)
	}
}

func TestPegelonlineErstabrufNurFuerNeuePegel(t *testing.T) {
	e := einstellungen.Vorgaben().Quellen["pegelonline"]
	uebersicht := `[{"uuid":"a-1","timeseries":[{"shortname":"W"},{"shortname":"Q"}]},{"uuid":"b-2","timeseries":[{"shortname":"W"},{"shortname":"WT"}]}]`
	h := &erfolgsHoler{testHoler: testHoler{antworten: map[string]abruf.Ergebnis{e.IndexURL: {Status: 200, Inhalt: []byte(uebersicht)}}},
		erfolgreich: map[string]bool{e.BasisURL + "stations/a-1/W/measurements.json": true}}
	q, err := Baue("pegelonline", e, h)
	if err != nil {
		t.Fatal(err)
	}
	a, err := q.Anfragen(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, x := range a {
		urls = append(urls, strings.TrimPrefix(x.URL, e.BasisURL))
	}
	erwartet := "stations.json?includeTimeseries=true stations/a-1/W/measurements.json?start=P2D stations/a-1/Q/measurements.json?start=P31D stations/b-2/W/measurements.json?start=P31D"
	if strings.Join(urls, " ") != erwartet {
		t.Fatalf("Abrufe\n%s\nerwartet\n%s", strings.Join(urls, " "), erwartet)
	}
	if a[1].Strom != e.BasisURL+"stations/a-1/W/measurements.json" {
		t.Fatalf("Strom mit Zeitraum: %s", a[1].Strom)
	}
}

func TestVorlageFesteAdresseEinmalJeTakt(t *testing.T) {
	e := einstellungen.Vorgaben().Quellen["dwd_zehn_tu"]
	index := `<a href="10minutenwerte_TU_00044_now.zip">x</a> <a href="10minutenwerte_TU_00073_now.zip">y</a>`
	h := &testHoler{antworten: map[string]abruf.Ergebnis{e.IndexURL: {Status: 200, Inhalt: []byte(index)}}}
	q, err := Baue("dwd_zehn_tu", e, h)
	if err != nil {
		t.Fatal(err)
	}
	a, err := q.Anfragen(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 3 || !strings.HasSuffix(a[0].URL, "zehn_now_tu_Beschreibung_Stationen.txt") || !strings.HasSuffix(a[2].URL, "10minutenwerte_TU_00073_now.zip") {
		t.Fatalf("Abrufe: %v", a)
	}
	h.antworten[e.NachtragIndexURL] = abruf.Ergebnis{Status: 200, Inhalt: []byte(strings.ReplaceAll(index, "_now", "_akt"))}
	n, err := q.(Nachtrag).NachtragAnfragen(ctx, time.Time{}, time.Time{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 3 || !strings.HasSuffix(n[1].URL, "/recent/10minutenwerte_TU_00044_akt.zip") || !strings.HasSuffix(n[0].URL, "/recent/zehn_min_tu_Beschreibung_Stationen.txt") {
		t.Fatalf("Nachtrag: %v", n)
	}
}

func TestSMARDLetzteZweiWochenUndNachtrag(t *testing.T) {
	e := einstellungen.Vorgaben().Quellen["smard"]
	e.Zeitreihen = []string{"410"}
	// Wochen ab Montag 00:00 Ortszeit: 23.11., 30.11., 7.12., 14.12.2026
	index := `{"timestamps":[1795388400000,1795993200000,1796598000000,1797202800000]}`
	h := &testHoler{antworten: map[string]abruf.Ergebnis{e.BasisURL + "410/DE/index_hour.json": {Status: 200, Inhalt: []byte(index)}}}
	q, err := Baue("smard", e, h)
	if err != nil {
		t.Fatal(err)
	}
	a, err := q.Anfragen(ctx, time.Now())
	if err != nil || len(a) != 2 || !strings.HasSuffix(a[1].URL, "/410/DE/410_DE_hour_1797202800000.json") {
		t.Fatalf("Takt: %v %v", a, err)
	}
	n, err := q.(Nachtrag).NachtragAnfragen(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), time.Now())
	if err != nil || len(n) != 3 || !strings.HasSuffix(n[0].URL, "_1795993200000.json") {
		t.Fatalf("Nachtrag ab 1.12.: %v %v", n, err)
	}
}
