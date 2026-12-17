package rekonstruktion

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oepnvnet/server/internal/gleise"
)

// Verläufe der Fahrzeugkarte: je Paar von Stationen die Linie auf den Gleisen (Streckendatei des Dienstes gleise) oder
// auf der Straße (Dienst strassen), je Stufe vereinfacht, so kodiert wie in der Datei (Polyline, Genauigkeit 1e-5).
// Kodiert gehalten, weil die Antworten sie kodiert weitergeben; nur die Richtung wird bei Bedarf umgedreht.

// wegNetz hält die Verläufe einer Streckendatei, sortiert nach dem Paar der Stationen (kleinere zuerst). Alle Verläufe
// liegen am Stück in daten (je Paar anzahl Stufen hintereinander, grenzen dazwischen): die Straßendatei hat rund
// 770.000 Paare, als einzelne Zeichenketten kosteten sie 104 statt 73 MB.
type wegNetz struct {
	schluessel []uint64 // min<<32 | max der Stationen
	vorwaerts  []bool   // true: die Datei führt das Paar von der kleineren zur größeren Station
	daten      []byte
	grenzen    []uint32 // len(schluessel)*anzahl + 1
	anzahl     int      // Stufen je Paar (fehlende Stufen wiederholen die gröbste vorhandene)
}

func paarSchluessel(x, y int32) uint64 {
	return uint64(uint32(min(x, y)))<<32 | uint64(uint32(max(x, y)))
}

// liesStrecken ruft f für jede Strecke der Datei auf, ohne die ganze Datei im Speicher zu halten, und liefert die
// Toleranzen der Stufen.
func liesStrecken(pfad string, f func(gleise.Strecke)) ([]float64, error) {
	d, err := os.Open(pfad)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	var r io.Reader = d
	if strings.HasSuffix(pfad, ".gz") {
		g, err := gzip.NewReader(d)
		if err != nil {
			return nil, err
		}
		defer g.Close()
		r = g
	}
	dec := json.NewDecoder(bufio.NewReaderSize(r, 1<<20))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("Streckendatei %s beginnt nicht mit einem JSON-Objekt", pfad)
	}
	var toleranzen []float64
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t {
		case "toleranzen_m":
			if err := dec.Decode(&toleranzen); err != nil {
				return nil, err
			}
		case "strecken":
			if t, err := dec.Token(); err != nil || t != json.Delim('[') {
				return nil, fmt.Errorf("Streckendatei %s: strecken ist keine Liste", pfad)
			}
			for dec.More() {
				var s gleise.Strecke
				if err := dec.Decode(&s); err != nil {
					return nil, err
				}
				f(s)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
		default:
			var weg json.RawMessage
			if err := dec.Decode(&weg); err != nil {
				return nil, err
			}
		}
	}
	return toleranzen, nil
}

// neuesWegNetz liest eine Streckendatei für den Fahrplan p; nil, wenn sie fehlt oder unlesbar ist.
func neuesWegNetz(p *Fahrplan, pfad string, log func(msg string, args ...any)) *wegNetz {
	if pfad == "" {
		return nil
	}
	type eintrag struct {
		k      uint64
		vorne  bool
		stufen []uint32 // Anfang je Stufe in roh, dazu das Ende
	}
	var l []eintrag
	var roh []byte
	toleranzen, err := liesStrecken(pfad, func(s gleise.Strecke) {
		x, okX := p.HaltNach[s.Von]
		y, okY := p.HaltNach[s.Nach]
		if !okX || !okY || len(s.Stufen) == 0 {
			return
		}
		x, y = ort(p, x), ort(p, y)
		if x == y {
			return
		}
		e := eintrag{k: paarSchluessel(x, y), vorne: x < y}
		for _, st := range s.Stufen {
			e.stufen = append(e.stufen, uint32(len(roh)))
			roh = append(roh, st...)
		}
		e.stufen = append(e.stufen, uint32(len(roh)))
		l = append(l, e)
	})
	if err != nil {
		log("Streckendatei für die Fahrzeugkarte nicht lesbar; die Fahrzeuge fahren dort auf der Luftlinie", "datei", pfad, "fehler", err)
		return nil
	}
	slices.SortStableFunc(l, func(a, b eintrag) int { return cmp.Compare(a.k, b.k) })
	l = slices.CompactFunc(l, func(a, b eintrag) bool { return a.k == b.k }) // ein Paar zweimal: das erste gilt
	n := &wegNetz{schluessel: make([]uint64, len(l)), vorwaerts: make([]bool, len(l)), anzahl: max(1, len(toleranzen))}
	for _, e := range l {
		n.anzahl = max(n.anzahl, len(e.stufen)-1)
	}
	n.grenzen = make([]uint32, 0, len(l)*n.anzahl+1)
	n.daten = make([]byte, 0, len(roh))
	for i, e := range l {
		n.schluessel[i], n.vorwaerts[i] = e.k, e.vorne
		for k := range n.anzahl {
			k = min(k, len(e.stufen)-2)
			n.grenzen = append(n.grenzen, uint32(len(n.daten)))
			n.daten = append(n.daten, roh[e.stufen[k]:e.stufen[k+1]]...)
		}
	}
	n.grenzen = append(n.grenzen, uint32(len(n.daten)))
	return n
}

// punkte liefert den Verlauf von x nach y in Stufe stufe (die gröbste, wenn stufe darüber liegt), sonst false.
func (n *wegNetz) punkte(x, y int32, stufe int) ([]gleise.Punkt, bool) {
	if n == nil {
		return nil, false
	}
	i, ok := slices.BinarySearch(n.schluessel, paarSchluessel(x, y))
	if !ok {
		return nil, false
	}
	j := i*n.anzahl + max(0, min(stufe, n.anzahl-1))
	pk, err := gleise.Dekodiere(string(n.daten[n.grenzen[j]:n.grenzen[j+1]]))
	if err != nil || len(pk) < 2 {
		return nil, false
	}
	if n.vorwaerts[i] != (x < y) {
		slices.Reverse(pk)
	}
	return pk, true
}

// bytes schätzt den Speicher des Netzes.
func (n *wegNetz) bytes() int64 {
	if n == nil {
		return 0
	}
	return int64(len(n.schluessel))*9 + int64(len(n.grenzen))*4 + int64(len(n.daten))
}

// fahrzeugWege sind die Verläufe beider Dateien zu einem Fahrplan.
type fahrzeugWege struct {
	p       *Fahrplan
	gleis   *wegNetz
	strasse *wegNetz
}

// Art eines Verlaufs in den Antworten.
const (
	wegGleis     = "gleis"
	wegStrasse   = "strasse"
	wegLuftlinie = "luftlinie"
	wegGemischt  = "gemischt" // teils auf Gleis oder Straße, teils Luftlinie
)

// netzFuer wählt die Datei zur Verkehrsklasse: Busse auf Straßen, Bahnen auf Gleisen, sonst keine.
func (w *fahrzeugWege) netzFuer(klasse string) (*wegNetz, string) {
	switch klasse {
	case "bus":
		return w.strasse, wegStrasse
	case "zug", "sbahn", "stadtbahn":
		return w.gleis, wegGleis
	}
	return nil, ""
}

// verlauf setzt den Verlauf über die Stationen kette (in Fahrtrichtung) zusammen. Paare ohne Verlauf in der Datei
// gehen als Großkreis zwischen den Stationen ein.
func (w *fahrzeugWege) verlauf(p *Fahrplan, kette []int32, klasse string, stufe int) ([]gleise.Punkt, string) {
	netz, art := w.netzFuer(klasse)
	var aus []gleise.Punkt
	gefunden, fehlt := 0, 0
	for i := 1; i < len(kette); i++ {
		x, y := kette[i-1], kette[i]
		teil, ok := netz.punkte(x, y, stufe)
		if ok {
			gefunden++
		} else {
			fehlt++
			a, b := p.Halte[x], p.Halte[y]
			teil = grosskreis(gleise.Punkt{a.Lat, a.Lon}, gleise.Punkt{b.Lat, b.Lon})
		}
		if len(aus) > 0 {
			teil = teil[1:] // Anschlusspunkt nicht doppelt
		}
		aus = append(aus, teil...)
	}
	if len(aus) == 0 { // Halt an derselben Station: ein Punkt
		h := p.Halte[kette[0]]
		aus = []gleise.Punkt{{h.Lat, h.Lon}, {h.Lat, h.Lon}}
	}
	switch {
	case fehlt == 0 && gefunden > 0:
		return aus, art
	case gefunden == 0:
		return aus, wegLuftlinie
	}
	return aus, wegGemischt
}

// grosskreisSchritt: so lang sind die Stücke des Großkreises zwischen zwei Halten ohne bekannten Verlauf.
const grosskreisSchritt = 20000.0

// grosskreis liefert Punkte auf dem Großkreis von a nach b, alle grosskreisSchritt Meter einer.
func grosskreis(a, b gleise.Punkt) []gleise.Punkt {
	d := entfernung(a[0], a[1], b[0], b[1])
	n := int(d / grosskreisSchritt)
	if n < 1 {
		return []gleise.Punkt{a, b}
	}
	rad := math.Pi / 180
	la1, lo1, la2, lo2 := a[0]*rad, a[1]*rad, b[0]*rad, b[1]*rad
	x1, y1, z1 := math.Cos(la1)*math.Cos(lo1), math.Cos(la1)*math.Sin(lo1), math.Sin(la1)
	x2, y2, z2 := math.Cos(la2)*math.Cos(lo2), math.Cos(la2)*math.Sin(lo2), math.Sin(la2)
	winkel := math.Acos(max(-1, min(1, x1*x2+y1*y2+z1*z2)))
	aus := []gleise.Punkt{a}
	for i := 1; i <= n; i++ {
		f := float64(i) / float64(n+1)
		s1, s2 := math.Sin((1-f)*winkel)/math.Sin(winkel), math.Sin(f*winkel)/math.Sin(winkel)
		x, y, z := s1*x1+s2*x2, s1*y1+s2*y2, s1*z1+s2*z2
		aus = append(aus, gleise.Punkt{math.Atan2(z, math.Hypot(x, y)) / rad, math.Atan2(y, x) / rad})
	}
	return append(aus, b)
}

// punktBei liefert den Punkt beim Anteil anteil (0 bis 1) der Länge eines Verlaufs, gemessen entlang der Linie. So
// rechnet auch die Seite, wenn sie ein Fahrzeug zwischen zwei Ständen bewegt.
func punktBei(v []gleise.Punkt, anteil float64) gleise.Punkt {
	if len(v) == 0 {
		return gleise.Punkt{}
	}
	if anteil <= 0 || len(v) == 1 {
		return v[0]
	}
	if anteil >= 1 {
		return v[len(v)-1]
	}
	var gesamt float64
	for i := 1; i < len(v); i++ {
		gesamt += entfernung(v[i-1][0], v[i-1][1], v[i][0], v[i][1])
	}
	ziel := anteil * gesamt
	for i := 1; i < len(v); i++ {
		m := entfernung(v[i-1][0], v[i-1][1], v[i][0], v[i][1])
		if ziel <= m && m > 0 {
			f := ziel / m
			return gleise.Punkt{v[i-1][0] + f*(v[i][0]-v[i-1][0]), v[i-1][1] + f*(v[i][1]-v[i-1][1])}
		}
		ziel -= m
	}
	return v[len(v)-1]
}

// wegeLaden hält das Laden der Verläufe je Fahrplan: einmal gelesen, alle Anfragen warten darauf.
type wegeLaden struct {
	mu     sync.Mutex
	p      *Fahrplan
	fertig chan struct{}
	w      *fahrzeugWege
}

// fahrzeugWegeVon liefert die Verläufe zum Fahrplan p und liest sie beim ersten Aufruf (beide Dateien, einige Sekunden).
func (a *Auskunft) fahrzeugWegeVon(p *Fahrplan) *fahrzeugWege {
	l := &a.fahrzeuge.wege
	l.mu.Lock()
	if l.p != p {
		l.p, l.fertig, l.w = p, make(chan struct{}), nil
		fertig := l.fertig
		go func() {
			start := time.Now()
			w := &fahrzeugWege{p: p, gleis: neuesWegNetz(p, a.e.KarteStreckenDatei, a.log.Warn), strasse: neuesWegNetz(p, a.e.KarteStrassenDatei, a.log.Warn)}
			l.mu.Lock()
			if l.p == p {
				l.w = w
			}
			l.mu.Unlock()
			close(fertig)
			a.log.Info("Verläufe der Fahrzeugkarte gelesen", "gleis_paare", w.gleis.anzahlPaare(), "strassen_paare", w.strasse.anzahlPaare(),
				"mb", (w.gleis.bytes()+w.strasse.bytes())>>20, "sekunden", time.Since(start).Seconds())
		}()
	}
	fertig := l.fertig
	l.mu.Unlock()
	<-fertig
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w == nil || l.w.p != p {
		return &fahrzeugWege{p: p}
	}
	return l.w
}

func (n *wegNetz) anzahlPaare() int {
	if n == nil {
		return 0
	}
	return len(n.schluessel)
}

// wegName ist der Schlüssel eines Verlaufs in einer Antwort: Art der Datei und die Stationen der Kette (Index im
// Fahrplan, Basis 36). Gleich in allen Kacheln eines Stands.
func wegName(netz string, kette []int32) string {
	var b strings.Builder
	switch netz {
	case wegGleis:
		b.WriteByte('g')
	case wegStrasse:
		b.WriteByte('s')
	default:
		b.WriteByte('l')
	}
	for i, h := range kette {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(strconv.FormatInt(int64(h), 36))
	}
	return b.String()
}
