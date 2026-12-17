package abfrage

// Speicher der Wege aus echten Streckendateien; läuft nur mit FS_AUFNAHME_GLEISE=<Ordner mit strecken.json.gz und
// strassen/strassen.json.gz>, wie der Dienst gleise sie schreibt.

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAufnahmeWegeSpeicher(t *testing.T) {
	ordner := os.Getenv("FS_AUFNAHME_GLEISE")
	if ordner == "" {
		t.Skip("FS_AUFNAHME_GLEISE fehlt")
	}
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	gleis := &gleisWege{pfad: filepath.Join(ordner, "strecken.json.gz"), stufe: 0}
	strasse := &gleisWege{pfad: filepath.Join(ordner, "strassen", "strassen.json.gz"), stufe: 0}
	gleis.suche = 1 // wie MitGleisen mit editor.netz_gleis_suche_max
	gleis.lade()
	strasse.lade()
	runtime.GC()
	runtime.ReadMemStats(&b)
	t.Logf("Wege: %d Gleis, %d Straße, Heap %d MiB, Objekte %d", len(gleis.je), len(strasse.je), (b.HeapAlloc-a.HeapAlloc)>>20, b.HeapObjects-a.HeapObjects)
	runtime.KeepAlive(gleis)
	runtime.KeepAlive(strasse)
}
