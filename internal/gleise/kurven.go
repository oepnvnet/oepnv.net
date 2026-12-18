package gleise

import (
	"math"
	"slices"
)

// Kurven: In engen Kurven fährt ein Fahrzeug langsamer, als das Tempo der Straße erlaubt, so dass die Querbeschleunigung
// a_quer = v²/r angenehm bleibt: v = sqrt(a_quer · r). Den Halbmesser r liest LegeKurven aus dem vollen Verlauf von
// OpenStreetMap (nicht aus einer vereinfachten Stufe), so bewegt sich ein Fahrzeug in jeder Zoomstufe gleich. Die
// Grenzen gehen als eigene, kürzere Läufe in tempo.

// KurvenRegel beschreibt, wie ein Netz Kurven liest.
type KurvenRegel struct {
	AQuer       float64 // m/s², angenehme Querbeschleunigung
	Fenster     float64 // Meter vor und hinter jeder Stelle, aus denen die Kurve gelesen wird
	MinWinkel   float64 // Grad: kleinere Richtungswechsel über das Fenster zählen nicht (Unruhe der Punkte)
	MinHalbmess float64 // Meter: enger fährt das Fahrzeug nicht (eine Ecke in OpenStreetMap ist ein Punkt, der Bus fährt einen Bogen)
}

// Regeln der beiden Netze. Busse 1,2 m/s²: Ein Bus biegt an einer Kreuzung (kleinster Halbmesser 14 m) mit 15 km/h ab und fährt durch einen Kreisverkehr von 15 bis 20 m Halbmesser mit 15 bis 18 km/h.
// Gleise 0,8 m/s²: Eine Datei dient Straßenbahnen (angenehm 0,8 bis 1,0) und Zügen (0,65 bis 0,85); 0,8 liegt in
// beiden Bereichen. Eine Tramkurve von 25 m fährt sie mit 16 km/h. Bögen über rund 190 m sieht das Fenster nicht (unter 6° auf
// 20 m); dort gilt maxspeed, bei Gleisen mit Überhöhung.
var (
	KurvenStrasse = KurvenRegel{AQuer: 1.2, Fenster: 20, MinWinkel: 6, MinHalbmess: 14}
	KurvenGleis   = KurvenRegel{AQuer: 0.8, Fenster: 20, MinWinkel: 6, MinHalbmess: 18}
)

// kurvenSchritt: so dicht wird der Verlauf für die Kurven neu abgetastet (Meter).
const kurvenSchritt = 2.0

// Kurve ist ein Stück des Wegs (Meter ab Anfang), das höchstens Kmh schnell befahren wird.
type Kurve struct {
	Von, Bis float64
	Kmh      float64
}

// Kurven liest die engen Kurven eines Verlaufs. Der Verlauf wird alle kurvenSchritt Meter abgetastet; an jeder Stelle
// gibt der Kreis durch die Punkte Fenster Meter davor und danach den Halbmesser. Richtungswechsel unter MinWinkel zählen
// nicht, so machen einzelne unruhige Punkte keine Kurve. Eine Kurve ist der zusammenhängende Teil, in dem die Grenze
// höchstens 30 % über ihrem kleinsten Wert liegt; sie gilt dort mit dem kleinsten Wert.
func (r KurvenRegel) Kurven(weg []Punkt) []Kurve {
	if len(weg) < 3 || r.AQuer <= 0 || r.Fenster <= 0 {
		return nil
	}
	kum := make([]float64, len(weg))
	for i := 1; i < len(weg); i++ {
		kum[i] = kum[i-1] + Meter(weg[i-1], weg[i])
	}
	laenge := kum[len(kum)-1]
	if laenge < 2*r.Fenster {
		return nil
	}
	// in einer örtlichen Ebene in Metern
	kx := math.Cos(weg[0][0]*math.Pi/180) * 111_320
	const ky = 110_574.0
	j := 0
	stelle := func(s float64) (float64, float64) {
		for j > 0 && kum[j] > s {
			j--
		}
		for j < len(kum)-2 && kum[j+1] < s {
			j++
		}
		t := 0.0
		if d := kum[j+1] - kum[j]; d > 0 {
			t = math.Max(0, math.Min(1, (s-kum[j])/d))
		}
		a, b := weg[j], weg[j+1]
		return (a[1] + t*(b[1]-a[1])) * kx, (a[0] + t*(b[0]-a[0])) * ky
	}
	n := int(laenge / kurvenSchritt)
	grenze := make([]float64, n+1) // km/h, +Inf ohne Kurve
	minWinkel := r.MinWinkel * math.Pi / 180
	// Halbmesser an der Stelle s aus dem Kreis durch s-d, s, s+d; +Inf ohne Kurve. Kleinere Fenster sehen kurze Bögen
	// (Viertel eines Kreisverkehrs), verlangen aber einen größeren Richtungswechsel gegen die Unruhe der Punkte.
	halbmesser := func(s, d float64) float64 {
		if s < d || s > laenge-d {
			return math.Inf(1)
		}
		ax, ay := stelle(s - d)
		bx, by := stelle(s)
		cx, cy := stelle(s + d)
		ux, uy, vx, vy := bx-ax, by-ay, cx-bx, cy-by
		lu, lv, lw := math.Hypot(ux, uy), math.Hypot(vx, vy), math.Hypot(cx-ax, cy-ay)
		if lu < d/2 || lv < d/2 {
			return math.Inf(1)
		}
		winkel := math.Acos(math.Max(-1, math.Min(1, (ux*vx+uy*vy)/(lu*lv))))
		if winkel < minWinkel*r.Fenster/d {
			return math.Inf(1)
		}
		flaeche := math.Abs(ux*vy-uy*vx) / 2
		if flaeche <= 0 {
			return math.Inf(1)
		}
		return lu * lv * lw / (4 * flaeche)
	}
	for k := range grenze {
		s := float64(k) * kurvenSchritt
		halb := math.Min(halbmesser(s, r.Fenster), halbmesser(s, r.Fenster/2))
		grenze[k] = math.Sqrt(r.AQuer*math.Max(halb, r.MinHalbmess)) * 3.6
	}
	// Kurven: um jedes örtliche Minimum der Teil bis 30 % darüber
	var aus []Kurve
	for k := 0; k <= n; {
		if math.IsInf(grenze[k], 1) {
			k++
			continue
		}
		e := k
		for e <= n && !math.IsInf(grenze[e], 1) {
			e++
		}
		// Abschnitt k..e-1 mit Grenze; darin die Kerne
		tief := slices.Min(grenze[k:e])
		von, bis := -1, -1
		for i := k; i < e; i++ {
			if grenze[i] <= 1.3*tief {
				if von < 0 {
					von = i
				}
				bis = i
			}
		}
		aus = append(aus, Kurve{Von: math.Max(0, float64(von)*kurvenSchritt-kurvenSchritt/2), Bis: math.Min(laenge, float64(bis)*kurvenSchritt+kurvenSchritt/2), Kmh: tief})
		k = e
	}
	return aus
}

// mindestKurve: so lang ist ein Stück mit eigener Geschwindigkeit nach dem Überlagern mindestens (Meter); kürzere
// gehen im langsameren Nachbarn auf.
const mindestKurve = 6.0

// Ueberlagere legt Kurven über Läufe: an jeder Stelle gilt das kleinere aus Lauf und Kurve. Gleiche Geschwindigkeiten
// nacheinander werden zusammengefasst, Stücke unter mindestKurve Metern gehen im langsameren Nachbarn auf.
func Ueberlagere(l []Lauf, kurven []Kurve) []Lauf {
	if len(kurven) == 0 || len(l) == 0 {
		return l
	}
	// Grenzen aller Stücke
	type stueck struct{ von, bis, kmh float64 }
	var basis []stueck
	pos := 0.0
	for _, x := range l {
		basis = append(basis, stueck{pos, pos + x.Meter, float64(x.Kmh)})
		pos += x.Meter
	}
	marken := []float64{0, pos}
	for _, s := range basis {
		marken = append(marken, s.bis)
	}
	for _, k := range kurven {
		marken = append(marken, math.Max(0, math.Min(pos, k.Von)), math.Max(0, math.Min(pos, k.Bis)))
	}
	slices.Sort(marken)
	marken = slices.Compact(marken)
	var aus []Lauf
	for i := 1; i < len(marken); i++ {
		a, b := marken[i-1], marken[i]
		if b-a <= 0 {
			continue
		}
		mitte := (a + b) / 2
		v := math.Inf(1)
		for _, s := range basis {
			if mitte >= s.von && mitte < s.bis {
				v = s.kmh
			}
		}
		for _, k := range kurven {
			if mitte >= k.Von && mitte < k.Bis {
				v = math.Min(v, k.Kmh)
			}
		}
		kmh := uint8(max(1, min(255, math.Floor(v))))
		if n := len(aus); n > 0 && aus[n-1].Kmh == kmh {
			aus[n-1].Meter += b - a
			continue
		}
		aus = append(aus, Lauf{b - a, kmh})
	}
	// kurze Stücke im langsameren Nachbarn
	for len(aus) > 1 {
		k := -1
		for i, x := range aus {
			if x.Meter < mindestKurve && (k < 0 || x.Meter < aus[k].Meter) {
				k = i
			}
		}
		if k < 0 {
			break
		}
		j := k - 1
		if j < 0 || (k+1 < len(aus) && aus[k+1].Kmh < aus[j].Kmh) {
			j = k + 1
		}
		aus[j].Meter += aus[k].Meter
		aus = append(aus[:k], aus[k+1:]...)
		zus := aus[:0]
		for _, x := range aus {
			if n := len(zus); n > 0 && zus[n-1].Kmh == x.Kmh {
				zus[n-1].Meter += x.Meter
				continue
			}
			zus = append(zus, x)
		}
		aus = zus
	}
	return aus
}
