package planer

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/oepnvnet/server/internal/abruf"
)

// Ergebnisse eines einzelnen HTTP-Abrufs für fahrtenschreiber_abruf_ergebnisse_gesamt; die Liste ist fest.
const (
	ergebnisOK = iota
	ergebnisUnveraendert
	ergebnisHTTP4xx
	ergebnisHTTP429
	ergebnisHTTP5xx
	ergebnisNetz
	ergebnisZuGross
	ergebnisUngueltig
	anzahlErgebnisse
)

var ergebnisNamen = [anzahlErgebnisse]string{"ok", "unveraendert", "http_4xx", "http_429", "http_5xx", "netz", "zu_gross", "ungueltig"}

// ergebnisVon ordnet einen Abruf einer der festen Klassen zu.
func ergebnisVon(erg abruf.Ergebnis, f *abruf.Fehler) int {
	if f == nil {
		if erg.Unveraendert {
			return ergebnisUnveraendert
		}
		return ergebnisOK
	}
	switch f.Art {
	case abruf.FehlerNetz:
		return ergebnisNetz
	case abruf.FehlerServer:
		return ergebnisHTTP5xx
	case abruf.FehlerKontingent:
		return ergebnisHTTP429
	case abruf.FehlerAbgelehnt:
		return ergebnisHTTP4xx
	case abruf.FehlerZuGross:
		return ergebnisZuGross
	}
	if f.Status >= 400 {
		return ergebnisHTTP4xx
	}
	return ergebnisUngueltig
}

// Grenzen der Histogramme: Abrufe dauern von wenigen Millisekunden (304) bis zur Zeitgrenze des Abrufs,
// die Verspätung eines Takts liegt normal unter einer Millisekunde und wächst, wenn ein Takt länger als
// sein Intervall braucht (IRIS mit Tausenden Strömen).
var (
	abrufGrenzen = []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60}
	taktGrenzen  = []float64{0.001, 0.01, 0.1, 0.5, 1, 5, 15, 30, 60, 120, 300}
)

// Metriken zählt Abrufe, Pausen und Takte je Quelle für /metrics des Sammlers.
type Metriken struct {
	dauer       *prometheus.HistogramVec
	ergebnisse  *prometheus.CounterVec
	schalter    *prometheus.GaugeVec
	pauseBis    *prometheus.GaugeVec
	inFolge     *prometheus.GaugeVec
	verspaetung *prometheus.HistogramVec
	offen       *prometheus.GaugeVec
}

// NeueMetriken legt die Metriken des Planers an und meldet sie bei reg an.
func NeueMetriken(reg prometheus.Registerer) *Metriken {
	q := []string{"quelle"}
	m := &Metriken{
		dauer: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "fahrtenschreiber_abruf_dauer_sekunden",
			Help: "Dauer eines HTTP-Abrufs je Quelle, jeder Versuch einzeln", Buckets: abrufGrenzen}, q),
		ergebnisse: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_abruf_ergebnisse_gesamt",
			Help: "HTTP-Abrufe je Quelle und Ergebnis (ok, unveraendert, http_4xx, http_429, http_5xx, netz, zu_gross, ungueltig)"}, []string{"quelle", "ergebnis"}),
		schalter: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_schutzschalter_offen",
			Help: "1, solange eine Quelle nach Fehlschlägen in Folge pausiert"}, q),
		pauseBis: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_pause_bis_sekunden",
			Help: "Unix-Zeit, bis zu der eine Quelle pausiert (Schutzschalter, Abrufgrenze, Tagesbudget); 0 ohne Pause seit dem Start"}, q),
		inFolge: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_fehler_in_folge",
			Help: "Fehlschläge in Folge seit dem letzten Erfolg; bei quellen.<name>.schutzschalter_nach öffnet der Schutzschalter"}, q),
		verspaetung: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "fahrtenschreiber_takt_verspaetung_sekunden",
			Help: "So viel später als geplant begann ein Takt je Quelle", Buckets: taktGrenzen}, q),
		offen: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_takt_offen",
			Help: "Abrufe des laufenden Takts, die noch ausstehen"}, q),
	}
	reg.MustRegister(m.dauer, m.ergebnisse, m.schalter, m.pauseBis, m.inFolge, m.verspaetung, m.offen)
	return m
}

// quellenMetriken hält die Reihen einer Quelle, einmal aufgelöst. Ein Lauf benutzt sie nur aus seiner Goroutine.
// nil: Metriken aus (Tests).
type quellenMetriken struct {
	m           *Metriken
	quelle      string
	dauer       prometheus.Observer
	ergebnis    [anzahlErgebnisse]prometheus.Counter // beim ersten Auftreten angelegt
	schalter    prometheus.Gauge
	pauseBis    prometheus.Gauge
	inFolge     prometheus.Gauge
	verspaetung prometheus.Observer
	offen       prometheus.Gauge
}

func (m *Metriken) fuer(quelle string) *quellenMetriken {
	if m == nil {
		return nil
	}
	return &quellenMetriken{m: m, quelle: quelle,
		dauer: m.dauer.WithLabelValues(quelle), schalter: m.schalter.WithLabelValues(quelle), pauseBis: m.pauseBis.WithLabelValues(quelle),
		inFolge: m.inFolge.WithLabelValues(quelle), verspaetung: m.verspaetung.WithLabelValues(quelle), offen: m.offen.WithLabelValues(quelle)}
}

func (q *quellenMetriken) abruf(d time.Duration, ergebnis int) {
	if q == nil {
		return
	}
	q.dauer.Observe(d.Seconds())
	c := q.ergebnis[ergebnis]
	if c == nil {
		c = q.m.ergebnisse.WithLabelValues(q.quelle, ergebnisNamen[ergebnis])
		q.ergebnis[ergebnis] = c
	}
	c.Inc()
}

func (q *quellenMetriken) setze(g func(*quellenMetriken) prometheus.Gauge, v float64) {
	if q != nil {
		g(q).Set(v)
	}
}

func (q *quellenMetriken) takt(verspaetung time.Duration) {
	if q != nil {
		q.verspaetung.Observe(max(verspaetung, 0).Seconds())
	}
}

func schalterG(q *quellenMetriken) prometheus.Gauge { return q.schalter }
func pauseBisG(q *quellenMetriken) prometheus.Gauge { return q.pauseBis }
func inFolgeG(q *quellenMetriken) prometheus.Gauge  { return q.inFolge }
func offenG(q *quellenMetriken) prometheus.Gauge    { return q.offen }
