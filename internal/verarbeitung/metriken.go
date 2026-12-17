package verarbeitung

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Arten von Fehlern für fahrtenschreiber_verarbeitet_fehler_gesamt; die Liste ist fest.
const (
	fehlerParser      = iota // Datensatz ließ sich nicht verarbeiten, liegt in der Quarantäne
	fehlerBeschaedigt        // Datensatz im Segment beschädigt, liegt in der Quarantäne
	fehlerSchreiben          // Einfügen in ClickHouse scheiterte, der Durchlauf beginnt neu
	fehlerDurchlauf          // anderer Abbruch des Durchlaufs (Segment, Stand)
	anzahlFehlerArten
)

var fehlerArtNamen = [anzahlFehlerArten]string{"parser", "beschaedigt", "schreiben", "durchlauf"}

// metriken hält die Zähler des Verarbeiters, die nicht aus den Ständen kommen.
type metriken struct {
	zeilen        *prometheus.CounterVec
	uebersprungen *prometheus.CounterVec
	rueckstand    *prometheus.GaugeVec
	fehler        *prometheus.CounterVec
}

func neueMetriken() *metriken {
	return &metriken{
		zeilen: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_verarbeitet_zeilen_gesamt",
			Help: "Nach ClickHouse geschriebene Zeilen je Quelle und Tabelle"}, []string{"quelle", "tabelle"}),
		uebersprungen: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_verarbeitet_uebersprungen_gesamt",
			Help: "Datensätze, die beim Fortsetzen übersprungen wurden, weil sie schon verarbeitet sind"}, []string{"quelle"}),
		rueckstand: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_verarbeitet_rueckstand_bytes",
			Help: "Noch nicht gelesene Bytes im aktuellen Segment einer Quelle, beim letzten Sichern"}, []string{"quelle"}),
		fehler: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_verarbeitet_fehler_gesamt",
			Help: "Fehler der Verarbeitung je Quelle und Art (parser, beschaedigt, schreiben, durchlauf)"}, []string{"quelle", "art"}),
	}
}

func (m *metriken) sammler() []prometheus.Collector {
	return []prometheus.Collector{m.zeilen, m.uebersprungen, m.rueckstand, m.fehler}
}

// quellenMetriken hält die Reihen einer Quelle, einmal aufgelöst. Nur die Goroutine der Quelle benutzt sie.
type quellenMetriken struct {
	m             *metriken
	quelle        string
	zeilen        map[string]prometheus.Counter // je Tabelle, beim ersten Schreiben angelegt
	uebersprungen prometheus.Counter
	rueckstand    prometheus.Gauge
	fehler        [anzahlFehlerArten]prometheus.Counter
}

func (m *metriken) fuer(quelle string) *quellenMetriken {
	return &quellenMetriken{m: m, quelle: quelle, zeilen: map[string]prometheus.Counter{},
		uebersprungen: m.uebersprungen.WithLabelValues(quelle), rueckstand: m.rueckstand.WithLabelValues(quelle)}
}

// geschrieben zählt n Zeilen einer Tabelle (einmal je Bündel und Tabelle, nicht je Zeile).
func (q *quellenMetriken) geschrieben(tabelle string, n int) {
	c := q.zeilen[tabelle]
	if c == nil {
		c = q.m.zeilen.WithLabelValues(q.quelle, tabelle)
		q.zeilen[tabelle] = c
	}
	c.Add(float64(n))
}

func (q *quellenMetriken) fehlschlag(art int) {
	c := q.fehler[art]
	if c == nil {
		c = q.m.fehler.WithLabelValues(q.quelle, fehlerArtNamen[art])
		q.fehler[art] = c
	}
	c.Inc()
}
