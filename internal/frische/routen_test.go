package frische

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Die Routen der Auskunft melden sich nur über Mux an, das eine Klasse verlangt. Ein http.ServeMux an diesen Stellen
// ließe eine Route ohne Cache-Control durch; dieser Test findet ihn.
func TestAuskunftNurMitKlassen(t *testing.T) {
	var ohne []string
	for _, ort := range []string{"../rekonstruktion", "../abfrage", "../oberflaeche", "../../cmd/fahrtenschreiber/auskunft.go"} {
		filepath.WalkDir(ort, func(pfad string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(pfad, ".go") || strings.HasSuffix(pfad, "_test.go") {
				return err
			}
			b, err := os.ReadFile(pfad)
			if err != nil {
				return err
			}
			if strings.Contains(string(b), "http.NewServeMux(") || strings.Contains(string(b), "*http.ServeMux") {
				ohne = append(ohne, pfad)
			}
			return nil
		})
	}
	if len(ohne) > 0 {
		t.Fatalf("Routen ohne Klasse möglich (http.ServeMux statt frische.Mux): %v", ohne)
	}
}
