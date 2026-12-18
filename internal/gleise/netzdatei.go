package gleise

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/klauspost/compress/zstd"
)

// NetzQuelle nennt einen OSM-Auszug, aus dem das gespeicherte Netz stammt, und wann er geladen wurde.
type NetzQuelle struct {
	URL     string
	Geladen time.Time
}

// netzDatei ist die gespeicherte Form des Gleisnetzes: Koordinaten als float32 (rund 1 m), ohne Raster.
type netzDatei struct {
	Fassung     int // 0 bei Netzen ohne Tempo
	Stand       time.Time
	Schluessel  string // leer bei Netzen von vor dem Merkmal: railway
	Arten       []string
	OhneService []string
	Quellen     []NetzQuelle
	Knoten      [][2]float32
	Kanten      []netzKante
}

type netzKante struct {
	A, B     int32
	Art      uint8
	Tempo    uint8
	Richtung uint8
	Punkte   [][2]float32
}

// SchreibeNetz speichert das Gleisnetz zstd-gepackt; so braucht ein neuer Fahrplan die OSM-Auszüge nicht.
func SchreibeNetz(pfad string, n *Netz, f Filter, quellen []NetzQuelle) error {
	return schreibeNetz(pfad, n, f, quellen, NetzFassung)
}

func schreibeNetz(pfad string, n *Netz, f Filter, quellen []NetzQuelle, fassung int) error {
	d := netzDatei{Fassung: fassung, Stand: n.Stand, Schluessel: f.Schluessel, Arten: n.Arten, OhneService: f.OhneService, Quellen: quellen,
		Knoten: make([][2]float32, len(n.Knoten)), Kanten: make([]netzKante, len(n.Kanten))}
	for i, p := range n.Knoten {
		d.Knoten[i] = [2]float32{float32(p[0]), float32(p[1])}
	}
	for i, k := range n.Kanten {
		nk := netzKante{A: k.A, B: k.B, Art: k.Art, Tempo: k.Tempo, Richtung: k.Richtung, Punkte: make([][2]float32, len(k.Punkte))}
		for j, p := range k.Punkte {
			nk.Punkte[j] = [2]float32{float32(p[0]), float32(p[1])}
		}
		d.Kanten[i] = nk
	}
	if err := os.MkdirAll(filepath.Dir(pfad), 0o755); err != nil {
		return err
	}
	tmp := pfad + ".neu"
	datei, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("Das Gleisnetz lässt sich nicht speichern (%s): %w", tmp, err)
	}
	z, err := zstd.NewWriter(datei, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	if err != nil {
		datei.Close()
		return err
	}
	if err := gob.NewEncoder(z).Encode(&d); err != nil {
		z.Close()
		datei.Close()
		return err
	}
	if err := z.Close(); err != nil {
		datei.Close()
		return err
	}
	if err := datei.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, pfad)
}

// LiesNetz lädt ein gespeichertes Gleisnetz. Passt der Filter nicht (andere Gleisarten), liefert es einen Fehler:
// dann muss das Netz neu aus den Auszügen gelesen werden. zelleMeter wie bei LiesDateien.
func LiesNetz(pfad string, f Filter, zelleMeter float64) (*Netz, []NetzQuelle, error) {
	datei, err := os.Open(pfad)
	if err != nil {
		return nil, nil, err
	}
	defer datei.Close()
	z, err := zstd.NewReader(datei)
	if err != nil {
		return nil, nil, err
	}
	defer z.Close()
	var d netzDatei
	if err := gob.NewDecoder(z).Decode(&d); err != nil {
		return nil, nil, fmt.Errorf("Das gespeicherte Gleisnetz %s ist nicht lesbar: %w", pfad, err)
	}
	if d.Fassung < netzFassungFuer(f) {
		return nil, nil, fmt.Errorf("Das gespeicherte Netz %s hat Fassung %d statt %d (ohne Tempo oder Einbahnstraßen); es wird neu aus den Auszügen gelesen", pfad, d.Fassung, netzFassungFuer(f))
	}
	if !slices.Equal(d.Arten, f.Arten) || !slices.Equal(d.OhneService, f.OhneService) || (Filter{Schluessel: d.Schluessel}).schluessel() != f.schluessel() {
		return nil, nil, fmt.Errorf("Das gespeicherte Netz passt nicht zu schluessel, arten und ohne_service")
	}
	n := &Netz{Stand: d.Stand, Arten: d.Arten, Knoten: make([]Punkt, len(d.Knoten)), nach: make([][]int32, len(d.Knoten))}
	for i, p := range d.Knoten {
		n.Knoten[i] = Punkt{float64(p[0]), float64(p[1])}
	}
	for _, k := range d.Kanten {
		punkte := make([]Punkt, len(k.Punkte))
		for j, p := range k.Punkte {
			punkte[j] = Punkt{float64(p[0]), float64(p[1])}
		}
		if n.fuegeKante(k.A, k.B, punkte, k.Art, k.Tempo) {
			n.Kanten[len(n.Kanten)-1].Richtung = k.Richtung
		}
	}
	n.baueRaster(zelleMeter)
	return n, d.Quellen, nil
}
