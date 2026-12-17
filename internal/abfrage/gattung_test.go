package abfrage

import (
	"strings"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/gattung"
)

var vorgabeGattungen, _ = gattung.Lies(einstellungen.Vorgaben().Auskunft.Gattungen)

func TestGattungAusEinstellungen(t *testing.T) {
	g, err := gattung.Lies([]string{"Schnell|Fern|2|^X", "Langsam|Nah||"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := LadeVerzeichnis(einstellungen.Vorgaben().Editor, g)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := v.Dimension("gattung")
	if !ok || !strings.Contains(d.Ausdruck, "'Schnell'") || strings.Join(d.Stufen, ",") != "Schnell,Langsam,"+gattung.OhneZuordnung {
		t.Fatalf("Gattung: %+v", d)
	}
	b, ok := v.Dimension("bereich")
	if !ok || strings.Join(b.Stufen, ",") != "Fern,Nah,"+gattung.OhneZuordnung {
		t.Fatalf("Bereich: %+v", b)
	}
	gebaut, err := v.Baue(Frage{Kennzahl: "puenktlichkeit", Dimensionen: []string{"bereich", "gattung"}, Von: "2026-10-06", Bis: "2026-10-06"}, einstellungen.Vorgaben().Editor, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC))
	if err != nil || !strings.Contains(gebaut.SQL, "match(linie, '^X')") {
		t.Fatalf("SQL: %v %v", err, gebaut)
	}
}
