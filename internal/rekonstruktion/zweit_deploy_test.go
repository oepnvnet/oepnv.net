package rekonstruktion

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Der zweite Stapel liest Streckendateien aus seinem eigenen Ordner. Die des laufenden Stapels haben ein älteres Format,
// und der laufende Stapel darf keine Dateien des neuen bekommen (18.12.2026).
func TestZweiterStapelHatEigeneStreckendateien(t *testing.T) {
	compose, err := os.ReadFile(filepath.Join("..", "..", "deploy", "zweit", "compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	gleise := regexp.MustCompile(`(?m)^\s*- (\S+):/gleise(:ro)?\s*$`).FindAllStringSubmatch(string(compose), -1)
	if len(gleise) != 1 {
		t.Fatalf("deploy/zweit/compose.yml soll /gleise genau einmal einbinden, gefunden: %v", gleise)
	}
	if quelle := gleise[0][1]; quelle != "${ZWEIT_DATEN:-/daten/oepnv/zweit}/gleise" || gleise[0][2] != ":ro" {
		t.Errorf("/gleise kommt aus %s%s, erwartet ${ZWEIT_DATEN:-/daten/oepnv/zweit}/gleise nur lesend", quelle, gleise[0][2])
	}
	lib, err := os.ReadFile(filepath.Join("..", "..", "deploy", "zweit", "lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	anlegen := regexp.MustCompile(`(?s)ordner_anlegen\(\) \{(.*?)\n\}`).FindStringSubmatch(string(lib))
	if anlegen == nil || !strings.Contains(anlegen[1], `"$ZWEIT_DATEN/gleise/strassen"`) || !strings.Contains(anlegen[1], "-o 65532") {
		t.Error("ordner_anlegen in deploy/zweit/lib.sh legt $ZWEIT_DATEN/gleise/strassen nicht für 65532 an")
	}
}
