package gleise

import (
	"container/heap"
	"math"
	"slices"
)

// Fang ist die Stelle auf einer Kante, die einem Bahnhof am nächsten liegt.
type Fang struct {
	Kante   int32
	Pos     float64 // Meter ab Knoten A der Kante
	Punkt   Punkt
	Abstand float64 // Meter vom Bahnhof
}

// Fange liefert je Kante im Umkreis radius die nächste Stelle zum Punkt p, die nächsten zuerst, höchstens max.
func (n *Netz) Fange(p Punkt, radius float64, max int) []Fang {
	z := n.zelleVon(p)
	weite := int32(math.Ceil(radius/(n.zelle*111_320))) + 1
	beste := map[int32]Fang{}
	for dy := -weite; dy <= weite; dy++ {
		for dx := -weite; dx <= weite; dx++ {
			for _, ki := range n.raster[[2]int32{z[0] + dy, z[1] + dx}] {
				if _, ok := beste[ki]; ok {
					continue
				}
				f := n.naechste(ki, p)
				if f.Abstand <= radius {
					beste[ki] = f
				}
			}
		}
	}
	aus := make([]Fang, 0, len(beste))
	for _, f := range beste {
		aus = append(aus, f)
	}
	slices.SortFunc(aus, func(a, b Fang) int {
		if a.Abstand != b.Abstand {
			return cmpF(a.Abstand, b.Abstand)
		}
		return int(a.Kante - b.Kante)
	})
	if len(aus) > max {
		aus = aus[:max]
	}
	return aus
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// AbstandZuArt liefert den Abstand zum nächsten Gleis einer der Arten (Werte von railway) bis radius Meter,
// sonst -1.
func (n *Netz) AbstandZuArt(p Punkt, radius float64, arten []string) float64 {
	erlaubt := make([]bool, len(n.Arten))
	for i, a := range n.Arten {
		erlaubt[i] = slices.Contains(arten, a)
	}
	z := n.zelleVon(p)
	weite := int32(math.Ceil(radius/(n.zelle*111_320))) + 1
	best := -1.0
	gesehen := map[int32]bool{}
	for dy := -weite; dy <= weite; dy++ {
		for dx := -weite; dx <= weite; dx++ {
			for _, ki := range n.raster[[2]int32{z[0] + dy, z[1] + dx}] {
				if gesehen[ki] || int(n.Kanten[ki].Art) >= len(erlaubt) || !erlaubt[n.Kanten[ki].Art] {
					continue
				}
				gesehen[ki] = true
				if f := n.naechste(ki, p); f.Abstand <= radius && (best < 0 || f.Abstand < best) {
					best = f.Abstand
				}
			}
		}
	}
	return best
}

// naechste projiziert p auf die Kante (in einer örtlichen Ebene, genau genug für Meter-Abstände).
func (n *Netz) naechste(ki int32, p Punkt) Fang {
	k := &n.Kanten[ki]
	kx := math.Cos(p[0] * math.Pi / 180)
	best := Fang{Kante: ki, Abstand: math.Inf(1)}
	for i := 1; i < len(k.Punkte); i++ {
		a, b := k.Punkte[i-1], k.Punkte[i]
		ax, ay := (a[1]-p[1])*kx, a[0]-p[0]
		bx, by := (b[1]-p[1])*kx, b[0]-p[0]
		dx, dy := bx-ax, by-ay
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = math.Max(0, math.Min(1, -(ax*dx+ay*dy)/l))
		}
		q := Punkt{a[0] + t*(b[0]-a[0]), a[1] + t*(b[1]-a[1])}
		if d := Meter(p, q); d < best.Abstand {
			best.Abstand, best.Punkt = d, q
			best.Pos = k.kum[i-1] + t*(k.kum[i]-k.kum[i-1])
		}
	}
	return best
}

// teil liefert den Verlauf der Kante zwischen zwei Stellen (Meter ab A), in Richtung von → bis.
func (k *Kante) teil(von, bis float64) []Punkt {
	vorwaerts := von <= bis
	lo, hi := math.Min(von, bis), math.Max(von, bis)
	stelle := func(m float64) Punkt {
		i, _ := slices.BinarySearch(k.kum, m)
		if i <= 0 {
			return k.Punkte[0]
		}
		if i >= len(k.kum) {
			return k.Punkte[len(k.Punkte)-1]
		}
		a, b := k.Punkte[i-1], k.Punkte[i]
		t := 0.0
		if d := k.kum[i] - k.kum[i-1]; d > 0 {
			t = (m - k.kum[i-1]) / d
		}
		return Punkt{a[0] + t*(b[0]-a[0]), a[1] + t*(b[1]-a[1])}
	}
	aus := []Punkt{stelle(lo)}
	for i, m := range k.kum {
		if m > lo && m < hi {
			aus = append(aus, k.Punkte[i])
		}
	}
	aus = append(aus, stelle(hi))
	if !vorwaerts {
		slices.Reverse(aus)
	}
	return aus
}

type schritt struct {
	knoten int32
	d      float64
}

type schrittHeap []schritt

func (h schrittHeap) Len() int           { return len(h) }
func (h schrittHeap) Less(i, j int) bool { return h[i].d < h[j].d }
func (h schrittHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *schrittHeap) Push(x any)        { *h = append(*h, x.(schritt)) }
func (h *schrittHeap) Pop() any {
	a := *h
	x := a[len(a)-1]
	*h = a[:len(a)-1]
	return x
}

// Weg sucht den kürzesten Weg auf den Gleisen von einer der Stellen start zu einer der Stellen ziel.
// Kosten sind die Länge auf dem Gleis plus fangGewicht mal den Abständen der Bahnhöfe zum Gleis; Wege
// länger als grenze Meter gelten als nicht gefunden. Liefert den Verlauf, die Länge auf dem Gleis und die Läufe gleicher
// Geschwindigkeit in Fahrtrichtung (ungefasst, je Kante einer).
func (n *Netz) Weg(start, ziel []Fang, grenze, fangGewicht float64) ([]Punkt, float64, []Lauf, bool) {
	return n.weg(start, ziel, grenze, fangGewicht, true)
}

// weg sucht wie Weg; achten = false übergeht die Richtung der Kanten (Einbahnstraßen).
func (n *Netz) weg(start, ziel []Fang, grenze, fangGewicht float64, achten bool) ([]Punkt, float64, []Lauf, bool) {
	vor_ := func(k *Kante) bool { return !achten || k.vorwaerts() }
	rueck := func(k *Kante) bool { return !achten || k.rueckwaerts() }
	type vor struct {
		kante int32
		von   int32 // Knoten, von dem die Kante betreten wurde; -1: Start auf dieser Kante
		start int   // Index in start, falls von = -1
	}
	dist := map[int32]float64{}
	pred := map[int32]vor{}
	h := &schrittHeap{}
	besteKosten, besteZiel := math.Inf(1), -1
	var besteWeg []Punkt
	var besteLaenge float64
	var besteTempo uint8
	// gleiche Kante: direkt entlang
	for _, s := range start {
		for zi, z := range ziel {
			if k := &n.Kanten[s.Kante]; s.Kante == z.Kante && ((z.Pos >= s.Pos && vor_(k)) || (z.Pos < s.Pos && rueck(k))) {
				l := math.Abs(z.Pos - s.Pos)
				if c := l + fangGewicht*(s.Abstand+z.Abstand); c < besteKosten && l <= grenze {
					besteKosten, besteZiel, besteLaenge = c, zi, l
					besteWeg = n.Kanten[s.Kante].teil(s.Pos, z.Pos)
					besteTempo = n.Kanten[s.Kante].Tempo
				}
			}
		}
	}
	// A*: Luftlinie zum nächsten Ziel ist eine untere Grenze des Rests
	schaetze := func(k int32) float64 {
		m := math.Inf(1)
		for _, z := range ziel {
			m = math.Min(m, Meter(n.Knoten[k], z.Punkt))
		}
		return m
	}
	maxFang := 0.0
	for _, s := range start {
		maxFang = math.Max(maxFang, s.Abstand)
	}
	for _, z := range ziel {
		maxFang = math.Max(maxFang, z.Abstand)
	}
	obergrenze := grenze + 2*fangGewicht*maxFang
	for si, s := range start {
		k := &n.Kanten[s.Kante]
		for _, e := range [2]struct {
			knoten int32
			d      float64
			darf   bool
		}{{k.A, s.Pos, rueck(k)}, {k.B, k.Meter - s.Pos, vor_(k)}} {
			if !e.darf {
				continue
			}
			c := e.d + fangGewicht*s.Abstand
			if alt, ok := dist[e.knoten]; !ok || c < alt {
				dist[e.knoten], pred[e.knoten] = c, vor{s.Kante, -1, si}
				heap.Push(h, schritt{e.knoten, c + schaetze(e.knoten)})
			}
		}
	}
	// Ziele je Knoten: über welche Kante und welche Stelle sie erreicht werden
	type zielEnde struct {
		zi  int
		weg float64
	}
	zielAn := map[int32][]zielEnde{}
	for zi, z := range ziel {
		k := &n.Kanten[z.Kante]
		if vor_(k) { // von A her vorwärts bis zur Stelle
			zielAn[k.A] = append(zielAn[k.A], zielEnde{zi, z.Pos})
		}
		if rueck(k) {
			zielAn[k.B] = append(zielAn[k.B], zielEnde{zi, k.Meter - z.Pos})
		}
	}
	var besteKnoten int32 = -1
	for h.Len() > 0 {
		x := heap.Pop(h).(schritt) // x.d: Kosten bis hier plus Schätzung des Rests
		if x.d >= besteKosten || x.d > obergrenze {
			break
		}
		g := dist[x.knoten]
		if x.d > g+schaetze(x.knoten)+1e-6 {
			continue // veralteter Eintrag
		}
		for _, ze := range zielAn[x.knoten] {
			z := ziel[ze.zi]
			if c := g + ze.weg + fangGewicht*z.Abstand; c < besteKosten {
				besteKosten, besteZiel, besteKnoten = c, ze.zi, x.knoten
				besteWeg = nil
			}
		}
		for _, ki := range n.nach[x.knoten] {
			k := &n.Kanten[ki]
			anders := k.B
			if anders == x.knoten {
				anders = k.A
			}
			if k.A != k.B && ((x.knoten == k.A && !vor_(k)) || (x.knoten == k.B && !rueck(k))) {
				continue // Einbahnstraße in der anderen Richtung
			}
			c := g + k.Meter
			if c > obergrenze {
				continue
			}
			if alt, ok := dist[anders]; !ok || c < alt {
				dist[anders], pred[anders] = c, vor{ki, x.knoten, 0}
				heap.Push(h, schritt{anders, c + schaetze(anders)})
			}
		}
	}
	if besteZiel < 0 {
		return nil, 0, nil, false
	}
	if besteKnoten < 0 { // Start und Ziel auf derselben Kante
		return besteWeg, besteLaenge, []Lauf{{besteLaenge, besteTempo}}, true
	}
	// Verlauf rückwärts zusammensetzen: Ziel-Stück, Kanten bis zum Start-Stück
	z := ziel[besteZiel]
	zk := &n.Kanten[z.Kante]
	endePos := 0.0
	if besteKnoten == zk.B {
		endePos = zk.Meter
	}
	stuecke := [][]Punkt{zk.teil(endePos, z.Pos)}
	laenge := math.Abs(z.Pos - endePos)
	laeufe := []Lauf{{laenge, zk.Tempo}}
	for x := besteKnoten; ; {
		v := pred[x]
		k := &n.Kanten[v.kante]
		if v.von < 0 {
			s := start[v.start]
			pos := 0.0
			if x == k.B {
				pos = k.Meter
			}
			stuecke = append(stuecke, k.teil(s.Pos, pos))
			laenge += math.Abs(pos - s.Pos)
			laeufe = append(laeufe, Lauf{math.Abs(pos - s.Pos), k.Tempo})
			break
		}
		if x == k.B {
			stuecke = append(stuecke, k.teil(0, k.Meter))
		} else {
			stuecke = append(stuecke, k.teil(k.Meter, 0))
		}
		laenge += k.Meter
		laeufe = append(laeufe, Lauf{k.Meter, k.Tempo})
		x = v.von
	}
	slices.Reverse(stuecke)
	slices.Reverse(laeufe)
	var weg []Punkt
	for _, s := range stuecke {
		if len(weg) > 0 && len(s) > 0 && weg[len(weg)-1] == s[0] {
			s = s[1:]
		}
		weg = append(weg, s...)
	}
	if laenge > grenze {
		return nil, 0, nil, false
	}
	return weg, laenge, laeufe, true
}

// Vereinfache dünnt einen Verlauf aus (Douglas-Peucker): kein Punkt weicht mehr als toleranz Meter ab.
func Vereinfache(p []Punkt, toleranz float64) []Punkt {
	if len(p) < 3 || toleranz <= 0 {
		return slices.Clone(p)
	}
	behalte := make([]bool, len(p))
	behalte[0], behalte[len(p)-1] = true, true
	var teile func(a, b int)
	teile = func(a, b int) {
		if b-a < 2 {
			return
		}
		kx := math.Cos(p[a][0] * math.Pi / 180)
		ax, ay := p[a][1]*kx, p[a][0]
		dx, dy := p[b][1]*kx-ax, p[b][0]-ay
		l := math.Hypot(dx, dy)
		weit, wi := -1.0, -1
		for i := a + 1; i < b; i++ {
			px, py := p[i][1]*kx-ax, p[i][0]-ay
			d := math.Hypot(px, py)
			if l > 0 {
				d = math.Abs(px*dy-py*dx) / l
			}
			if d > weit {
				weit, wi = d, i
			}
		}
		if weit*111_320 > toleranz {
			behalte[wi] = true
			teile(a, wi)
			teile(wi, b)
		}
	}
	teile(0, len(p)-1)
	aus := make([]Punkt, 0, len(p)/4+2)
	for i, ja := range behalte {
		if ja {
			aus = append(aus, p[i])
		}
	}
	return aus
}
