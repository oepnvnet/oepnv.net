// Package verarbeitung liest die Rohdaten und schreibt fachliche Zeilen nach ClickHouse.
package verarbeitung

import (
	"time"

	"github.com/oepnvnet/server/internal/rohspeicher"
)

// Kontext beschreibt einen Datensatz, den ein Parser verarbeitet.
type Kontext struct {
	Quelle    string
	Datensatz rohspeicher.Datensatz
	Zone      *time.Location // Ortszeit der Quelle (IRIS)
	Verlaeufe bool           // GTFS: Verläufe der Fahrten speichern (Einstellung verlaeufe der Quelle)
}

// Ausgabe nimmt Zeilen auf. Sie schreibt selbst nach ClickHouse, sobald ein Bündel voll ist.
type Ausgabe interface {
	Fuege(tabelle string, werte ...any) error
}

// Parser macht aus einem Datensatz fachliche Zeilen. Ein Fehler schickt den Datensatz in die Quarantäne.
type Parser interface {
	Verarbeite(k Kontext, aus Ausgabe) error
}

func zeiger[T any](v T) *T { return &v }
