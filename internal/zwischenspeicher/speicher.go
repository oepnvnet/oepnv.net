package zwischenspeicher

import (
	"container/list"
	"sync"
)

// Speicher hält Werte nach Schlüssel, begrenzt nach Bytes: Wird die Grenze überschritten, fallen die am längsten nicht
// genutzten Einträge heraus. Treffer, Fehlgriffe und die belegten Bytes gehen an den Zaehler. Die Größe eines Werts
// schätzt der Aufrufer beim Ablegen.
type Speicher[K comparable, V any] struct {
	mu     sync.Mutex
	z      *Zaehler
	grenze int64
	bytes  int64
	liste  *list.List // vorn die zuletzt genutzten
	nach   map[K]*list.Element
}

type eintrag[K comparable, V any] struct {
	k     K
	v     V
	bytes int64
}

// NeuerSpeicher legt einen Speicher mit höchstens grenze Bytes an (0: speichert nichts).
func NeuerSpeicher[K comparable, V any](z *Zaehler, grenze int64) *Speicher[K, V] {
	return &Speicher[K, V]{z: z, grenze: grenze, liste: list.New(), nach: map[K]*list.Element{}}
}

// Hole liefert den Wert zu k und zählt Treffer oder Fehlgriff.
func (s *Speicher[K, V]) Hole(k K) (V, bool) {
	s.mu.Lock()
	e, ok := s.nach[k]
	var v V
	if ok {
		s.liste.MoveToFront(e)
		v = e.Value.(*eintrag[K, V]).v
	}
	s.mu.Unlock()
	if s.z != nil {
		s.z.Zugriff(ok)
	}
	return v, ok
}

// Lege legt v unter k ab; bytes ist seine geschätzte Größe. Ein Wert über einem Viertel der Grenze kommt nicht hinein,
// damit ein einzelner großer nicht alle anderen verdrängt.
func (s *Speicher[K, V]) Lege(k K, v V, bytes int64) {
	if bytes <= 0 {
		bytes = 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if bytes > s.grenze/4 {
		return
	}
	if e, ok := s.nach[k]; ok {
		alt := e.Value.(*eintrag[K, V])
		s.bytes += bytes - alt.bytes
		alt.v, alt.bytes = v, bytes
		s.liste.MoveToFront(e)
	} else {
		s.nach[k] = s.liste.PushFront(&eintrag[K, V]{k, v, bytes})
		s.bytes += bytes
	}
	for s.bytes > s.grenze && s.liste.Len() > 0 {
		e := s.liste.Back()
		x := e.Value.(*eintrag[K, V])
		s.liste.Remove(e)
		delete(s.nach, x.k)
		s.bytes -= x.bytes
	}
	if s.z != nil {
		s.z.Groesse(s.bytes)
	}
}

// Leere entfernt alle Einträge (etwa nach einem neuen Fahrplan).
func (s *Speicher[K, V]) Leere() {
	s.mu.Lock()
	s.liste.Init()
	clear(s.nach)
	s.bytes = 0
	s.mu.Unlock()
	if s.z != nil {
		s.z.Groesse(0)
	}
}

// Bytes liefert die belegten Bytes (geschätzt).
func (s *Speicher[K, V]) Bytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bytes
}

// Laenge liefert die Zahl der Einträge.
func (s *Speicher[K, V]) Laenge() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.liste.Len()
}
