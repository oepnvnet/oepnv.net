package umwelt

import (
	"embed"
	"encoding/csv"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Die Tabellen von Hand liegen als CSV im Ordner tabellen: UTF-8, Komma, erste Zeile ohne # die Spaltennamen,
// Zeilen mit # am Anfang sind Bemerkungen. Jede Zeile nennt in der Spalte quelle die Adresse, auf die sie sich stützt.
// Format je Tabelle: docs/betrieb.md „Umweltdaten“, Abschnitt „Tabellen von Hand“.
//
//go:embed tabellen/*.csv
var eingebaut embed.FS

// Tabelle ist eine gelesene CSV-Tabelle: Zeilen als Spaltenname → Wert.
type Tabelle struct {
	Name    string
	Spalten []string
	Zeilen  []map[string]string
}

// LeseTabelle liest eine Tabelle aus ordner (leer: die eingebauten) und prüft, dass die Spalten pflicht vorkommen.
func LeseTabelle(ordner, name string, pflicht ...string) (Tabelle, error) {
	var sys fs.FS = eingebaut
	pfad := "tabellen/" + name + ".csv"
	if ordner != "" {
		sys, pfad = os.DirFS(ordner), name+".csv"
	}
	f, err := sys.Open(pfad)
	if err != nil {
		return Tabelle{}, fmt.Errorf("Tabelle %s lässt sich nicht öffnen: %w", filepath.Join(ordner, name+".csv"), err)
	}
	defer f.Close()
	return leseCSV(name, f, pflicht)
}

func leseCSV(name string, r io.Reader, pflicht []string) (Tabelle, error) {
	c := csv.NewReader(r)
	c.Comment = '#'
	c.FieldsPerRecord = -1
	c.TrimLeadingSpace = true
	alle, err := c.ReadAll()
	if err != nil {
		return Tabelle{}, fmt.Errorf("Tabelle %s: %w", name, err)
	}
	if len(alle) == 0 {
		return Tabelle{}, fmt.Errorf("Tabelle %s ist leer", name)
	}
	t := Tabelle{Name: name, Spalten: alle[0]}
	for _, p := range pflicht {
		if !contains(t.Spalten, p) {
			return t, fmt.Errorf("Tabelle %s hat keine Spalte %s (Spalten: %s)", name, p, strings.Join(t.Spalten, ", "))
		}
	}
	for i, z := range alle[1:] {
		if len(z) != len(t.Spalten) {
			return t, fmt.Errorf("Tabelle %s, Zeile %d: %d Werte, erwartet %d", name, i+2, len(z), len(t.Spalten))
		}
		m := map[string]string{}
		for j, s := range t.Spalten {
			m[s] = strings.TrimSpace(z[j])
		}
		t.Zeilen = append(t.Zeilen, m)
	}
	return t, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Stadion ist das Heimstadion eines Vereins (Tabelle stadien).
type Stadion struct {
	Verein, Name, Link string
	Lat, Lon           float32
	MitOrt             bool
}

// Stadien liefert die eingebaute Tabelle stadien je Verein (Name wie in OpenLigaDB).
func Stadien() (map[string]Stadion, error) {
	t, err := LeseTabelle("", "stadien", "verein", "stadion", "lat", "lon", "quelle")
	if err != nil {
		return nil, err
	}
	m := map[string]Stadion{}
	for _, z := range t.Zeilen {
		s := Stadion{Verein: z["verein"], Name: z["stadion"], Link: z["quelle"]}
		lat, e1 := strconv.ParseFloat(z["lat"], 32)
		lon, e2 := strconv.ParseFloat(z["lon"], 32)
		if e1 == nil && e2 == nil {
			s.Lat, s.Lon, s.MitOrt = float32(lat), float32(lon), true
		}
		m[s.Verein] = s
	}
	return m, nil
}
