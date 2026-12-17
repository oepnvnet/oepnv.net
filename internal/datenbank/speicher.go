package datenbank

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Speicher ist ein Ziel im Arbeitsspeicher, für Tests und Probeläufe.
type Speicher struct {
	mu     sync.Mutex
	Zeilen Zeilen
	stand  map[string]struct {
		tag time.Time
		nr  uint64
	}
}

func NeuerSpeicher() *Speicher {
	return &Speicher{Zeilen: Zeilen{}, stand: map[string]struct {
		tag time.Time
		nr  uint64
	}{}}
}

func (s *Speicher) Schreibe(_ context.Context, tabelle string, zeilen [][]any) error {
	spalten, ok := Spalten[tabelle]
	if !ok {
		return fmt.Errorf("Tabelle %s ist unbekannt", tabelle)
	}
	for _, z := range zeilen {
		if len(z) != len(spalten) {
			return fmt.Errorf("Tabelle %s: Zeile mit %d Werten, erwartet %d", tabelle, len(z), len(spalten))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Zeilen[tabelle] = append(s.Zeilen[tabelle], zeilen...)
	return nil
}

func (s *Speicher) Stand(_ context.Context, quelle string) (time.Time, uint64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.stand[quelle]
	return st.tag, st.nr, ok, nil
}

func (s *Speicher) SetzeStand(_ context.Context, quelle string, tag time.Time, nr uint64, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stand[quelle] = struct {
		tag time.Time
		nr  uint64
	}{tag, nr}
	return nil
}

// Anzahl liefert die Zahl der Zeilen einer Tabelle.
func (s *Speicher) Anzahl(tabelle string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Zeilen[tabelle])
}

// GTFSVersionen liefert quelle|strom|version aller gespeicherten GTFS-Versionen.
func (s *Speicher) GTFSVersionen(context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v []string
	for _, z := range s.Zeilen["gtfs_version"] {
		v = append(v, fmt.Sprint(z[0], "|", z[1], "|", z[2]))
	}
	return v, nil
}

// GTFSInhalte liefert die gespeicherten Fahrtinhalte (Hashes) einer GTFS-Quelle.
func (s *Speicher) GTFSInhalte(_ context.Context, quelle string) (map[uint64]struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := map[uint64]struct{}{}
	for _, z := range s.Zeilen["gtfs_fahrtinhalt"] {
		if z[0] == quelle {
			b[z[2].(uint64)] = struct{}{}
		}
	}
	return b, nil
}
