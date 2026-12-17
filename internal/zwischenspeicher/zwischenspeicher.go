// Package zwischenspeicher zählt Treffer und Fehlgriffe der Zwischenspeicher der Auskunft für /metrics.
package zwischenspeicher

import "github.com/prometheus/client_golang/prometheus"

var zugriffe = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_zwischenspeicher_zugriffe_gesamt",
	Help: "Zugriffe auf einen Zwischenspeicher der Auskunft je Speicher und Ergebnis (treffer, fehlgriff)"}, []string{"speicher", "ergebnis"})

var belegt = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_zwischenspeicher_bytes",
	Help: "Geschätzter Arbeitsspeicher eines Zwischenspeichers der Auskunft"}, []string{"speicher"})

// Zaehler zählt die Zugriffe auf einen benannten Zwischenspeicher und meldet seine Größe. Nur als Paketvariable mit
// festem Namen anlegen.
type Zaehler struct {
	treffer, fehlgriff prometheus.Counter
	bytes              prometheus.Gauge
}

// Neu legt die Zähler eines Speichers an; alle Reihen stehen ab dem Start mit 0 da.
func Neu(name string) *Zaehler {
	return &Zaehler{zugriffe.WithLabelValues(name, "treffer"), zugriffe.WithLabelValues(name, "fehlgriff"), belegt.WithLabelValues(name)}
}

// Groesse meldet den Speicher, den der Zwischenspeicher gerade belegt (geschätzt, in Bytes).
func (z *Zaehler) Groesse(bytes int64) { z.bytes.Set(float64(bytes)) }

// Zugriff zählt einen Treffer (gefunden) oder einen Fehlgriff.
func (z *Zaehler) Zugriff(gefunden bool) {
	if gefunden {
		z.treffer.Inc()
	} else {
		z.fehlgriff.Inc()
	}
}

// Registriere meldet die Zähler bei r an (einmal je Registry).
func Registriere(r prometheus.Registerer) { r.MustRegister(zugriffe, belegt) }
