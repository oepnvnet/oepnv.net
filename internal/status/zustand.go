// Package status sammelt den Zustand aller Quellen und macht ihn sichtbar.
package status

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

type QuellenZustand struct {
	Intervall         time.Duration
	LetzterVersuch    time.Time
	LetzterErfolg     time.Time
	LetzterFehler     string
	LetzterFehlerZeit time.Time
	Abrufe, Fehler    int64
	BytesRoh          int64
	BytesGespeichert  int64
	LueckeOffen       bool
	LueckeSeit        time.Time
	LueckeGrund       string
	Restbudget        int // -1: ohne Grenze
}

type Zustand struct {
	mu              sync.Mutex
	start           time.Time
	quellen         map[string]*QuellenZustand
	speicherProzent float64
	speicherStufe   int
	melden          func(titel, text string, dringend bool)
	sperre          time.Duration
	zuletzt         map[string]time.Time

	abrufe        *prometheus.CounterVec
	roh           *prometheus.CounterVec
	gespeichert   *prometheus.CounterVec
	luecke        *prometheus.GaugeVec
	letzterErfolg *prometheus.GaugeVec
	restbudget    *prometheus.GaugeVec
	speicher      prometheus.Gauge
}

func NeuerZustand(start time.Time, intervalle map[string]time.Duration, melden func(titel, text string, dringend bool), sperre time.Duration, reg prometheus.Registerer) *Zustand {
	z := &Zustand{
		start: start, quellen: map[string]*QuellenZustand{}, melden: melden, sperre: sperre, zuletzt: map[string]time.Time{},
		abrufe:        prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_abrufe_gesamt", Help: "Abrufe je Quelle und Ergebnis"}, []string{"quelle", "ergebnis"}),
		roh:           prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_bytes_roh_gesamt", Help: "Bytes der Antworten vor Abgleich und Kompression"}, []string{"quelle"}),
		gespeichert:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fahrtenschreiber_bytes_gespeichert_gesamt", Help: "Bytes im Rohspeicher"}, []string{"quelle"}),
		luecke:        prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_luecke_offen", Help: "1, solange eine Lücke offen ist"}, []string{"quelle"}),
		letzterErfolg: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_letzter_erfolg_sekunden", Help: "Unix-Zeit des letzten erfolgreichen Abrufs"}, []string{"quelle"}),
		restbudget:    prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fahrtenschreiber_restbudget", Help: "Verbleibende Abrufe des UTC-Tages"}, []string{"quelle"}),
		speicher:      prometheus.NewGauge(prometheus.GaugeOpts{Name: "fahrtenschreiber_speicher_belegt_prozent", Help: "Belegung des Datenträgers mit dem Rohspeicher"}),
	}
	reg.MustRegister(z.abrufe, z.roh, z.gespeichert, z.luecke, z.letzterErfolg, z.restbudget, z.speicher)
	for name, iv := range intervalle {
		z.quellen[name] = &QuellenZustand{Intervall: iv, Restbudget: -1}
	}
	return z
}

func (z *Zustand) q(name string) *QuellenZustand {
	q := z.quellen[name]
	if q == nil {
		q = &QuellenZustand{Restbudget: -1}
		z.quellen[name] = q
	}
	return q
}

func (z *Zustand) meldeGesperrt(schluessel string, jetzt time.Time, titel, text string, dringend bool) {
	if t, ok := z.zuletzt[schluessel]; ok && jetzt.Sub(t) < z.sperre {
		return
	}
	z.zuletzt[schluessel] = jetzt
	if z.melden != nil {
		z.melden(titel, text, dringend)
	}
}

func (z *Zustand) Abruf(quelle string, st rohspeicher.Statistik, erfolg bool, fehler string, jetzt time.Time) {
	z.mu.Lock()
	defer z.mu.Unlock()
	q := z.q(quelle)
	q.LetzterVersuch = jetzt
	q.Abrufe++
	q.BytesRoh += int64(st.RohBytes)
	q.BytesGespeichert += int64(st.GespeichertBytes)
	ergebnis := "erfolg"
	if erfolg {
		q.LetzterErfolg = jetzt
		z.letzterErfolg.WithLabelValues(quelle).Set(float64(jetzt.Unix()))
	} else {
		ergebnis = "fehler"
		q.Fehler++
		q.LetzterFehler, q.LetzterFehlerZeit = fehler, jetzt
	}
	z.abrufe.WithLabelValues(quelle, ergebnis).Inc()
	z.roh.WithLabelValues(quelle).Add(float64(st.RohBytes))
	z.gespeichert.WithLabelValues(quelle).Add(float64(st.GespeichertBytes))
}

func (z *Zustand) Luecke(quelle string, offen bool, grund string, jetzt time.Time) {
	z.mu.Lock()
	defer z.mu.Unlock()
	q := z.q(quelle)
	if offen {
		q.LueckeOffen, q.LueckeSeit, q.LueckeGrund = true, jetzt, grund
		z.luecke.WithLabelValues(quelle).Set(1)
		z.meldeGesperrt("luecke/"+quelle, jetzt, "fahrtenschreiber: Lücke bei "+quelle,
			fmt.Sprintf("Die Aufzeichnung von %s ist seit %s UTC unterbrochen. Grund: %s. Details auf der Statusseite.", quelle, jetzt.Format("02.01.2006 15:04:05"), grund), false)
		return
	}
	if q.LueckeOffen {
		z.meldeGesperrt("ende/"+quelle, jetzt, "fahrtenschreiber: "+quelle+" läuft wieder",
			fmt.Sprintf("Die Lücke bei %s ist geschlossen. Sie begann %s UTC und umfasst %s.", quelle, q.LueckeSeit.Format("02.01.2006 15:04:05"), jetzt.Sub(q.LueckeSeit).Round(time.Second)), false)
	}
	q.LueckeOffen, q.LueckeGrund = false, ""
	z.luecke.WithLabelValues(quelle).Set(0)
}

func (z *Zustand) Budget(quelle string, rest int) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.q(quelle).Restbudget = rest
	z.restbudget.WithLabelValues(quelle).Set(float64(rest))
}

// Speicher übernimmt die Belegung. Steigt die Stufe, geht eine Meldung raus (Stufe 2 dringend).
func (z *Zustand) Speicher(prozent float64, stufe int, jetzt time.Time) {
	z.mu.Lock()
	defer z.mu.Unlock()
	alt := z.speicherStufe
	z.speicherProzent, z.speicherStufe = prozent, stufe
	z.speicher.Set(prozent)
	if stufe <= alt || stufe == 0 {
		return
	}
	titel := map[int]string{1: "fahrtenschreiber: Speicher wird knapp", 2: "fahrtenschreiber: Speicher fast voll"}[stufe]
	z.meldeGesperrt(fmt.Sprintf("speicher/%d", stufe), jetzt, titel,
		fmt.Sprintf("Der Datenträger mit dem Rohspeicher ist zu %.1f %% belegt. Mehr Speicher bereitstellen; Rohdaten werden nie automatisch gelöscht.", prozent), stufe == 2)
}

// Gesund prüft jede Quelle: letzter Erfolg innerhalb faktor × Intervall, keine offene Lücke, Speicher unter der Notschwelle.
func (z *Zustand) Gesund(jetzt time.Time, faktor int) (bool, []string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	namen := make([]string, 0, len(z.quellen))
	for n := range z.quellen {
		namen = append(namen, n)
	}
	sort.Strings(namen)
	var p []string
	for _, n := range namen {
		q := z.quellen[n]
		frist := time.Duration(faktor) * q.Intervall
		bezug := q.LetzterErfolg
		if bezug.IsZero() {
			bezug = z.start
		}
		if jetzt.Sub(bezug) > frist {
			letzter := q.LetzterFehler
			if letzter == "" {
				letzter = "keiner"
			}
			p = append(p, fmt.Sprintf("%s: seit %s UTC kein erfolgreicher Abruf (erlaubt sind %s). Letzter Fehler: %s", n, bezug.Format("02.01.2006 15:04:05"), frist, letzter))
		}
		if q.LueckeOffen {
			p = append(p, fmt.Sprintf("%s: Lücke offen seit %s UTC (%s)", n, q.LueckeSeit.Format("02.01.2006 15:04:05"), q.LueckeGrund))
		}
	}
	if z.speicherStufe >= 2 {
		p = append(p, fmt.Sprintf("Speicher zu %.1f %% belegt. Mehr Speicher bereitstellen.", z.speicherProzent))
	}
	return len(p) == 0, p
}

// Kopie liefert eine Momentaufnahme aller Quellen.
func (z *Zustand) Kopie() map[string]QuellenZustand {
	z.mu.Lock()
	defer z.mu.Unlock()
	k := make(map[string]QuellenZustand, len(z.quellen))
	for n, q := range z.quellen {
		k[n] = *q
	}
	return k
}
