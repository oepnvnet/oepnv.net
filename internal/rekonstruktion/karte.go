package rekonstruktion

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Verkehrsklasse fasst route_type für die Karte zusammen: zug, sbahn, stadtbahn, bus, faehre, sonst.
func Verkehrsklasse(typ uint16) string {
	switch Verkehrsmittel(typ) {
	case "Zug":
		return "zug"
	case "S-Bahn":
		return "sbahn"
	case "U-Bahn", "Straßenbahn":
		return "stadtbahn"
	case "Bus", "O-Bus", "Rufbus":
		return "bus"
	case "Fähre":
		return "faehre"
	}
	return "sonst"
}

// klassenBit: Verkehrsklasse als Bit in der Reihenfolge von alleKlassen (Antworten der Karte).
func klassenBit(k string) uint8 {
	for i, x := range alleKlassen {
		if x == k {
			return 1 << i
		}
	}
	return 0
}

// kartenOrt ist ein Bahnhof oder Halt der Karte; Bahnsteige zählen zu ihrer Station. n zählt alle bedienten
// Halte, echt die mit Echtzeit; summe und max stammen nur aus Halten mit Echtzeit (Fahrplanzeiten ohne
// Echtzeit zählten sonst als pünktlich).
type kartenHalt struct {
	n, ausfall, echt int32
	summe            int64
	max              int64
	klassen          uint8
}

type kartenKante struct {
	n                 int32
	zuwachs, verspaet int64
	klassen           uint8
	linien            map[int32]int32 // Linie → Fahrten
}

// Kartenlage ist die Verspätungslage aller Halte und Abschnitte in einem Zeitfenster.
type Kartenlage struct {
	p      *Fahrplan
	netz   *Streckennetz
	gleis  *gleisStrecken
	halte  map[int32]*kartenHalt
	kanten map[[2]int32]*kartenKante
}

type kartenSchluessel struct {
	zeit    int64
	ist     bool
	verkehr string
}

type kartenSpeicher struct {
	mu    sync.Mutex
	p     *Fahrplan
	netz  *Streckennetz
	gleis *gleisStrecken
	lagen map[kartenSchluessel]*Kartenlage
	reihe []kartenSchluessel
}

// streckennetz liefert das Netz des Fahrplans, einmal je Fahrplan gebaut.
func (a *Auskunft) streckennetz(p *Fahrplan) *Streckennetz {
	a.karte.mu.Lock()
	defer a.karte.mu.Unlock()
	if a.karte.p != p {
		a.karte.p, a.karte.lagen, a.karte.reihe, a.karte.netz = p, map[kartenSchluessel]*Kartenlage{}, nil, nil
	}
	if a.karte.netz == nil && len(a.e.KarteStreckeKlassen) > 0 {
		a.karte.netz = NeuesStreckennetz(p, a.e.KarteStreckeKlassen, float64(a.e.KarteStreckeAb), a.e.KarteStreckeUmweg)
	}
	return a.karte.netz
}

// ort liefert die Station eines Halts, sonst den Halt selbst.
func ort(p *Fahrplan, h int32) int32 {
	if s := p.Halte[h].Station; s >= 0 {
		return s
	}
	return h
}

// kartenTage liefert die Betriebstage, deren Fahrten das Fenster um t erreichen können. Andere Tage
// lädt die Karte gar nicht erst.
func (a *Auskunft) kartenTage(p *Fahrplan, t time.Time) []Datum {
	halb := int64(a.e.KarteFenster.D().Seconds() / 2)
	von, bis := t.Unix()-halb, t.Unix()+halb
	puffer := int64(a.e.VerspaetungPuffer.D().Seconds())
	frueh, spaet := p.Zeitraum()
	d := DatumAus(t.In(a.zone))
	var tage []Datum
	for tag := d - 1; tag <= d+1; tag++ {
		if b := tag.Basis(p.Zone); b+int64(spaet)+puffer >= von && b+int64(frueh)-puffer <= bis {
			tage = append(tage, tag)
		}
	}
	return tage
}

// kartenFahrten ruft f für jede Fahrt im Fenster auf, die zu den gewählten Verkehrsklassen passt.
// Mit arbeiter > 1 laufen die Aufrufe auf so vielen Goroutinen; w ist die Nummer der Goroutine,
// damit f ohne Sperren je Goroutine eigene Ergebnisse sammeln kann.
func (a *Auskunft) kartenFahrten(ctx context.Context, p *Fahrplan, t time.Time, ist bool, verkehr map[string]bool, arbeiter int, f func(w int, basis int64, fahrt int32, l *Lage, von, bis int64)) error {
	halb := int64(a.e.KarteFenster.D().Seconds() / 2)
	von, bis := t.Unix()-halb, t.Unix()+halb
	wissen := uint32(t.Unix())
	if ist {
		wissen = Ist
	}
	puffer := int64(a.e.VerspaetungPuffer.D().Seconds())
	type kandidat struct {
		basis int64
		fahrt int32
		z     *Zeitleiste
	}
	var liste []kandidat
	for _, tag := range a.kartenTage(p, t) {
		z, err := a.tag(ctx, p, tag)
		if err != nil {
			return err
		}
		basis := tag.Basis(p.Zone)
		fahrten := p.Aktiv(tag)
		if idx := p.index(); idx != nil { // nur Fahrten, die im Fenster unterwegs sein können; Reihenfolge wie Aktiv
			kandidaten := ordneTagFahrten(idx.fahrtenImFenster(p, tag, basis, von, bis, puffer, p.aktivBits(tag), z.HatEchtzeit, nil, nil))
			fahrten = make([]int32, len(kandidaten))
			for i, k := range kandidaten {
				fahrten[i] = k.fahrt
			}
		}
		for _, fahrt := range fahrten {
			if !verkehr[Verkehrsklasse(p.Linien[p.Fahrten[fahrt].Linie].Typ)] || p.Fahrten[fahrt].OhneSollzeiten {
				continue
			}
			erste, letzte := p.Spanne(fahrt)
			if basis+int64(letzte)+puffer < von || basis+int64(erste)-puffer > bis {
				continue
			}
			liste = append(liste, kandidat{basis, fahrt, z})
		}
	}
	arbeiter = max(1, min(arbeiter, len(liste)))
	var wg sync.WaitGroup
	for w := 0; w < arbeiter; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			var l Lage
			for i := w; i < len(liste); i += arbeiter { // verschränkt: Tage und Linien verteilen sich gleichmäßig
				k := liste[i]
				k.z.Lage(p, k.fahrt, k.basis, wissen, &l)
				f(w, k.basis, k.fahrt, &l, von, bis)
			}
		}(w)
	}
	wg.Wait()
	return ctx.Err()
}

// Kartenlage berechnet die Lage für einen Zeitpunkt (zwischengespeichert je Minute).
func (a *Auskunft) Kartenlage(ctx context.Context, t time.Time, ist bool, verkehr map[string]bool) (*Kartenlage, error) {
	a.mu.RLock()
	p := a.p
	a.mu.RUnlock()
	if p == nil {
		return nil, ErrNichtBereit
	}
	var namen []string
	for k, ja := range verkehr {
		if ja {
			namen = append(namen, k)
		}
	}
	sort.Strings(namen)
	sch := kartenSchluessel{t.Unix() / 60, ist, strings.Join(namen, ",")}
	netz := a.streckennetz(p)
	gleis := a.gleisStreckenVon(p)
	a.karte.mu.Lock()
	if a.karte.p == p {
		if k, ok := a.karte.lagen[sch]; ok {
			a.karte.mu.Unlock()
			speicherKarte.Zugriff(true)
			return k, nil
		}
	} else {
		a.karte.p, a.karte.lagen, a.karte.reihe, a.karte.netz = p, map[kartenSchluessel]*Kartenlage{}, nil, nil
	}
	a.karte.mu.Unlock()
	speicherKarte.Zugriff(false)

	arbeiter := max(1, a.e.KarteRechenkerne)
	teile := make([]*Kartenlage, arbeiter)
	for i := range teile {
		teile[i] = &Kartenlage{p: p, netz: netz, gleis: gleis, halte: map[int32]*kartenHalt{}, kanten: map[[2]int32]*kartenKante{}}
	}
	err := a.kartenFahrten(ctx, p, t, ist, verkehr, arbeiter, func(w int, basis int64, fahrt int32, l *Lage, von, bis int64) {
		k := teile[w]
		s := p.Start[fahrt]
		klasse := klassenBit(Verkehrsklasse(p.Linien[p.Fahrten[fahrt].Linie].Typ))
		vorher := -1
		for i := range l.Bedient {
			h := ort(p, p.HaltIdx[s+int32(i)])
			sollAn := basis + int64(p.An[s+int32(i)])
			if sollAn >= von && sollAn <= bis {
				kh := k.halte[h]
				if kh == nil {
					kh = &kartenHalt{}
					k.halte[h] = kh
				}
				kh.klassen |= klasse
				if !l.Bedient[i] {
					kh.ausfall++
				} else {
					kh.n++
					if l.Echtzeit {
						v := l.An[i] - sollAn
						kh.echt++
						kh.summe += v
						kh.max = max(kh.max, v)
					}
				}
			}
			if !l.Bedient[i] {
				continue
			}
			if l.Echtzeit && vorher >= 0 && l.Ab[vorher] >= von && l.Ab[vorher] <= bis { // Abschnitte nur mit Echtzeit
				hv := ort(p, p.HaltIdx[s+int32(vorher)])
				if hv != h {
					sch := [2]int32{min(hv, h), max(hv, h)}
					kk := k.kanten[sch]
					if kk == nil {
						kk = &kartenKante{linien: map[int32]int32{}}
						k.kanten[sch] = kk
					}
					kk.linien[p.Fahrten[fahrt].Linie]++
					an := l.An[i] - sollAn
					ab := l.Ab[vorher] - (basis + int64(p.Ab[s+int32(vorher)]))
					kk.n++
					kk.zuwachs += an - ab
					kk.verspaet += an
					kk.klassen |= klasse
				}
			}
			vorher = i
		}
	})
	if err != nil {
		return nil, err
	}
	k := teile[0]
	for _, t := range teile[1:] {
		k.fuegeHinzu(t)
	}
	a.karte.mu.Lock()
	a.karte.lagen[sch] = k
	a.karte.reihe = append(a.karte.reihe, sch)
	for len(a.karte.reihe) > a.e.KarteZwischenspeicher {
		delete(a.karte.lagen, a.karte.reihe[0])
		a.karte.reihe = a.karte.reihe[1:]
	}
	a.karte.mu.Unlock()
	return k, nil
}

// fuegeHinzu zählt eine Teil-Lage (andere Fahrten desselben Zeitpunkts) dazu.
func (k *Kartenlage) fuegeHinzu(t *Kartenlage) {
	for h, x := range t.halte {
		y := k.halte[h]
		if y == nil {
			k.halte[h] = x
			continue
		}
		y.n, y.ausfall, y.echt, y.summe = y.n+x.n, y.ausfall+x.ausfall, y.echt+x.echt, y.summe+x.summe
		y.max, y.klassen = max(y.max, x.max), y.klassen|x.klassen
	}
	for s, x := range t.kanten {
		y := k.kanten[s]
		if y == nil {
			k.kanten[s] = x
			continue
		}
		y.n, y.zuwachs, y.verspaet, y.klassen = y.n+x.n, y.zuwachs+x.zuwachs, y.verspaet+x.verspaet, y.klassen|x.klassen
		for l, c := range x.linien {
			y.linien[l] += c
		}
	}
}

func imRahmen(h Halt, r [4]float64) bool {
	return h.Lon >= r[0] && h.Lat >= r[1] && h.Lon <= r[2] && h.Lat <= r[3]
}

func klassenText(bits uint8) string {
	var k []string
	for i, x := range alleKlassen {
		if bits&(1<<i) != 0 {
			k = append(k, x)
		}
	}
	return strings.Join(k, ",")
}

func runde(v float64) float64 { return float64(int64(v*10+0.5*sign(v))) / 10 }

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// GeoJSON liefert Bahnhöfe und Abschnitte im Rahmen (w, s, o, n) als zwei FeatureCollections,
// jeweils höchstens grenze Objekte, die mit den meisten Fahrten zuerst. Abschnitte folgen den Gleisen
// (Streckendatei, Stufe stufe), sonst den Bahnhöfen auf dem Weg.
func (k *Kartenlage) GeoJSON(rahmen [4]float64, grenze int, stufe int) (map[string]any, map[string]any, int, int) {
	type hEintrag struct {
		h int32
		x *kartenHalt
	}
	var hs []hEintrag
	for h, x := range k.halte {
		if imRahmen(k.p.Halte[h], rahmen) {
			hs = append(hs, hEintrag{h, x})
		}
	}
	slices.SortFunc(hs, func(a, b hEintrag) int { return int((b.x.n + b.x.ausfall) - (a.x.n + a.x.ausfall)) })
	alleH := len(hs)
	if len(hs) > grenze {
		hs = hs[:grenze]
	}
	halte := make([]any, 0, len(hs))
	for _, e := range hs {
		h := k.p.Halte[e.h]
		mittel, anteil := 0.0, 0.0
		if e.x.echt > 0 {
			mittel = float64(e.x.summe) / float64(e.x.echt) / 60
		}
		if e.x.n > 0 {
			anteil = float64(e.x.echt) / float64(e.x.n)
		}
		// kurze Schlüssel (Legende in /karte/konfig unter "schluessel"); Namen holt die Seite per Klick
		halte = append(halte, map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": []float64{rundeGrad(h.Lon), rundeGrad(h.Lat)}},
			"properties": map[string]any{"i": h.ID, "n": e.x.n, "a": e.x.ausfall, "m": runde(mittel), "x": runde(float64(e.x.max) / 60),
				"e": runde(anteil * 100), "k": e.x.klassen}})
	}
	type kEintrag struct {
		s [2]int32
		x *kartenKante
	}
	var ks []kEintrag
	for s, x := range k.kanten {
		if imRahmen(k.p.Halte[s[0]], rahmen) || imRahmen(k.p.Halte[s[1]], rahmen) {
			ks = append(ks, kEintrag{s, x})
		}
	}
	slices.SortFunc(ks, func(a, b kEintrag) int { return int(b.x.n - a.x.n) })
	alleK := len(ks)
	if len(ks) > grenze {
		ks = ks[:grenze]
	}
	kanten := make([]any, 0, len(ks))
	for _, e := range ks {
		von, nach := e.s[0], e.s[1]
		if k.p.Halte[von].Lon > k.p.Halte[nach].Lon { // von West nach Ost: der seitliche Versatz liegt für alle auf derselben Seite
			von, nach = nach, von
		}
		weg := k.netz.Weg(von, nach)
		var punkte [][]float64
		if g := k.gleis.gleisVerlauf(von, nach, stufe); g != nil {
			punkte = make([][]float64, len(g))
			for i, x := range g {
				punkte[i] = []float64{x[0], x[1]}
			}
		} else {
			for _, h := range append(append([]int32{von}, weg...), nach) {
				punkte = append(punkte, []float64{rundeGrad(k.p.Halte[h].Lon), rundeGrad(k.p.Halte[h].Lat)})
			}
		}
		ids := make([]string, 0, len(weg))
		for _, h := range weg {
			ids = append(ids, k.p.Halte[h].ID)
		}
		a, b := k.p.Halte[von], k.p.Halte[nach]
		// u: Zahl der Bahnhöfe, die die Fahrten ohne Halt durchfahren; p: ihre Kennungen
		kanten = append(kanten, map[string]any{"type": "Feature", "geometry": map[string]any{"type": "LineString", "coordinates": punkte},
			"properties": map[string]any{"v": a.ID, "w": b.ID, "n": e.x.n, "z": runde(float64(e.x.zuwachs) / float64(e.x.n) / 60),
				"d": runde(float64(e.x.verspaet) / float64(e.x.n) / 60), "k": e.x.klassen, "u": len(weg), "p": strings.Join(ids, ","), "l": k.linienText(e.x.linien), "g": k.gleis.gleisVerlauf(von, nach, stufe) != nil}})
	}
	return map[string]any{"type": "FeatureCollection", "features": halte}, map[string]any{"type": "FeatureCollection", "features": kanten}, alleH, alleK
}

// HaltFahrt ist eine Fahrt an einem Bahnhof im Zeitfenster der Karte.
type HaltFahrt struct {
	Soll        time.Time  `json:"soll"`
	Ist         *time.Time `json:"ist,omitempty"`
	Verspaetung *float64   `json:"verspaetung_min,omitempty"`
	Linie       string     `json:"linie"`
	Richtung    string     `json:"richtung"`
	Verkehr     string     `json:"verkehr"`
	Halt        string     `json:"halt"`
	Status      string     `json:"status"` // planmäßig, ausgefallen, ohne Echtzeit
	// Durchfahrt: die Fahrt hält hier nicht; Soll und Ist sind nach dem Weg zwischen den Nachbarhalten geschätzt
	Durchfahrt bool `json:"durchfahrt,omitempty"`
}

// HaltFahrten liefert die Fahrten an einem Bahnhof (Station mit Bahnsteigen) im Zeitfenster.
func (a *Auskunft) HaltFahrten(ctx context.Context, id string, t time.Time, ist bool, verkehr map[string]bool) (string, []HaltFahrt, error) {
	a.mu.RLock()
	p := a.p
	a.mu.RUnlock()
	if p == nil {
		return "", nil, ErrNichtBereit
	}
	ziel, ok := p.HaltNach[id]
	if !ok {
		return "", nil, EingabeFehler{fmt.Errorf("Halt %q ist im Fahrplan unbekannt.", id)}
	}
	var liste []HaltFahrt
	netz := a.streckennetz(p)
	zh := p.Halte[ziel]
	err := a.kartenFahrten(ctx, p, t, ist, verkehr, 1, func(_ int, basis int64, fahrt int32, l *Lage, von, bis int64) {
		s, e := p.Positionen(fahrt)
		if netz != nil {
			if x, ok := durchfahrt(p, netz, zh, ziel, fahrt, l, basis, von, bis); ok {
				x.Soll = x.Soll.In(a.zone)
				if x.Ist != nil {
					it := x.Ist.In(a.zone)
					x.Ist = &it
				}
				liste = append(liste, x)
			}
		}
		for i := range l.Bedient {
			h := p.HaltIdx[s+int32(i)]
			if ort(p, h) != ziel {
				continue
			}
			soll := basis + int64(p.Ab[s+int32(i)])
			if s+int32(i) == e-1 {
				soll = basis + int64(p.An[s+int32(i)])
			}
			if soll < von || soll > bis {
				continue
			}
			f := p.Fahrten[fahrt]
			x := HaltFahrt{Soll: time.Unix(soll, 0).In(a.zone), Linie: p.Linien[f.Linie].Name, Richtung: p.Halte[p.HaltIdx[e-1]].Name,
				Verkehr: Verkehrsklasse(p.Linien[f.Linie].Typ), Halt: p.Halte[h].Name, Status: "planmäßig"}
			switch {
			case !l.Bedient[i]:
				x.Status = "ausgefallen"
			case !l.Echtzeit:
				x.Status = "ohne Echtzeit"
			}
			if l.Bedient[i] {
				istZeit := l.Ab[i]
				if s+int32(i) == e-1 {
					istZeit = l.An[i]
				}
				it := time.Unix(istZeit, 0).In(a.zone)
				v := runde(float64(istZeit-soll) / 60)
				x.Ist, x.Verspaetung = &it, &v
			}
			liste = append(liste, x)
		}
	})
	sort.Slice(liste, func(i, j int) bool { return liste[i].Soll.Before(liste[j].Soll) })
	return p.Halte[ziel].Name, liste, err
}

// durchfahrt prüft, ob die Fahrt den Bahnhof ziel zwischen zwei Halten ohne Halt durchfährt, und schätzt die
// Zeit nach dem Anteil des Wegs. Nur Abschnitte, deren Umweg über ziel die Grenze des Netzes einhält.
func durchfahrt(p *Fahrplan, netz *Streckennetz, zh Halt, ziel, fahrt int32, l *Lage, basis, von, bis int64) (HaltFahrt, bool) {
	s, e := p.Positionen(fahrt)
	for i := 1; i < len(l.Bedient); i++ {
		vorher := i - 1
		{
			x, y := ort(p, p.HaltIdx[s+int32(vorher)]), ort(p, p.HaltIdx[s+int32(i)])
			if x != ziel && y != ziel {
				hx, hy := p.Halte[x], p.Halte[y]
				luft := entfernung(hx.Lat, hx.Lon, hy.Lat, hy.Lon)
				if luft >= netz.ab && entfernung(hx.Lat, hx.Lon, zh.Lat, zh.Lon)+entfernung(zh.Lat, zh.Lon, hy.Lat, hy.Lon) <= luft*netz.umweg {
					weg := netz.Weg(x, y)
					if k := slices.Index(weg, ziel); k >= 0 {
						kette := append(append([]int32{x}, weg...), y)
						var gesamt, bisZiel float64
						for j := 1; j < len(kette); j++ {
							m := netz.meter(kette[j-1], kette[j])
							gesamt += m
							if j <= k+1 {
								bisZiel += m
							}
						}
						anteil := bisZiel / max(gesamt, 1)
						sollAb, sollAn := basis+int64(p.Ab[s+int32(vorher)]), basis+int64(p.An[s+int32(i)])
						soll := sollAb + int64(anteil*float64(sollAn-sollAb))
						if soll < von || soll > bis {
							return HaltFahrt{}, false
						}
						f := p.Fahrten[fahrt]
						h := HaltFahrt{Soll: time.Unix(soll, 0), Linie: p.Linien[f.Linie].Name, Richtung: p.Halte[p.HaltIdx[e-1]].Name,
							Verkehr: Verkehrsklasse(p.Linien[f.Linie].Typ), Status: "Durchfahrt", Durchfahrt: true}
						if !l.Bedient[vorher] || !l.Bedient[i] {
							h.Status = "ausgefallen"
						} else if l.Echtzeit {
							ist := l.Ab[vorher] + int64(anteil*float64(l.An[i]-l.Ab[vorher]))
							it := time.Unix(ist, 0)
							v := runde(float64(ist-soll) / 60)
							h.Ist, h.Verspaetung = &it, &v
						}
						return h, true
					}
				}
			}
		}
	}
	return HaltFahrt{}, false
}

// linienText nennt die häufigsten Linien eines Abschnitts (höchstens drei, nach Fahrten), etwa „ICE 23 · IC 26“.
func (k *Kartenlage) linienText(linien map[int32]int32) string {
	l := make([]int32, 0, len(linien))
	for x := range linien {
		l = append(l, x)
	}
	slices.SortFunc(l, func(a, b int32) int {
		if linien[a] != linien[b] {
			return int(linien[b] - linien[a])
		}
		return strings.Compare(k.p.Linien[a].Name, k.p.Linien[b].Name)
	})
	var namen []string
	for _, x := range l {
		if n := k.p.Linien[x].Name; n != "" && !slices.Contains(namen, n) && len(namen) < 3 {
			namen = append(namen, n)
		}
	}
	return strings.Join(namen, " · ")
}
