package rekonstruktion

// Messung der Fahrzeugkarte auf aufgenommenen Daten (FS_AUFNAHME, siehe aufnahme_bench_test.go). Mit GOMAXPROCS=2 wie
// beim zweiten Stapel:
//
//	GOMAXPROCS=2 FS_AUFNAHME=C:/aufnahme go test -run TestAufnahmeFahrzeuge -v ./internal/rekonstruktion

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
)

func heapMB() float64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapAlloc) / (1 << 20)
}

func gepackt(b []byte) (int, int) {
	var g bytes.Buffer
	w, _ := gzip.NewWriterLevel(&g, gzip.DefaultCompression)
	w.Write(b)
	w.Close()
	z, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	return g.Len(), len(z.EncodeAll(b, nil))
}

// kachelnIm liefert die Kacheln der Zoomstufe z, die den Rahmen (w, s, o, n) bedecken.
func kachelnIm(z int, r [4]float64) [][2]int {
	x0, y0 := kachelXY(z, r[3], r[0])
	x1, y1 := kachelXY(z, r[1], r[2])
	var aus [][2]int
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			aus = append(aus, [2]int{x, y})
		}
	}
	return aus
}

func TestAufnahmeFahrzeuge(t *testing.T) {
	a := aufnahmeAuskunft(t)
	ctx := context.Background()
	p := a.p
	vorher := heapMB()
	beginn := time.Now()
	a.fahrzeugWegeVon(p)
	nachWegen := heapMB()
	t.Logf("Verläufe gelesen in %.1f s, Heap %.0f → %.0f MB (+%.0f MB), GOMAXPROCS %d", time.Since(beginn).Seconds(), vorher, nachWegen, nachWegen-vorher, runtime.GOMAXPROCS(0))
	for _, zeitpunkt := range []string{"2026-12-15 08:00", "2026-12-15 13:37", "2026-12-15 17:30", "2026-12-15 23:30"} {
		t0 := aufnahmeZeit(t, a, zeitpunkt)
		// erster Stand lädt die Tage; gemessen wird der zweite (ein Takt später)
		if _, err := a.fahrzeugStand(ctx, t0); err != nil {
			t.Fatal(err)
		}
		t1 := t0.Add(30 * time.Second)
		var cpu0, cpu1 runtime.MemStats
		runtime.ReadMemStats(&cpu0)
		x, err := a.fahrzeugStand(ctx, t1)
		if err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&cpu1)
		je := map[string]int{}
		ohne, beine := 0, 0
		for _, f := range x.fz {
			je[Verkehrsklasse(p.Linien[p.Fahrten[f.fahrt].Linie].Typ)]++
			if !f.echtzeit {
				ohne++
			}
			beine += len(f.beine)
		}
		t.Logf("%s: %d Fahrzeuge %v, ohne Echtzeit %d, Abschnitte %d, Rechenzeit %d ms, belegt %.0f MB, Stand ~%.1f MB", zeitpunkt, len(x.fz), je, ohne, beine,
			x.dauer.Milliseconds(), float64(cpu1.TotalAlloc-cpu0.TotalAlloc)/(1<<20), float64(x.bytes())/(1<<20))
		if zeitpunkt != "2026-12-15 08:00" && zeitpunkt != "2026-12-15 17:30" {
			continue
		}
		for _, r := range []struct {
			name   string
			z      int
			rahmen [4]float64
		}{
			{"Hamburg (Zoom 12)", 10, [4]float64{9.85, 53.48, 10.15, 53.63}},
			{"Hessen (Zoom 8)", 8, [4]float64{7.77, 49.39, 10.24, 51.66}},
			{"Deutschland (Zoom 6)", 5, [4]float64{5.87, 47.27, 15.04, 55.06}},
		} {
			var roh, gz, zs, n int
			var dauer time.Duration
			k := kachelnIm(r.z, r.rahmen)
			for _, xy := range k {
				s := time.Now()
				a.fahrzeuge.kacheln.Leere()
				b, err := a.kachel(x, r.z, xy[0], xy[1])
				dauer += time.Since(s)
				if err != nil {
					t.Fatal(err)
				}
				var aus fzKachelAus
				json.Unmarshal(b, &aus)
				n += len(aus.Fahrzeuge)
				g, z := gepackt(b)
				roh, gz, zs = roh+len(b), gz+g, zs+z
			}
			t.Logf("  %s: %d Kacheln z%d, %d Fahrzeuge, %d KB roh, %d KB gzip, %d KB zstd, %d ms", r.name, len(k), r.z, n, roh>>10, gz>>10, zs>>10, dauer.Milliseconds())
		}
	}
	// Plausibilität: fünf Züge mit Echtzeit um 17:30, Lage gegen die erwarteten Zeiten
	x, _ := a.fahrzeugStand(ctx, aufnahmeZeit(t, a, "2026-12-15 17:30"))
	var zuege []*fahrzeug
	for i := range x.fz {
		f := &x.fz[i]
		l := p.Linien[p.Fahrten[f.fahrt].Linie]
		if f.echtzeit && Verkehrsklasse(l.Typ) == "zug" && slices.Contains([]string{"ICE", "IC", "RE"}, a.art(l)) && x.stand > f.beine[0].ab {
			zuege = append(zuege, f)
		}
	}
	for i := 0; i < 5 && i < len(zuege); i++ {
		f := zuege[i*len(zuege)/5]
		b := f.beine[0]
		s := p.Start[f.fahrt]
		von, nach := p.Halte[ort(p, p.HaltIdx[s+b.von])], p.Halte[ort(p, p.HaltIdx[s+b.nach])]
		v, art, _ := x.verlaufPunkte(f, b, len(x.stufen)-1)
		var gesamt, bisHier float64
		for j := 1; j < len(v); j++ {
			gesamt += entfernung(v[j-1][0], v[j-1][1], v[j][0], v[j][1])
		}
		anteil := anteilBei(b, x.stand)
		pt := punktBei(v, anteil)
		bisHier = anteil * gesamt
		zone := a.zone
		t.Logf("%s %s → %s: ab %s (Plan %s), an %s (Plan %s), um %s %.0f %% gefahren = %.1f von %.1f km (%s), Lage %.4f,%.4f; Luftlinie zum letzten Halt %.1f km, zum nächsten %.1f km",
			p.Linien[p.Fahrten[f.fahrt].Linie].Name+" "+ZugNummer(p.Fahrten[f.fahrt].Nummer), von.Name, nach.Name,
			time.Unix(b.ab, 0).In(zone).Format("15:04:05"), time.Unix(b.abSoll, 0).In(zone).Format("15:04"),
			time.Unix(b.an, 0).In(zone).Format("15:04:05"), time.Unix(b.anSoll, 0).In(zone).Format("15:04"),
			time.Unix(x.stand, 0).In(zone).Format("15:04:05"), anteil*100, bisHier/1000, gesamt/1000, art, pt[0], pt[1],
			entfernung(von.Lat, von.Lon, pt[0], pt[1])/1000, entfernung(pt[0], pt[1], nach.Lat, nach.Lon)/1000)
		if math.IsNaN(pt[0]) {
			t.Fatal("Lage NaN")
		}
	}
	fmt.Print()
}
