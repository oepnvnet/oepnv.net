package abfrage

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// Die Auswertung der Nutzung: ein Wert je Tag (auch ohne Zahlen), Ranglisten mit Mindestzahl an Besuchern und Grenze
// aus den Einstellungen, Suchtreffer je Dimension geschnitten.
func TestNutzung(t *testing.T) {
	e := einstellungen.Vorgaben().Editor
	d, l := anlagenDienst(t, e,
		regel{"GROUP BY tag, art", [][]any{
			{"2026-10-07", "besucher", uint64(5), uint64(5)},
			{"2026-10-08", "besucher", uint64(3), uint64(3)},
			{"2026-10-08", "aufruf", uint64(9), uint64(0)},
			{"2026-09-30", "besucher", uint64(99), uint64(99)}, // vor dem Zeitraum
		}},
		regel{"AND art != 'suche'", [][]any{
			{"reise", "Köln Hbf → Bonn Hbf", uint64(12), uint64(7)},
			{"reise", "Essen Hbf → Dortmund Hbf", uint64(6), uint64(5)},
			{"herkunft", "example.org", uint64(4), uint64(4)},
		}},
		regel{"art IN (@verteilt)", [][]any{
			{"stunde", "08", uint64(3), uint64(3)},
			{"stunde", "09", uint64(7), uint64(6)},
			{"antwort", "/muster/zahlen|bis 1 s", uint64(40), uint64(0)},
		}},
		regel{"AND art = 'suche'", [][]any{
			{"bahnhof|Köln Hbf", uint64(10), uint64(7)},
			{"bahnhof|Bonn Hbf", uint64(9), uint64(6)},
			{"bahnhof|Essen Hbf", uint64(8), uint64(5)}, // dritter Bahnhof: über der Grenze
			{"gemeinde|Hamburg", uint64(5), uint64(4)},
			{"ohne Trenner", uint64(5), uint64(4)},
		}},
	)
	d.MitStatistik(einstellungen.Statistik{Aktiv: true, Tage: 3, Top: 2, MinBesucher: 4, Verteilungen: []string{"stunde", "antwort"}})
	n, err := d.Nutzung(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(n.Tage) != "[2026-10-06 2026-10-07 2026-10-08]" || n.Von != "2026-10-06" || n.Bis != "2026-10-08" || !n.Aktiv || n.MinBesuch != 4 {
		t.Fatalf("Zeitraum: %+v", n)
	}
	if fmt.Sprint(n.Anzahl["besucher"]) != "[0 5 3]" || fmt.Sprint(n.Besucher["besucher"]) != "[0 5 3]" || fmt.Sprint(n.Anzahl["aufruf"]) != "[0 0 9]" {
		t.Fatalf("Reihen: %v %v", n.Anzahl, n.Besucher)
	}
	if len(n.Listen["reise"]) != 2 || n.Listen["reise"][0].Name != "Köln Hbf → Bonn Hbf" || n.Listen["reise"][0].Besucher != 7 || n.Listen["herkunft"][0].Anzahl != 4 {
		t.Fatalf("Listen: %v", n.Listen)
	}
	if len(n.Suchen["bahnhof"]) != 2 || n.Suchen["bahnhof"][1].Name != "Bonn Hbf" || len(n.Suchen["gemeinde"]) != 1 || len(n.Suchen) != 2 {
		t.Fatalf("Suchen: %v", n.Suchen)
	}
	sql, par := strings.Join(l.sqls, "\n"), fmt.Sprint(l.par)
	for _, teil := range []string{"@ab", "@min", "LIMIT @top BY art"} {
		if !strings.Contains(sql, teil) {
			t.Fatalf("SQL ohne %q:\n%s", teil, sql)
		}
	}
	for _, teil := range []string{"{min 4}", "{top 2}", "{ab 2026-10-06}"} {
		if !strings.Contains(par, teil) {
			t.Fatalf("Parameter ohne %s: %s", teil, par)
		}
	}
}
