package datenbank

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// TestAbfrageNamenFest prüft im ganzen Code: Benenne steht nur in einer Paketvariablen und bekommt einen festen
// Text. Ein Name aus einer Eingabe oder ein Aufruf in einer Funktion ließe die Zahl der Reihen wachsen.
func TestAbfrageNamenFest(t *testing.T) {
	wurzel := filepath.Join("..", "..")
	fset := token.NewFileSet()
	namen := map[string]string{}
	aufrufe := 0
	err := filepath.WalkDir(wurzel, func(pfad string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) && pfad != wurzel {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(pfad, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, pfad, nil, 0)
		if err != nil {
			return err
		}
		erlaubt := map[*ast.CallExpr]bool{}
		for _, decl := range f.Decls {
			g, ok := decl.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, spec := range g.Specs {
				for _, w := range spec.(*ast.ValueSpec).Values {
					if c, ok := w.(*ast.CallExpr); ok && istBenenne(c) {
						erlaubt[c] = true
					}
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || !istBenenne(c) {
				return true
			}
			aufrufe++
			ort := fset.Position(c.Pos()).String()
			if !erlaubt[c] {
				t.Errorf("%s: Benenne nur als Wert einer Paketvariablen aufrufen", ort)
			}
			lit, ok := c.Args[0].(*ast.BasicLit)
			if len(c.Args) != 1 || !ok || lit.Kind != token.STRING {
				t.Errorf("%s: Benenne braucht einen festen Text als Namen", ort)
				return true
			}
			name, _ := strconv.Unquote(lit.Value)
			if vorher, ok := namen[name]; ok && !strings.HasSuffix(pfad, "_test.go") {
				t.Errorf("%s: Name %q ist schon in %s vergeben", ort, name, vorher)
			}
			namen[name] = ort
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if aufrufe < 50 {
		t.Fatalf("nur %d Aufrufe von Benenne gefunden; sucht der Test im richtigen Ordner?", aufrufe)
	}
}

func istBenenne(c *ast.CallExpr) bool {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name == "Benenne"
	case *ast.SelectorExpr:
		return f.Sel.Name == "Benenne"
	}
	return false
}

func TestBenenneLehntUngueltigesAb(t *testing.T) {
	benenne := Benenne // hier bewusst in einer Funktion, am Prüfer der Namen vorbei
	for _, name := range []string{"", "Gross", "mit-strich", "1zahl", "test_doppelt"} {
		func() {
			if name == "test_doppelt" {
				benenne(name)
			}
			defer func() {
				if recover() == nil {
					t.Errorf("Benenne(%q) hätte das Programm anhalten müssen", name)
				}
			}()
			benenne(name)
		}()
	}
}

// falscheVerbindung spielt ClickHouse: Query liefert die Zeilen oder den Fehler, alles andere fehlt.
type falscheVerbindung struct {
	driver.Conn
	fehler  error
	gefragt int
}

func (f *falscheVerbindung) Query(context.Context, string, ...any) (driver.Rows, error) {
	f.gefragt++
	if f.fehler != nil {
		return nil, f.fehler
	}
	return &falscheZeilen{n: 2}, nil
}

func (f *falscheVerbindung) Exec(context.Context, string, ...any) error {
	f.gefragt++
	return f.fehler
}

type falscheZeilen struct {
	driver.Rows
	n int
}

func (z *falscheZeilen) Next() bool   { z.n--; return z.n >= 0 }
func (z *falscheZeilen) Close() error { return nil }
func (z *falscheZeilen) Err() error   { return nil }

var (
	abfrageTestGut     = Benenne("test_gut")
	abfrageTestFehler  = Benenne("test_fehler")
	abfrageTestAbbruch = Benenne("test_abbruch")
)

func TestVerbindungZaehltJeName(t *testing.T) {
	ctx := context.Background()
	roh := &falscheVerbindung{}
	v := verbindung{roh}

	if _, err := v.Query(ctx, nil, "SELECT 1"); !errors.Is(err, errOhneName) {
		t.Fatalf("Abfrage ohne Namen: Fehler %v, erwartet errOhneName", err)
	}
	if err := v.Exec(ctx, nil, "SELECT 1"); !errors.Is(err, errOhneName) {
		t.Fatalf("Anweisung ohne Namen: Fehler %v, erwartet errOhneName", err)
	}
	if err := v.QueryRow(ctx, nil, "SELECT 1").Scan(); !errors.Is(err, errOhneName) {
		t.Fatalf("Zeile ohne Namen: Fehler %v, erwartet errOhneName", err)
	}
	if roh.gefragt != 0 {
		t.Fatalf("Anweisungen ohne Namen erreichten ClickHouse (%d)", roh.gefragt)
	}

	rows, err := v.Query(ctx, abfrageTestGut, "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
	}
	rows.Close()
	if got := histogrammAnzahl(t, "test_gut"); got != 1 {
		t.Fatalf("Dauer von test_gut %d-mal gezählt, erwartet einmal (Next am Ende und Close zählen zusammen einmal)", got)
	}

	roh.fehler = errors.New("Code: 60. Table does not exist")
	v.Query(ctx, abfrageTestFehler, "SELECT 1")
	if got := zaehlerWert(t, metrikAbfrageFehler.WithLabelValues("test_fehler")); got != 1 {
		t.Fatalf("Fehler von test_fehler: %v, erwartet 1", got)
	}
	roh.fehler = context.Canceled
	v.Exec(ctx, abfrageTestAbbruch, "SELECT 1")
	if got := zaehlerWert(t, metrikAbfrageFehler.WithLabelValues("test_abbruch")); got != 0 {
		t.Fatalf("Abbruch durch den Aufrufer als Fehler gezählt: %v", got)
	}
}

func histogrammAnzahl(t *testing.T, name string) uint64 {
	t.Helper()
	reg := prometheus.NewRegistry()
	reg.MustRegister(metrikAbfrageDauer)
	fam, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fam {
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "abfrage" && l.GetValue() == name {
					return m.GetHistogram().GetSampleCount()
				}
			}
		}
	}
	return 0
}

func zaehlerWert(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	if err := c.Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}
