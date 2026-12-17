package datenbank

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/prometheus/client_golang/prometheus"
)

// Jede Stelle im Code, die ClickHouse fragt, hat einen eigenen, festen Namen. Er ist die Bezeichnung
// abfrage in den Metriken: Dauer, Fehler und gelesene Zeilen je Name. Die Namen entstehen mit Benenne
// in einer Paketvariablen und nie aus Eingaben, damit die Zahl der Reihen fest bleibt.
// abfrage_namen_test.go prüft das für den ganzen Code.

// Abfrage ist der Name einer Stelle, die ClickHouse fragt. Ohne Abfrage nimmt die Verbindung keine
// Anweisung an.
type Abfrage struct {
	name string

	einmal      sync.Once
	dauer       prometheus.Observer
	fehler      prometheus.Counter
	zeilen      prometheus.Counter
	bytes       prometheus.Counter
	fortschritt func(*clickhouse.Progress)
}

// Name liefert den Namen, wie er in den Metriken steht.
func (a *Abfrage) Name() string { return a.name }

// aufgeloest legt die Reihen der Abfrage beim ersten Gebrauch an; danach kostet ein Aufruf eine atomare Ladung.
func (a *Abfrage) aufgeloest() *Abfrage {
	a.einmal.Do(func() {
		a.dauer = metrikAbfrageDauer.WithLabelValues(a.name)
		a.fehler = metrikAbfrageFehler.WithLabelValues(a.name)
		a.zeilen = metrikZeilenGelesen.WithLabelValues(a.name)
		a.bytes = metrikBytesGelesen.WithLabelValues(a.name)
		a.fortschritt = func(p *clickhouse.Progress) {
			a.zeilen.Add(float64(p.Rows))
			a.bytes.Add(float64(p.Bytes))
		}
	})
	return a
}

var (
	gueltigerAbfrageName = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)

	abfragenMu sync.Mutex
	abfragen   = map[string]*Abfrage{}
)

// Benenne legt den Namen einer Abfragestelle fest. Nur in einer Paketvariablen mit einem festen Text aufrufen,
// etwa var abfrageLinien = datenbank.Benenne("linien"). Ein Name gilt einmal im Programm; ein doppelter oder
// ungültiger Name hält das Programm beim Start an.
func Benenne(name string) *Abfrage {
	if !gueltigerAbfrageName.MatchString(name) {
		panic(fmt.Sprintf("datenbank.Benenne(%q): Name aus 2 bis 48 Kleinbuchstaben, Ziffern und _ wählen, beginnend mit einem Buchstaben", name))
	}
	abfragenMu.Lock()
	defer abfragenMu.Unlock()
	if _, ok := abfragen[name]; ok {
		panic(fmt.Sprintf("datenbank.Benenne(%q): Name ist schon vergeben; jede Abfragestelle braucht einen eigenen", name))
	}
	a := &Abfrage{name: name}
	abfragen[name] = a
	return a
}

// AbfrageNamen liefert alle vergebenen Namen, sortiert (Dokumentation, Tests).
func AbfrageNamen() []string {
	abfragenMu.Lock()
	defer abfragenMu.Unlock()
	n := make([]string, 0, len(abfragen))
	for k := range abfragen {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// Grenzen der Histogramme: Lesende Abfragen brauchen im Mittel 5 ms, 95 % unter 44 ms, Ausreißer bis 13 s
// (Messung vom 17.12.2026). Einfügen in Bündeln dauert länger.
var (
	abfrageGrenzen   = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 1, 5, 30}
	einfuegenGrenzen = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 10, 30}
)

var (
	metrikAbfrageDauer = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "fahrtenschreiber_clickhouse_abfrage_sekunden",
		Help: "Dauer einer Abfrage an ClickHouse bis zum Schließen ihrer Zeilen, je Abfragestelle", Buckets: abfrageGrenzen}, []string{"abfrage"})
	metrikAbfrageFehler = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_clickhouse_abfrage_fehler_gesamt",
		Help: "Fehlgeschlagene Abfragen an ClickHouse je Abfragestelle (ohne vom Aufrufer abgebrochene)"}, []string{"abfrage"})
	metrikZeilenGelesen = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_clickhouse_zeilen_gelesen_gesamt",
		Help: "Von ClickHouse gelesene Zeilen je Abfragestelle, wie der Server sie im Fortschritt meldet"}, []string{"abfrage"})
	metrikBytesGelesen = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_clickhouse_bytes_gelesen_gesamt",
		Help: "Von ClickHouse gelesene Bytes (unkomprimiert) je Abfragestelle, wie der Server sie im Fortschritt meldet"}, []string{"abfrage"})
	metrikEinfuegenDauer = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "fahrtenschreiber_clickhouse_einfuegen_sekunden",
		Help: "Dauer eines Bündels INSERT je Tabelle", Buckets: einfuegenGrenzen}, []string{"tabelle"})
	metrikEinfuegenZeilen = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_clickhouse_einfuegen_zeilen_gesamt",
		Help: "Nach ClickHouse geschriebene Zeilen je Tabelle"}, []string{"tabelle"})
)

// RegistriereMetriken meldet die Metriken des ClickHouse-Zugriffs bei r an (einmal je Registry).
func RegistriereMetriken(r prometheus.Registerer) {
	r.MustRegister(metrikAbfrageDauer, metrikAbfrageFehler, metrikZeilenGelesen, metrikBytesGelesen, metrikEinfuegenDauer, metrikEinfuegenZeilen)
}

// einfuegen hält die Reihen je Tabelle, angelegt beim ersten Schreiben in die Tabelle.
type einfuegen struct {
	dauer  prometheus.Observer
	zeilen prometheus.Counter
}

var einfuegenJe sync.Map // Tabelle → *einfuegen; nur Tabellen aus Spalten

func einfuegenFuer(tabelle string) *einfuegen {
	if m, ok := einfuegenJe.Load(tabelle); ok {
		return m.(*einfuegen)
	}
	m, _ := einfuegenJe.LoadOrStore(tabelle, &einfuegen{metrikEinfuegenDauer.WithLabelValues(tabelle), metrikEinfuegenZeilen.WithLabelValues(tabelle)})
	return m.(*einfuegen)
}

// errOhneName: eine Anweisung ohne Abfrage-Namen.
var errOhneName = errors.New("Abfrage an ClickHouse ohne Namen. Die Stelle braucht eine Paketvariable mit datenbank.Benenne(\"…\")")

// zaehltAlsFehler: Abbrüche durch den Aufrufer (Anfrage beendet) sind kein Fehler der Abfrage.
func zaehltAlsFehler(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled)
}

// verbindung ist die einzige Tür zu ClickHouse: Jede Anweisung trägt einen Abfrage-Namen und landet in den
// Metriken. Die Methoden spiegeln driver.Conn.
type verbindung struct {
	roh driver.Conn
}

func mitFortschritt(ctx context.Context, a *Abfrage) context.Context {
	return clickhouse.Context(ctx, clickhouse.WithProgress(a.fortschritt))
}

// Query startet eine Abfrage; Dauer und Fehler zählen beim Schließen der Zeilen.
func (v verbindung) Query(ctx context.Context, a *Abfrage, sql string, werte ...any) (driver.Rows, error) {
	if a == nil {
		return nil, errOhneName
	}
	a.aufgeloest()
	beginn := time.Now()
	r, err := v.roh.Query(mitFortschritt(ctx, a), sql, werte...)
	if err != nil {
		a.dauer.Observe(time.Since(beginn).Seconds())
		if zaehltAlsFehler(err) {
			a.fehler.Inc()
		}
		return nil, err
	}
	return &zeilen{Rows: r, a: a, beginn: beginn}, nil
}

// QueryRow fragt eine Zeile ab; Dauer und Fehler zählen beim Lesen der Zeile.
func (v verbindung) QueryRow(ctx context.Context, a *Abfrage, sql string, werte ...any) driver.Row {
	if a == nil {
		return fehlerZeile{errOhneName}
	}
	a.aufgeloest()
	return &zeile{r: v.roh.QueryRow(mitFortschritt(ctx, a), sql, werte...), a: a, beginn: time.Now()}
}

// Exec führt eine Anweisung ohne Ergebnis aus.
func (v verbindung) Exec(ctx context.Context, a *Abfrage, sql string, werte ...any) error {
	if a == nil {
		return errOhneName
	}
	a.aufgeloest()
	beginn := time.Now()
	err := v.roh.Exec(mitFortschritt(ctx, a), sql, werte...)
	a.dauer.Observe(time.Since(beginn).Seconds())
	if zaehltAlsFehler(err) {
		a.fehler.Inc()
	}
	return err
}

func (v verbindung) Close() error { return v.roh.Close() }

// zeilen misst eine Abfrage bis zum Ende ihrer Zeilen (Next liefert false oder Close).
type zeilen struct {
	driver.Rows
	a      *Abfrage
	beginn time.Time
	fertig bool
}

func (z *zeilen) ende() {
	if z.fertig {
		return
	}
	z.fertig = true
	z.a.dauer.Observe(time.Since(z.beginn).Seconds())
	if zaehltAlsFehler(z.Rows.Err()) {
		z.a.fehler.Inc()
	}
}

func (z *zeilen) Next() bool {
	if z.Rows.Next() {
		return true
	}
	z.ende()
	return false
}

func (z *zeilen) Close() error {
	err := z.Rows.Close()
	z.ende()
	return err
}

type zeile struct {
	r      driver.Row
	a      *Abfrage
	beginn time.Time
}

func (z *zeile) Err() error { return z.r.Err() }

func (z *zeile) messe(err error) error {
	z.a.dauer.Observe(time.Since(z.beginn).Seconds())
	// keine Zeile ist ein Ergebnis, kein Fehler der Abfrage
	if zaehltAlsFehler(err) && !errors.Is(err, sql.ErrNoRows) {
		z.a.fehler.Inc()
	}
	return err
}

func (z *zeile) Scan(ziel ...any) error    { return z.messe(z.r.Scan(ziel...)) }
func (z *zeile) ScanStruct(ziel any) error { return z.messe(z.r.ScanStruct(ziel)) }

// fehlerZeile ist die Zeile einer Abfrage, die nicht stattfand.
type fehlerZeile struct{ err error }

func (f fehlerZeile) Err() error           { return f.err }
func (f fehlerZeile) Scan(...any) error    { return f.err }
func (f fehlerZeile) ScanStruct(any) error { return f.err }
