// Package zwischenspeicher zählt Treffer und Fehlgriffe der Zwischenspeicher der Auskunft für /metrics.
package zwischenspeicher

import "github.com/prometheus/client_golang/prometheus"

var zugriffe = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_zwischenspeicher_zugriffe_gesamt",
	Help: "Zugriffe auf einen Zwischenspeicher der Auskunft je Speicher und Ergebnis (treffer, fehlgriff)"}, []string{"speicher", "ergebnis"})

// Zaehler zählt die Zugriffe auf einen benannten Zwischenspeicher. Nur als Paketvariable mit festem Namen anlegen.
type Zaehler struct {
	treffer, fehlgriff prometheus.Counter
}

// Neu legt die Zähler eines Speichers an; beide Reihen stehen ab dem Start mit 0 da.
func Neu(name string) *Zaehler {
	return &Zaehler{zugriffe.WithLabelValues(name, "treffer"), zugriffe.WithLabelValues(name, "fehlgriff")}
}

// Zugriff zählt einen Treffer (gefunden) oder einen Fehlgriff.
func (z *Zaehler) Zugriff(gefunden bool) {
	if gefunden {
		z.treffer.Inc()
	} else {
		z.fehlgriff.Inc()
	}
}

// Registriere meldet die Zähler bei r an (einmal je Registry).
func Registriere(r prometheus.Registerer) { r.MustRegister(zugriffe) }
