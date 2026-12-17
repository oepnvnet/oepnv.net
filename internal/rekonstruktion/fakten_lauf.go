package rekonstruktion

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/oepnvnet/server/internal/datenbank"
	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/grenzen"
	"github.com/oepnvnet/server/internal/kalender"
)

// Faktenziel nimmt die Zeilen von ankunft und den Stand je Tag auf (ClickHouse oder eine Fälschung in Tests).
type Faktenziel interface {
	FaktenStand(ctx context.Context, tag Datum) (bis int64, abgeschlossen bool, err error)
	SchreibeFakten(ctx context.Context, zeilen [][]any) error
	SetzeFaktenStand(ctx context.Context, tag Datum, fahrplan string, bis int64, abgeschlossen bool, zeilen uint64) error
}

// Verdichter hält die verdichteten Faktentabellen auf dem Stand von ankunft (ClickHouse): je Runde kommen nur die
// neuen Zeilen dazu, ein abweichender Tag entsteht neu.
type Verdichter interface {
	// VerdichteRunde rechnet die Zeilen der Runde runde (Wert von geschrieben) ein und prüft den Tag; ohne runde
	// (Nullzeit) prüft sie nur.
	// genau vergleicht mit ankunft FINAL (doppelte Zeilen nach einer abgebrochenen Runde).
	VerdichteRunde(ctx context.Context, tag Datum, runde time.Time, abgeschlossen, genau bool, faktor float64) (datenbank.Verdichtungsbericht, error)
	// AbweichendeTage liefert die Tage, an denen eine verdichtete Tabelle nicht zu ankunft passt.
	AbweichendeTage(ctx context.Context) ([]Datum, error)
}

// FaktenLoescher entfernt die Zeilen eines Tages aus ankunft und setzt seinen Stand zurück (ClickHouse).
type FaktenLoescher interface {
	LoescheFakten(ctx context.Context, tag Datum) error
}

// Faktenschreiber schreibt abgeschlossene Fahrten in die Faktentabelle ankunft.
type Faktenschreiber struct {
	a        *Auskunft
	ziel     Faktenziel
	e        einstellungen.Editor
	gebiete  *grenzen.Gebiete
	kalender *kalender.Kalender

	mu  sync.Mutex
	ort map[*Fahrplan]map[int32]grenzen.Gebiet

	neuMu        sync.Mutex
	neu          []Datum          // zum Neuschreiben vorgemerkte Tage
	abgeglichen  bool             // verdichtete Tabellen seit dem Start einmal mit ankunft abgeglichen
	pruefen      map[Datum]bool   // Tage, deren Runde vor dem Ende abbrach: verdichtete Tabellen prüfen
	sauber       map[Datum]bool   // Tage, deren letzte Runde mit Zeilen in diesem Lauf vollständig verdichtet ist
	nachLoeschen func(tag string) // erfährt jeden zum Neuschreiben gelöschten Tag (JJJJ-MM-TT), etwa der Zwischenspeicher des Editors
}

// BeiLoeschen meldet f jeden Tag, den der Faktenschreiber zum Neuschreiben gelöscht hat. Aufruf vor Lauf.
func (fs *Faktenschreiber) BeiLoeschen(f func(tag string)) { fs.nachLoeschen = f }

// SchreibeNeu merkt Tage zum Neuschreiben vor. Die nächste Runde löscht ihre Zeilen samt Stand und schreibt
// sie danach neu; das Löschen läuft so nie neben dem Schreiben derselben Runde.
func (fs *Faktenschreiber) SchreibeNeu(tage ...Datum) error {
	if _, ok := fs.ziel.(FaktenLoescher); !ok {
		return errors.New("Diese Faktentabelle kann keine Tage löschen.")
	}
	ab, err := time.Parse("2006-01-02", fs.e.AbTag)
	if err != nil {
		return fmt.Errorf("editor.ab_tag %q ist kein Datum: %w", fs.e.AbTag, err)
	}
	for _, t := range tage {
		if t < DatumAus(ab) {
			return fmt.Errorf("Der %s liegt vor editor.ab_tag (%s) und wird nicht geschrieben. Einen späteren Tag wählen oder editor.ab_tag vorziehen.", t, fs.e.AbTag)
		}
	}
	fs.neuMu.Lock()
	fs.neu = append(fs.neu, tage...)
	fs.neuMu.Unlock()
	return nil
}

// loescheVorgemerkte löscht die vorgemerkten Tage. Scheitert ein Tag, bleiben er und die folgenden vorgemerkt.
func (fs *Faktenschreiber) loescheVorgemerkte(ctx context.Context) error {
	fs.neuMu.Lock()
	tage := fs.neu
	fs.neu = nil
	fs.neuMu.Unlock()
	l, _ := fs.ziel.(FaktenLoescher)
	for i, tag := range tage {
		if err := l.LoescheFakten(ctx, tag); err != nil {
			fs.neuMu.Lock()
			fs.neu = slices.Concat(tage[i:], fs.neu)
			fs.neuMu.Unlock()
			return err
		}
		fs.a.log.Info("Faktentabelle: Tag gelöscht, die folgenden Runden schreiben ihn neu", "tag", tag.String())
		if fs.nachLoeschen != nil {
			fs.nachLoeschen(tag.String())
		}
	}
	return nil
}

func NeuerFaktenschreiber(a *Auskunft, ziel Faktenziel, e einstellungen.Editor, g *grenzen.Gebiete, k *kalender.Kalender) *Faktenschreiber {
	return &Faktenschreiber{a: a, ziel: ziel, e: e, gebiete: g, kalender: k, ort: map[*Fahrplan]map[int32]grenzen.Gebiet{}}
}

// wetterVon lädt die Wetterwarnungen für einen Tag (gesendet ab editor.wetter_vorlauf vor Tagesbeginn).
// Ohne Quelle, ohne Gemeinden oder bei einem Fehler bleibt die Wetterlage leer („nicht erfasst“).
func (fs *Faktenschreiber) wetterVon(ctx context.Context, tag Datum, basis int64, spaet int32) *Wetterlage {
	wq, ok := fs.ziel.(WetterQuelle)
	if !ok || len(fs.e.WetterQuellen) == 0 || !fs.gebiete.MitGemeinden() {
		return nil
	}
	von := time.Unix(basis, 0).Add(-fs.e.WetterVorlauf.D())
	bis := time.Unix(basis+int64(spaet), 0)
	ws, err := wq.Wetterwarnungen(ctx, fs.e.WetterQuellen, fs.e.WetterDringlichkeit, von, bis)
	if err != nil {
		fs.a.log.Warn("Wetterwarnungen nicht geladen; die Spalte wetter bleibt für diese Fahrten leer, neu schreiben füllt sie nach", "tag", tag.String(), "fehler", err)
		return nil
	}
	return NeueWetterlage(ws)
}

// tagVon liefert Tagesart, Feiertag und Ferien je Gemeindeschlüssel für einen Tag, je Land einmal berechnet.
// Ohne Kalender oder ohne Gemeinden bleiben die Angaben leer („nicht erfasst“).
func (fs *Faktenschreiber) tagVon(ctx context.Context, tag Datum) func(ags string) [3]string {
	if fs.kalender == nil || !fs.gebiete.MitGemeinden() {
		return func(string) [3]string { return [3]string{} }
	}
	merk := map[string][3]string{}
	gemeldet := false
	return func(ags string) [3]string {
		land := ""
		if len(ags) >= 2 {
			land = kalender.LandVonAGS[ags[:2]]
		}
		if t, ok := merk[land]; ok {
			return t
		}
		art, feiertag, ferien, err := fs.kalender.Tag(ctx, land, tag.Zeit())
		if err != nil && !gemeldet {
			gemeldet = true
			fs.a.log.Warn("Feiertage und Ferien nicht geladen; Tagesart bleibt für diesen Tag leer, neu schreiben füllt sie nach", "tag", tag.String(), "fehler", err)
		}
		merk[land] = [3]string{art, feiertag, ferien}
		return merk[land]
	}
}

// ortVon liefert Bundesland, Kreis und Gemeinde je Station, einmal je Fahrplan berechnet.
func (fs *Faktenschreiber) ortVon(p *Fahrplan) func(int32) grenzen.Gebiet {
	fs.mu.Lock()
	m := fs.ort[p]
	if m == nil {
		m = map[int32]grenzen.Gebiet{}
		fs.ort = map[*Fahrplan]map[int32]grenzen.Gebiet{p: m} // ein älterer Fahrplan fällt weg
	}
	fs.mu.Unlock()
	return func(st int32) grenzen.Gebiet {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		if g, ok := m[st]; ok {
			return g
		}
		g := fs.gebiete.Bestimme(p.Halte[st].Lat, p.Halte[st].Lon)
		for _, feld := range []*string{&g.Land, &g.Kreis, &g.Gemeinde} {
			if *feld == "" {
				*feld = "unbekannt"
			}
		}
		m[st] = g
		return g
	}
}

// Runde schreibt je Tag ab editor.ab_tag die Fahrten, deren Ende plus auskunft.verspaetung_puffer vorbei ist
// und die noch fehlen. Ein Tag gilt als abgeschlossen, wenn seine späteste Fahrt (Fahrplan.TagesEnde) so weit vorbei ist. Tage, die erst geladen werden müssen, höchstens editor.nachholen_je_runde je Runde.
func (fs *Faktenschreiber) Runde(ctx context.Context) error {
	a := fs.a
	a.mu.RLock()
	p := a.p
	a.mu.RUnlock()
	if p == nil {
		return ErrNichtBereit
	}
	if err := fs.loescheVorgemerkte(ctx); err != nil {
		return err
	}
	ab, err := time.ParseInLocation("2006-01-02", fs.e.AbTag, a.zone)
	if err != nil {
		return fmt.Errorf("editor.ab_tag %q ist kein Datum: %w", fs.e.AbTag, err)
	}
	jetzt := a.jetzt()
	grenze := jetzt.Unix() - int64(a.e.VerspaetungPuffer.D().Seconds())
	nachgeholt := 0
	vd, verdichten := fs.ziel.(Verdichter)
	verdichten = verdichten && fs.e.Verdichten
	if verdichten {
		if err := fs.gleicheVerdichtungAb(ctx, vd); err != nil {
			return err
		}
	}
	for tag := DatumAus(ab); tag <= DatumAus(jetzt.In(a.zone)); tag++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		bis, fertig, err := fs.ziel.FaktenStand(ctx, tag)
		if err != nil {
			return err
		}
		if fertig {
			continue
		}
		ende := tag.Basis(p.Zone) + int64(p.TagesEnde(tag)) // abgeschlossen, sobald die Fahrten dieses Tages vorbei sind
		neuBis := min(grenze, ende)
		if neuBis <= bis {
			continue
		}
		a.mu.RLock()
		geladen := a.tage[tag] != nil
		a.mu.RUnlock()
		if !geladen {
			if nachgeholt >= fs.e.NachholenJeRunde {
				continue
			}
			nachgeholt++
		}
		n, err := fs.schreibeTag(ctx, p, tag, bis, neuBis, jetzt)
		if err != nil {
			fs.merkePruefen(tag)
			return err
		}
		if err := fs.ziel.SetzeFaktenStand(ctx, tag, p.Quelle+" "+p.Version, neuBis, neuBis >= ende, n); err != nil {
			fs.merkePruefen(tag)
			return err
		}
		if n > 0 || neuBis >= ende {
			a.log.Info("Faktentabelle geschrieben", "tag", tag.String(), "zeilen", n, "abgeschlossen", neuBis >= ende)
		}
		if verdichten && (n > 0 || neuBis >= ende) {
			runde := jetzt
			if n == 0 {
				runde = time.Time{} // nichts Neues, der abgeschlossene Tag wird nur zusammengefasst
			}
			// die erste Runde mit Zeilen nach dem Start oder einem Fehler kann Fahrten der abgebrochenen noch einmal
			// geschrieben haben: genau prüfen
			genau := n > 0 && !fs.sauber[tag]
			if err := fs.verdichte(ctx, vd, tag, runde, neuBis >= ende, genau); err != nil {
				fs.merkePruefen(tag)
				return err
			}
			if n > 0 {
				if fs.sauber == nil {
					fs.sauber = map[Datum]bool{}
				}
				fs.sauber[tag] = true
			}
		}
	}
	return nil
}

// gleicheVerdichtungAb prüft beim ersten Lauf nach dem Start alle Tage, danach die Tage abgebrochener Runden, und
// baut abweichende verdichtete Tabellen neu (erster Start, Abbruch zwischen ankunft und Verdichtung, neue Tabelle).
func (fs *Faktenschreiber) gleicheVerdichtungAb(ctx context.Context, vd Verdichter) error {
	var tage []Datum
	if !fs.abgeglichen {
		var err error
		if tage, err = vd.AbweichendeTage(ctx); err != nil {
			return err
		}
	}
	for t := range fs.pruefen {
		if !slices.Contains(tage, t) {
			tage = append(tage, t)
		}
	}
	slices.Sort(tage)
	for _, tag := range tage {
		if err := fs.verdichte(ctx, vd, tag, time.Time{}, false, false); err != nil {
			return err
		}
		delete(fs.pruefen, tag)
	}
	fs.abgeglichen = true
	return nil
}

// verdichte rechnet eine Runde ein (oder prüft nur, ohne runde) und meldet, was geschah.
func (fs *Faktenschreiber) verdichte(ctx context.Context, vd Verdichter, tag Datum, runde time.Time, abgeschlossen, genau bool) error {
	start := time.Now()
	b, err := vd.VerdichteRunde(ctx, tag, runde, abgeschlossen, genau, fs.e.VerdichtenZusammenfassen)
	if err != nil {
		return err
	}
	if b.Doppelte {
		fs.a.log.Warn("Faktentabelle: doppelte Zeilen in ankunft zusammengelegt (abgebrochene Runde)", "tag", tag.String())
	}
	if len(b.NeuGebaut) > 0 {
		fs.a.log.Info("Faktentabelle verdichtet", "tag", tag.String(), "neu_gebaut", b.NeuGebaut, "sekunden", time.Since(start).Seconds())
	} else if !runde.IsZero() || len(b.Zusammengefasst) > 0 {
		fs.a.log.Debug("Faktentabelle verdichtet", "tag", tag.String(), "zusammengefasst", b.Zusammengefasst, "sekunden", time.Since(start).Seconds())
	}
	return nil
}

func (fs *Faktenschreiber) merkePruefen(tag Datum) {
	delete(fs.sauber, tag)
	if fs.pruefen == nil {
		fs.pruefen = map[Datum]bool{}
	}
	fs.pruefen[tag] = true
}

// schreibeTag schreibt die Fahrten des Tags, deren letzte Soll-Ankunft in (von, bis] liegt.
func (fs *Faktenschreiber) schreibeTag(ctx context.Context, p *Fahrplan, tag Datum, von, bis int64, jetzt time.Time) (uint64, error) {
	z, err := fs.a.tag(ctx, p, tag)
	if err != nil {
		return 0, err
	}
	basis := tag.Basis(p.Zone)
	var fahrten []int32
	for _, f := range p.Aktiv(tag) {
		if _, letzte := p.Spanne(f); basis+int64(letzte) > von && basis+int64(letzte) <= bis {
			fahrten = append(fahrten, f)
		}
	}
	slices.Sort(fahrten)
	k := &faktenKontext{p: p, z: z, tag: tag, zone: fs.a.zone, ort: fs.ortVon(p), kalender: fs.tagVon(ctx, tag),
		wetter:   fs.wetterVon(ctx, tag, basis, func() int32 { _, s := p.Zeitraum(); return s }()),
		schwelle: int16(fs.e.VorlaufSchwelle.D().Seconds()), jetzt: jetzt, quelle: fs.a.e.FahrplanQuelle}
	var stapel [][]any
	var n uint64
	var l Lage
	for _, f := range fahrten {
		z.Lage(p, f, basis, Ist, &l)
		stapel = append(stapel, k.zeilen(f, &l)...)
		if len(stapel) >= fs.e.SchreibStapel {
			if err := fs.ziel.SchreibeFakten(ctx, stapel); err != nil {
				return n, err
			}
			n += uint64(len(stapel))
			stapel = nil
		}
	}
	if len(stapel) > 0 {
		if err := fs.ziel.SchreibeFakten(ctx, stapel); err != nil {
			return n, err
		}
		n += uint64(len(stapel))
	}
	return n, nil
}

// Lauf führt Runde im Takt editor.schreibtakt aus, bis ctx endet.
func (fs *Faktenschreiber) Lauf(ctx context.Context) {
	for ctx.Err() == nil {
		warte := fs.e.Schreibtakt.D()
		if err := fs.Runde(ctx); errors.Is(err, ErrNichtBereit) {
			warte = fs.a.e.Nachladen.D() // Fahrplan lädt noch: bald erneut
		} else if err != nil && ctx.Err() == nil {
			fs.a.log.Error("Faktentabelle: Runde fehlgeschlagen; neuer Versuch nach editor.schreibtakt", "fehler", err)
		}
		t := time.NewTimer(warte)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

// --- ClickHouse ---

var abfrageFaktenStand = datenbank.Benenne("fakten_stand")

func (q CHQuelle) FaktenStand(ctx context.Context, tag Datum) (int64, bool, error) {
	rows, err := q.CH.Zeilen(ctx, abfrageFaktenStand, "SELECT toInt64(toUnixTimestamp(argMax(bis, geschrieben))), argMax(abgeschlossen, geschrieben) FROM ankunft_lauf WHERE tag = ? GROUP BY tag", tag.Zeit())
	if err != nil {
		return 0, false, fmt.Errorf("Stand der Faktentabelle für den %s lässt sich nicht lesen: %w", tag, err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, false, rows.Err()
	}
	var bis int64
	var fertig uint8
	if err := rows.Scan(&bis, &fertig); err != nil {
		return 0, false, fmt.Errorf("Stand der Faktentabelle für den %s ist nicht lesbar: %w", tag, err)
	}
	return bis, fertig == 1, nil
}

func (q CHQuelle) VerdichteRunde(ctx context.Context, tag Datum, runde time.Time, abgeschlossen, genau bool, faktor float64) (datenbank.Verdichtungsbericht, error) {
	return q.CH.VerdichteRunde(ctx, tag.Zeit(), runde, abgeschlossen, genau, faktor)
}

func (q CHQuelle) AbweichendeTage(ctx context.Context) ([]Datum, error) {
	t, err := q.CH.AbweichendeTage(ctx)
	tage := make([]Datum, len(t))
	for i, x := range t {
		tage[i] = DatumAus(x)
	}
	return tage, err
}

func (q CHQuelle) SchreibeFakten(ctx context.Context, zeilen [][]any) error {
	return q.CH.Schreibe(ctx, "ankunft", zeilen)
}

func (q CHQuelle) SetzeFaktenStand(ctx context.Context, tag Datum, fahrplan string, bis int64, abgeschlossen bool, zeilen uint64) error {
	x := uint8(0)
	if abgeschlossen {
		x = 1
	}
	return q.CH.Schreibe(ctx, "ankunft_lauf", [][]any{{tag.Zeit(), fahrplan, time.Unix(bis, 0).UTC(), x, zeilen, time.Now().UTC()}})
}

func (q CHQuelle) LoescheFakten(ctx context.Context, tag Datum) error {
	return q.CH.LoescheAnkunftTag(ctx, tag.Zeit())
}
