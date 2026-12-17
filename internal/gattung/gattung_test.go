package gattung_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/gattung"
)

func TestVorgaben(t *testing.T) {
	r, err := gattung.Lies(einstellungen.Vorgaben().Auskunft.Gattungen)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct {
		linie       string
		typ         int
		gattung, wo string
	}{
		{"ICE 25", 2, "ICE", "Fernverkehr"},
		{"IC87", 2, "IC", "Fernverkehr"},
		{"ICE", 101, "ICE", "Fernverkehr"},
		{"EC 7", 2, "EC", "Fernverkehr"},
		{"RJX 61", 102, "Railjet", "Fernverkehr"},
		{"12", 101, "Fernzug sonstige", "Fernverkehr"},
		{"RE50", 2, "RE", "Nahverkehr"},
		{"MEX 12", 106, "RE", "Nahverkehr"},
		{"RB43a", 2, "RB", "Nahverkehr"},
		{"S9", 2, "S-Bahn", "Nahverkehr"},
		{"S 1", 109, "S-Bahn", "Nahverkehr"},
		{"SAB", 2, "Regionalzug sonstige", "Nahverkehr"},
		{"U3", 400, "U-Bahn", "Nahverkehr"},
		{"M10", 900, "Straßenbahn", "Nahverkehr"},
		{"N184", 201, "Fernbus", "Fernverkehr"},
		{"100", 3, "Bus", "Nahverkehr"},
		{"F21", 1000, "Fähre", "Nahverkehr"},
		{"X", 1700, "Seilbahn und Sonstige", "Nahverkehr"},
		{"X", 99, gattung.OhneZuordnung, gattung.OhneZuordnung},
	} {
		if g, b := r.Bestimme(f.linie, f.typ); g != f.gattung || b != f.wo {
			t.Errorf("%s (%d): %s/%s, erwartet %s/%s", f.linie, f.typ, g, b, f.gattung, f.wo)
		}
	}
	if g := r.Gattungen(); g[0] != "ICE" || g[len(g)-1] != gattung.OhneZuordnung || len(slices.Compact(slices.Clone(g))) != len(g) {
		t.Fatalf("Gattungen: %v", g)
	}
	if b := r.Bereiche(); !slices.Equal(b, []string{"Fernverkehr", "Nahverkehr", gattung.OhneZuordnung}) {
		t.Fatalf("Bereiche: %v", b)
	}
}

func TestEigeneRegelnUndSQL(t *testing.T) {
	r, err := gattung.Lies([]string{"Zug's|Schiene|2,100-117|^(A|B)$", "Alles|Rest||"})
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := r.Bestimme("A", 105); g != "Zug's" {
		t.Fatalf("Bereich der Verkehrsart: %s", g)
	}
	if g, _ := r.Bestimme("C", 2); g != "Alles" {
		t.Fatalf("Auffangregel: %s", g)
	}
	sql := r.SQLGattung("linie", "route_type")
	want := `multiIf((route_type = 2 OR route_type BETWEEN 100 AND 117) AND match(linie, '^(A|B)$'), 'Zug\'s', 1, 'Alles', 'ohne Zuordnung')`
	if sql != want {
		t.Fatalf("SQL:\n%s\nerwartet\n%s", sql, want)
	}
	if !strings.Contains(r.SQLBereich("l", "t"), "'Schiene'") {
		t.Fatal("Bereich fehlt im SQL")
	}
	if s := (gattung.Regeln{}).SQLGattung("l", "t"); s != "'ohne Zuordnung'" {
		t.Fatalf("leere Regeln: %s", s)
	}
}

func TestFehler(t *testing.T) {
	for _, e := range []string{"ICE|Fern", "|Fern||", "X|Y|a||", "X|Y|5-3|", "X|Y||(", "X|Y|-1|"} {
		if _, err := gattung.Lies([]string{e}); err == nil {
			t.Errorf("%q soll abgelehnt werden", e)
		}
	}
}
