// Package gleise baut aus OpenStreetMap ein Gleisnetz und legt Abschnitte zwischen zwei Bahnhöfen darauf.
// Die Daten von OpenStreetMap stehen unter der Open Database License (ODbL 1.0), © OpenStreetMap-Mitwirkende;
// die daraus berechneten Strecken sind eine abgeleitete Datenbank und werden unter derselben Lizenz angeboten.
package gleise

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"time"

	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"
)

// Punkt ist eine Koordinate (Breite, Länge).
type Punkt [2]float64

// Kante ist ein Gleisstück zwischen zwei Knoten (Weiche, Kreuzung oder Ende) mit seinem Verlauf.
type Kante struct {
	A, B  int32
	Art   uint8 // Index in Netz.Arten (Wert von railway)
	Tempo uint8 // km/h, siehe TempoVon
	// Richtung: 0 in beide Richtungen befahrbar, 1 nur von A nach B, 2 nur von B nach A (Einbahnstraße, siehe RichtungVon)
	Richtung uint8
	Meter    float64
	Punkte   []Punkt // von A nach B, beide eingeschlossen
	kum      []float64
}

// Netz ist das Gleisnetz: Knoten, Kanten und ein Raster der Teilstücke für die Suche in der Nähe.
type Netz struct {
	Knoten []Punkt
	Kanten []Kante
	Arten  []string  // Werte von railway, Kante.Art zeigt hinein
	nach   [][]int32 // Knoten → Kanten
	zelle  float64
	raster map[[2]int32][]int32 // Zelle → Kanten
	Stand  time.Time            // Zeitstempel des OSM-Auszugs
}

// Filter wählt die Wege: Werte des Merkmals Schluessel (railway für Gleise, highway für Straßen; leer: railway) und
// auszulassende Werte von service.
type Filter struct {
	Schluessel  string
	Arten       []string // etwa rail, light_rail, subway, tram, narrow_gauge
	OhneService []string // etwa yard, siding, spur
}

func (f Filter) schluessel() string {
	if f.Schluessel == "" {
		return "railway"
	}
	return f.Schluessel
}

func (f Filter) passt(w *osm.Way) bool {
	t := w.Tags
	if !slices.Contains(f.Arten, t.Find(f.schluessel())) {
		return false
	}
	return !slices.Contains(f.OhneService, t.Find("service"))
}

// LiesDatei liest einen OSM-Auszug (PBF); siehe LiesDateien.
func LiesDatei(ctx context.Context, pfad string, f Filter, procs int, zelleMeter float64) (*Netz, error) {
	return LiesDateien(ctx, []string{pfad}, f, procs, zelleMeter)
}

// LiesDateien liest OSM-Auszüge (PBF, etwa Deutschland und Nachbarländer) in zwei Durchgängen: erst die Gleise,
// dann die Koordinaten ihrer Punkte. Wege, die in mehreren Auszügen stehen (an Grenzen), zählen einmal.
// Die Punkte stehen in sortierten Listen statt in Maps: für ganz Mitteleuropa rund ein Drittel des Speichers.
// zelleMeter bestimmt das Raster für die Suche (etwa der Fangradius). Stand ist der älteste Auszug.
func LiesDateien(ctx context.Context, pfade []string, f Filter, procs int, zelleMeter float64) (*Netz, error) {
	type weg struct {
		knoten   []osm.NodeID
		art      uint8
		tempo    uint8
		richtung uint8
	}
	var wege []weg
	var alle, enden []osm.NodeID
	gesehen := map[osm.WayID]bool{}
	var stand time.Time
	for _, pfad := range pfade {
		err := durchlaufe(ctx, pfad, procs, func(s *osmpbf.Scanner) {
			s.SkipNodes, s.SkipRelations = true, true
			s.FilterWay = f.passt
		}, func(h *osmpbf.Header, o osm.Object) {
			if h != nil && (stand.IsZero() || h.ReplicationTimestamp.Before(stand)) {
				stand = h.ReplicationTimestamp
			}
			w, ok := o.(*osm.Way)
			if !ok || len(w.Nodes) < 2 || gesehen[w.ID] {
				return
			}
			gesehen[w.ID] = true
			ids := make([]osm.NodeID, len(w.Nodes))
			for i, n := range w.Nodes {
				ids[i] = n.ID
			}
			alle = append(alle, ids...)
			enden = append(enden, ids[0], ids[len(ids)-1])
			wege = append(wege, weg{ids, uint8(slices.Index(f.Arten, w.Tags.Find(f.schluessel()))), TempoVon(f.schluessel(), w.Tags), RichtungVon(f.schluessel(), w.Tags)})
		})
		if err != nil {
			return nil, err
		}
	}
	if len(wege) == 0 {
		return nil, fmt.Errorf("Die OSM-Auszüge %v enthalten keine Gleise mit railway in %v. gleise.arten oder die Dateien prüfen.", pfade, f.Arten)
	}
	// sortierte Punkte mit Zahl der Wege; Enden zählen doppelt, dort beginnt immer eine Kante
	slices.Sort(alle)
	ids := make([]osm.NodeID, 0, len(alle)/2)
	var nutzung []uint8
	for i, id := range alle {
		if i > 0 && alle[i-1] == id {
			if nutzung[len(nutzung)-1] < 255 {
				nutzung[len(nutzung)-1]++
			}
			continue
		}
		ids = append(ids, id)
		nutzung = append(nutzung, 1)
	}
	alle = nil
	stelle := func(id osm.NodeID) int {
		i, ok := slices.BinarySearch(ids, id)
		if !ok {
			return -1
		}
		return i
	}
	for _, id := range enden {
		nutzung[stelle(id)] = 2
	}
	enden = nil
	koord := make([][2]float32, len(ids))
	da := make([]bool, len(ids))
	for _, pfad := range pfade {
		err := durchlaufe(ctx, pfad, procs, func(s *osmpbf.Scanner) {
			s.SkipWays, s.SkipRelations = true, true
			s.FilterNode = func(n *osm.Node) bool { _, ok := slices.BinarySearch(ids, n.ID); return ok }
		}, func(_ *osmpbf.Header, o osm.Object) {
			if n, ok := o.(*osm.Node); ok {
				if i := stelle(n.ID); i >= 0 {
					koord[i], da[i] = [2]float32{float32(n.Lat), float32(n.Lon)}, true
				}
			}
		})
		if err != nil {
			return nil, err
		}
	}
	n := &Netz{Stand: stand, Arten: slices.Clone(f.Arten)}
	index := map[int]int32{}
	knoten := func(i int) int32 {
		if k, ok := index[i]; ok {
			return k
		}
		n.Knoten = append(n.Knoten, Punkt{float64(koord[i][0]), float64(koord[i][1])})
		n.nach = append(n.nach, nil)
		index[i] = int32(len(n.Knoten) - 1)
		return index[i]
	}
	for _, w := range wege {
		start := -1
		var punkte []Punkt
		for _, id := range w.knoten {
			i := stelle(id)
			if i < 0 || !da[i] { // Punkt fehlt im Auszug (Rand): Weg dort trennen
				start, punkte = -1, nil
				continue
			}
			p := Punkt{float64(koord[i][0]), float64(koord[i][1])}
			if start < 0 {
				start, punkte = i, []Punkt{p}
				continue
			}
			punkte = append(punkte, p)
			if nutzung[i] >= 2 {
				if n.fuegeKante(knoten(start), knoten(i), punkte, w.art, w.tempo) {
					n.Kanten[len(n.Kanten)-1].Richtung = w.richtung
				}
				start, punkte = i, []Punkt{p}
			}
		}
	}
	n.baueRaster(zelleMeter)
	return n, nil
}

func durchlaufe(ctx context.Context, pfad string, procs int, setze func(*osmpbf.Scanner), je func(*osmpbf.Header, osm.Object)) error {
	d, err := os.Open(pfad)
	if err != nil {
		return fmt.Errorf("Der OSM-Auszug %s lässt sich nicht öffnen: %w", pfad, err)
	}
	defer d.Close()
	s := osmpbf.New(ctx, d, procs)
	defer s.Close()
	setze(s)
	h, _ := s.Header()
	erster := true
	for s.Scan() {
		if erster {
			je(h, s.Object())
			erster = false
			continue
		}
		je(nil, s.Object())
	}
	if err := s.Err(); err != nil && err != io.EOF {
		return fmt.Errorf("Der OSM-Auszug %s ist nicht lesbar: %w", pfad, err)
	}
	return nil
}

// fuegeKante legt eine Kante an; false, wenn sie wegfällt (Schleife aus zwei Punkten).
func (n *Netz) fuegeKante(a, b int32, punkte []Punkt, art, tempo uint8) bool {
	if a == b && len(punkte) < 3 {
		return false
	}
	k := Kante{A: a, B: b, Art: art, Tempo: tempo, Punkte: punkte, kum: make([]float64, len(punkte))}
	for i := 1; i < len(punkte); i++ {
		k.kum[i] = k.kum[i-1] + Meter(punkte[i-1], punkte[i])
	}
	k.Meter = k.kum[len(punkte)-1]
	n.Kanten = append(n.Kanten, k)
	i := int32(len(n.Kanten) - 1)
	n.nach[a] = append(n.nach[a], i)
	if b != a {
		n.nach[b] = append(n.nach[b], i)
	}
	return true
}

// Meter liefert die Entfernung zweier Punkte (Haversine).
func Meter(a, b Punkt) float64 {
	const r = 6371000.0
	la1, la2 := a[0]*math.Pi/180, b[0]*math.Pi/180
	dla, dlo := la2-la1, (b[1]-a[1])*math.Pi/180
	h := math.Sin(dla/2)*math.Sin(dla/2) + math.Cos(la1)*math.Cos(la2)*math.Sin(dlo/2)*math.Sin(dlo/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(h)))
}

func (n *Netz) zelleVon(p Punkt) [2]int32 {
	return [2]int32{int32(math.Floor(p[0] / n.zelle)), int32(math.Floor(p[1] / n.zelle))}
}

// baueRaster ordnet jede Kante den Zellen ihrer Punkte zu (Zellen von etwa zelleMeter Kantenlänge).
func (n *Netz) baueRaster(zelleMeter float64) {
	n.zelle = zelleMeter / 111_320
	n.raster = map[[2]int32][]int32{}
	for i, k := range n.Kanten {
		var letzte [2]int32
		for j, p := range k.Punkte {
			z := n.zelleVon(p)
			if j > 0 && z == letzte {
				continue
			}
			// lange Teilstücke: Zwischenzellen mitnehmen
			if j > 0 {
				q := k.Punkte[j-1]
				schritte := int(math.Ceil(Meter(q, p) / zelleMeter))
				for s := 1; s < schritte; s++ {
					t := float64(s) / float64(schritte)
					zz := n.zelleVon(Punkt{q[0] + t*(p[0]-q[0]), q[1] + t*(p[1]-q[1])})
					if l := n.raster[zz]; len(l) == 0 || l[len(l)-1] != int32(i) {
						n.raster[zz] = append(n.raster[zz], int32(i))
					}
				}
			}
			if l := n.raster[z]; len(l) == 0 || l[len(l)-1] != int32(i) {
				n.raster[z] = append(n.raster[z], int32(i))
			}
			letzte = z
		}
	}
}
