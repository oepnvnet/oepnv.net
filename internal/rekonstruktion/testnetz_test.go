package rekonstruktion

import (
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

var testTag = DatumAus(time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC))

func uhr(h, m int) int32 { return int32(h*3600 + m*60) }

// testPlan baut ein kleines Netz:
//
//	F1: A 8:00 → B1 8:10 → C 8:30          (Linie L1)
//	F2: B2 8:15 → D 8:40                    (Linie L2, B1 und B2 gehören zur Station B)
//	F3: B1 8:11 → D 8:50                    (Linie L3, zu knapp für den Umstieg am selben Halt)
//	F4: E 8:16 → D 8:35                     (Linie L4, E liegt rund 205 m von B1)
//	F5: A 8:05 → C 8:20                     (Linie L5)
//	F6: E 8:30 → D 8:55                     (Linie L6)
//	F7: C 8:35 → B2 8:45                    (Linie L7)
func testPlan(t *testing.T) *Fahrplan {
	t.Helper()
	zone, _ := time.LoadLocation("Europe/Berlin")
	p := &Fahrplan{Quelle: "delfi_gtfs", Version: "test", Zone: zone}
	p.Halte = []Halt{
		{ID: "A", Name: "Anfang", Lat: 52.0, Lon: 13.0, Station: -1},
		{ID: "B1", Name: "Bahnhof Gleis 1", Lat: 52.1, Lon: 13.0, Station: 5},
		{ID: "B2", Name: "Bahnhof Gleis 2", Lat: 52.1001, Lon: 13.0, Station: 5},
		{ID: "C", Name: "Christusplatz", Lat: 52.2, Lon: 13.0, Station: -1},
		{ID: "D", Name: "Dorf", Lat: 52.3, Lon: 13.0, Station: -1},
		{ID: "B", Name: "Bahnhof", Lat: 52.1, Lon: 13.0, Station: -1},
		{ID: "E", Name: "Ecke", Lat: 52.1, Lon: 13.003, Station: -1},
	}
	p.Linien = []Linie{{ID: "L1", Name: "RE1", Typ: 2}, {ID: "L2", Name: "RB2", Typ: 2}, {ID: "L3", Name: "S3", Typ: 109}, {ID: "L4", Name: "Bus 4", Typ: 3}, {ID: "L5", Name: "RE5", Typ: 2}, {ID: "L6", Name: "Bus 6", Typ: 3}, {ID: "L7", Name: "RB7", Typ: 2}}
	p.Kalender = []Kalender{{ID: "immer", Tage: 0x7f, Von: testTag - 30, Bis: testTag + 30}}
	fahrt := func(id string, linie int32, halte []int32, zeiten ...int32) {
		seq := make([]uint32, len(halte))
		for i := range seq {
			seq[i] = uint32(i + 1)
		}
		p.FuegeFahrt(Fahrt{ID: id, Linie: linie, Ziel: p.Halte[halte[len(halte)-1]].Name, Kalender: 0}, halte, seq, zeiten, zeiten)
	}
	fahrt("F1", 0, []int32{0, 1, 3}, uhr(8, 0), uhr(8, 10), uhr(8, 30))
	fahrt("F2", 1, []int32{2, 4}, uhr(8, 15), uhr(8, 40))
	fahrt("F3", 2, []int32{1, 4}, uhr(8, 11), uhr(8, 50))
	fahrt("F4", 3, []int32{6, 4}, uhr(8, 16), uhr(8, 35))
	fahrt("F5", 4, []int32{0, 3}, uhr(8, 5), uhr(8, 20))
	fahrt("F6", 5, []int32{6, 4}, uhr(8, 30), uhr(8, 55))
	fahrt("F7", 6, []int32{3, 2}, uhr(8, 35), uhr(8, 45))
	hashes := make([]uint64, len(p.Fahrten))
	for i := range hashes {
		hashes[i] = uint64(1000 + i)
	}
	p.Indexe(hashes)
	return p
}

// zeit liefert den Unix-Zeitpunkt einer Uhrzeit am Testtag.
func zeit(p *Fahrplan, h, m int) int64 { return testTag.Basis(p.Zone) + int64(uhr(h, m)) }

func testEinstellungen() einstellungen.Auskunft { return einstellungen.Vorgaben().Auskunft }
