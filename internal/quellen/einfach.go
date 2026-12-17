package quellen

import (
	"context"
	"time"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
)

// Einfach ruft in jedem Takt alle URLs ab. Jede URL ist ein eigener Strom.
type Einfach struct{ anfragen []abruf.Anfrage }

func NeuEinfach(e einstellungen.Quelle) *Einfach {
	q := &Einfach{}
	for _, u := range e.URLs {
		q.anfragen = append(q.anfragen, abruf.Anfrage{Strom: u, URL: u, Zugang: e.Zugang})
	}
	return q
}

func (q *Einfach) Anfragen(context.Context, time.Time) ([]abruf.Anfrage, error) {
	return q.anfragen, nil
}
