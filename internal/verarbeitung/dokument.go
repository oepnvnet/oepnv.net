package verarbeitung

import (
	"sync"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

// Dokument legt Antworten als Text in die Tabelle dokument, sobald sich ihr Inhalt ändert.
// Ausgewertet wird später mit den JSON- und XML-Funktionen von ClickHouse.
type Dokument struct {
	mu sync.Mutex
	fa map[string]uint64 // je Quelle und Strom
}

func NeuDokument() *Dokument { return &Dokument{fa: map[string]uint64{}} }

func (p *Dokument) Verarbeite(k Kontext, aus Ausgabe) error {
	d := k.Datensatz
	if d.Art != rohspeicher.ArtAntwort || len(d.Inhalt) == 0 {
		return nil
	}
	return p.schreibe(k, aus, fingerabdruck(d.Inhalt))
}

// schreibe legt den Datensatz ab, wenn fa vom zuletzt gesehenen Fingerabdruck des Stroms abweicht.
// Andere Parser geben einen eigenen Fingerabdruck mit, etwa ohne wechselnde Zeitstempel.
func (p *Dokument) schreibe(k Kontext, aus Ausgabe, fa uint64) error {
	d := k.Datensatz
	schluessel := k.Quelle + "|" + d.Strom
	p.mu.Lock()
	alt, ok := p.fa[schluessel]
	p.fa[schluessel] = fa
	p.mu.Unlock()
	if ok && alt == fa {
		return nil
	}
	return aus.Fuege("dokument", k.Quelle, d.Strom, d.Zeit, uint64(len(d.Inhalt)), string(d.Inhalt))
}
