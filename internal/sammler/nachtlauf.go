package sammler

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Arten der Arbeit im nächtlichen Lauf (Label art).
const (
	artInhalt         = "inhalt"
	artAntwort        = "antwort"
	artNachverdichten = "nachverdichten"
)

// Ergebnisse je Segment (Label ergebnis).
const (
	ergebnisAbgelegt    = "abgelegt"    // umgewandelt, geprüft, ersetzt
	ergebnisBelassen    = "belassen"    // Probe sparte zu wenig, Segment bleibt wie aufgezeichnet
	ergebnisFehler      = "fehler"      // fehlgeschlagen, Segment unverändert
	ergebnisAbgebrochen = "abgebrochen" // rohspeicher.nachtlauf_hoechstens erreicht, Segment unverändert
)

// nachtMetriken beschreiben den nächtlichen Lauf (inhaltsgleiche Ablage, Antwort-Abgleich, Nachverdichten).
type nachtMetriken struct {
	laeuft, dauer, ende, abgebrochen prometheus.Gauge
	segmente                         *prometheus.CounterVec
	sekunden, gespart                *prometheus.CounterVec
}

func neueNachtMetriken(reg prometheus.Registerer) *nachtMetriken {
	m := &nachtMetriken{
		laeuft:      prometheus.NewGauge(prometheus.GaugeOpts{Name: "fahrtenschreiber_nachtlauf_laeuft", Help: "1, solange der nächtliche Lauf arbeitet"}),
		dauer:       prometheus.NewGauge(prometheus.GaugeOpts{Name: "fahrtenschreiber_nachtlauf_dauer_sekunden", Help: "Dauer des letzten nächtlichen Laufs"}),
		ende:        prometheus.NewGauge(prometheus.GaugeOpts{Name: "fahrtenschreiber_nachtlauf_ende_sekunden", Help: "Unix-Zeit des Endes des letzten nächtlichen Laufs"}),
		abgebrochen: prometheus.NewGauge(prometheus.GaugeOpts{Name: "fahrtenschreiber_nachtlauf_abgebrochen", Help: "1, wenn der letzte Lauf an rohspeicher.nachtlauf_hoechstens endete"}),
		segmente: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_nachtlauf_segmente_gesamt",
			Help: "Segmente des nächtlichen Laufs je Quelle, Art und Ergebnis"}, []string{"quelle", "art", "ergebnis"}),
		sekunden: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_nachtlauf_arbeit_sekunden_gesamt",
			Help: "Arbeitszeit des nächtlichen Laufs je Quelle und Art (ein Kern, Segmente nacheinander)"}, []string{"quelle", "art"}),
		gespart: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_nachtlauf_bytes_gespart_gesamt",
			Help: "Bytes, die der nächtliche Lauf je Quelle und Art auf der Platte gespart hat"}, []string{"quelle", "art"}),
	}
	reg.MustRegister(m.laeuft, m.dauer, m.ende, m.abgebrochen, m.segmente, m.sekunden, m.gespart)
	return m
}

// segment erfasst ein bearbeitetes Segment.
func (m *nachtMetriken) segment(quelle, art, ergebnis string, d time.Duration, vorher, nachher int64) {
	m.segmente.WithLabelValues(quelle, art, ergebnis).Inc()
	m.sekunden.WithLabelValues(quelle, art).Add(d.Seconds())
	if ergebnis == ergebnisAbgelegt && vorher > nachher {
		m.gespart.WithLabelValues(quelle, art).Add(float64(vorher - nachher))
	}
}
