package quellen

import (
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

const gbfsKatalog = `Country Code,Name,Location,System ID,URL,Auto-Discovery URL,Supported Versions,Authentication Info URL,Authentication Type,Authentication Parameter Name
DE,Rad A,Berlin,a,https://a.test/,https://a.test/gbfs.json,2.3,,,
DE,Rad B,Hamburg,b,https://b.test/,https://b.test/gbfs,3.0,,,
DE,Geschlossen,Hamburg,c,https://c.test/,https://c.test/gbfs,2.3,https://c.test/auth,2,DB-Api-Key
AT,Rad Wien,Wien,w,https://w.test/,https://w.test/gbfs.json,2.3,,,
DE,Tot,Bonn,t,https://t.test/,https://t.test/gbfs.json,2.3,,,
`

const gbfsV2 = `{"last_updated":1,"ttl":60,"data":{"de":{"feeds":[
 {"name":"system_information","url":"https://a.test/system_information.json"},
 {"name":"station_status","url":"https://a.test/station_status.json"},
 {"name":"free_bike_status","url":"https://a.test/free_bike_status.json"},
 {"name":"gbfs_versions","url":"https://a.test/gbfs_versions.json"}]},
 "en":{"feeds":[{"name":"system_information","url":"https://a.test/en/system_information.json"}]}}}`

const gbfsV3 = `{"last_updated":"2026-10-06T00:00:00Z","ttl":60,"version":"3.0","data":{"feeds":[
 {"name":"gbfs","url":"https://b.test/gbfs"},
 {"name":"vehicle_status","url":"https://b.test/vehicle_status"},
 {"name":"vehicle_types","url":"https://b.test/vehicle_types"}]}}`

func gbfsEinst() einstellungen.Quelle {
	q := einstellungen.Vorgaben().Quellen["gbfs_de"]
	q.IndexURL = "https://katalog.test/systems.csv"
	return q
}

func gbfsHoler() *versuchsHoler {
	return &versuchsHoler{
		testHoler: testHoler{antworten: map[string]abruf.Ergebnis{
			"https://katalog.test/systems.csv": {Status: 200, Inhalt: []byte(gbfsKatalog)},
			"https://a.test/gbfs.json":         {Status: 200, Inhalt: []byte(gbfsV2)},
			"https://b.test/gbfs":              {Status: 200, Inhalt: []byte(gbfsV3)},
		}},
		versuch: map[string]time.Time{},
	}
}

func urlsVon(a []abruf.Anfrage) string {
	var s []string
	for _, x := range a {
		s = append(s, x.URL)
	}
	return strings.Join(s, " ")
}

func TestGBFSErsterTaktMitStammdaten(t *testing.T) {
	h := gbfsHoler()
	q, err := NeuGBFS(gbfsEinst(), h)
	if err != nil {
		t.Fatal(err)
	}
	a, err := q.Anfragen(ctx, time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	want := "https://a.test/free_bike_status.json https://a.test/station_status.json https://a.test/system_information.json https://b.test/vehicle_status https://b.test/vehicle_types"
	if got := urlsVon(a); got != want {
		t.Fatalf("Anfragen:\n%s\nerwartet:\n%s", got, want)
	}
	if strings.Contains(strings.Join(h.aufrufe, " "), "c.test") || strings.Contains(strings.Join(h.aufrufe, " "), "w.test") {
		t.Fatalf("Systeme mit Anmeldung oder aus anderen Ländern dürfen nicht abgerufen werden: %v", h.aufrufe)
	}
}

func TestGBFSStammdatenNurNachAbstand(t *testing.T) {
	h := gbfsHoler()
	jetzt := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	h.versuch["https://a.test/system_information.json"] = jetzt.Add(-time.Hour)
	h.versuch["https://b.test/vehicle_types"] = jetzt.Add(-25 * time.Hour)
	q, _ := NeuGBFS(gbfsEinst(), h)
	a, _ := q.Anfragen(ctx, jetzt)
	got := urlsVon(a)
	if strings.Contains(got, "system_information") || !strings.Contains(got, "vehicle_types") || !strings.Contains(got, "station_status") {
		t.Fatalf("Stammdaten nach 24h-Abstand erwartet, bekam %s", got)
	}
}

func TestGBFSLaenderfilter(t *testing.T) {
	h := gbfsHoler()
	h.antworten["https://w.test/gbfs.json"] = abruf.Ergebnis{Status: 200, Inhalt: []byte(strings.ReplaceAll(gbfsV2, "a.test", "w.test"))}
	e := gbfsEinst()
	e.GBFSLaender = []string{"AT"}
	q, _ := NeuGBFS(e, h)
	a, err := q.Anfragen(ctx, time.Now())
	if err != nil || !strings.Contains(urlsVon(a), "w.test") || strings.Contains(urlsVon(a), "a.test") {
		t.Fatalf("Länderfilter AT: %s, %v", urlsVon(a), err)
	}
}
