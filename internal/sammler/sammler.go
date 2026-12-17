// Package sammler verbindet Einstellungen, Quellen, Planer, Rohspeicher und Status zu einem Dienst.
package sammler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/oepnvnet/server/internal/abruf"
	"github.com/oepnvnet/server/internal/einstellungen"
	"github.com/oepnvnet/server/internal/planer"
	"github.com/oepnvnet/server/internal/quellen"
	"github.com/oepnvnet/server/internal/rohspeicher"
	"github.com/oepnvnet/server/internal/status"
	"github.com/oepnvnet/server/internal/werkzeuge"
)

type Sammler struct {
	e         einstellungen.Einstellungen
	log       *slog.Logger
	laeufe    []planer.Lauf
	schreiber []*rohspeicher.Schreiber
	zustand   *status.Zustand
	planer    *planer.Planer
	reg       *prometheus.Registry
	melder    status.Melder
	client    *abruf.Client

	zustandBytes     prometheus.Gauge
	zustandEintraege prometheus.Gauge
	zustandDauer     prometheus.Observer
	nacht            *nachtMetriken
}

// sichereZustand schreibt das Gedächtnis des Abrufs und hält Größe und Dauer in den Metriken fest.
func (s *Sammler) sichereZustand() error {
	beginn := time.Now()
	z := s.client.Zustand()
	if err := abruf.SichereZustand(s.zustandDatei(), z); err != nil {
		return err
	}
	s.zustandDauer.Observe(time.Since(beginn).Seconds())
	s.zustandEintraege.Set(float64(len(z)))
	if info, err := os.Stat(s.zustandDatei()); err == nil {
		s.zustandBytes.Set(float64(info.Size()))
	}
	return nil
}

func (s *Sammler) registriereZustandMetriken() {
	zb := prometheus.NewGauge(prometheus.GaugeOpts{Name: "fahrtenschreiber_zustand_datei_bytes", Help: "Größe der Zustandsdatei abruf.json nach dem letzten Sichern"})
	ze := prometheus.NewGauge(prometheus.GaugeOpts{Name: "fahrtenschreiber_zustand_datei_eintraege", Help: "Ströme in der Zustandsdatei nach dem letzten Sichern"})
	zd := prometheus.NewHistogram(prometheus.HistogramOpts{Name: "fahrtenschreiber_zustand_sichern_sekunden", Help: "Dauer des Sicherns der Zustandsdatei",
		Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30}})
	s.reg.MustRegister(zb, ze, zd)
	s.zustandBytes, s.zustandEintraege, s.zustandDauer = zb, ze, zd
}

// beschneide entfernt Einträge, deren letzter Versuch vor vor liegt (rohspeicher.zustand_behalten).
func beschneide(z map[string]abruf.StromZustand, vor time.Time) int {
	n := 0
	for k, v := range z {
		if !v.LetzterVersuch.IsZero() && v.LetzterVersuch.Before(vor) {
			delete(z, k)
			n++
		}
	}
	return n
}

func (s *Sammler) zustandDatei() string {
	return filepath.Join(s.e.Rohspeicher.ZustandPfad, "abruf.json")
}

func Baue(e einstellungen.Einstellungen, getenv func(string) string, log *slog.Logger) (*Sammler, error) {
	if err := e.PruefeZugaenge(getenv); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(e.Rohspeicher.Pfad, 0o755); err != nil {
		return nil, fmt.Errorf("rohspeicher.pfad %s lässt sich nicht anlegen: %w. Rechte des Verzeichnisses prüfen.", e.Rohspeicher.Pfad, err)
	}
	client := abruf.NeuerClient(e.Abruf.Zeitlimit.D(), e.Abruf.MaxAntwortGroesse, e.Abruf.Nutzeragent, abruf.ZugaengeAusUmgebung(getenv))
	melder, err := status.BaueMelder(e.Benachrichtigung, getenv, &http.Client{Timeout: e.Abruf.Zeitlimit.D()})
	if err != nil {
		return nil, err
	}
	s := &Sammler{e: e, log: log, reg: prometheus.NewRegistry(), melder: melder, client: client}
	s.registriereZustandMetriken()
	s.nacht = neueNachtMetriken(s.reg)
	zst, err := abruf.LadeZustand(s.zustandDatei())
	if err != nil {
		return nil, err
	}
	if n := beschneide(zst, time.Now().UTC().Add(-e.Rohspeicher.ZustandBehalten.D())); n > 0 {
		log.Info("Zustand des Abrufs beim Laden beschnitten", "entfernt", n, "behalten", len(zst), "behalten_nach", e.Rohspeicher.ZustandBehalten.D().String())
	}
	client.SetzeZustand(zst)
	jetzt := time.Now().UTC()
	intervalle := map[string]time.Duration{}
	for _, name := range e.QuellenNamen() {
		qe := e.Quellen[name]
		if !qe.Aktiv {
			continue
		}
		wb, err := rohspeicher.LadeAktivesWoerterbuch(e.Rohspeicher.WoerterbuchPfad, name)
		if err != nil {
			return nil, err
		}
		stufe := e.Rohspeicher.ZstdStufe
		if qe.Kompression == "keine" {
			stufe = 0
		}
		komp, err := rohspeicher.NeuerKompressor(stufe, wb)
		if err != nil {
			return nil, err
		}
		sch, err := rohspeicher.NeuerSchreiber(rohspeicher.SchreiberOptionen{
			Wurzel: e.Rohspeicher.Pfad, Quelle: name, Zerlegung: qe.Zerlegung,
			VollstandAbstand: e.Rohspeicher.VollstandAbstand.D(), Kompressor: komp, Log: log,
		})
		if err != nil {
			return nil, err
		}
		q, err := quellen.Baue(name, qe, client)
		if err != nil {
			return nil, err
		}
		s.laeufe = append(s.laeufe, planer.Lauf{Name: name, Quelle: q, E: qe, Speicher: sch, Verzoegerung: verzoegerung(qe, zst, jetzt)})
		s.schreiber = append(s.schreiber, sch)
		intervalle[name] = gesundheitsIntervall(qe)
	}
	if len(s.laeufe) == 0 {
		return nil, errors.New("Keine Quelle ist aktiv. Mindestens eine Quelle mit aktiv = true in der Konfigurationsdatei einschalten.")
	}
	s.zustand = status.NeuerZustand(time.Now().UTC(), intervalle, s.meldeImHintergrund, e.Benachrichtigung.Wiederholsperre.D(), s.reg)
	s.planer = planer.Neu(client, s.zustand, planer.EchteUhr{}, log)
	s.planer.SetzeMetriken(planer.NeueMetriken(s.reg))
	if e.Rohspeicher.GleicheInhalteEinmal {
		s.planer.SetzeInhaltsvergleich(client.GleicherInhalt)
	}
	return s, nil
}

func (s *Sammler) meldeImHintergrund(titel, text string, dringend bool) {
	s.log.Warn(titel, "text", text)
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), s.e.Abruf.Zeitlimit.D())
		defer stop()
		if err := s.melder.Melde(ctx, titel, text, dringend); err != nil {
			s.log.Error("Benachrichtigung ließ sich nicht senden", "fehler", err)
		}
	}()
}

// Lauf betreibt Statusseite, Speicherwache und Planer, bis ctx endet, und schließt danach alle Segmente.
func (s *Sammler) Lauf(ctx context.Context) error {
	l, err := net.Listen("tcp", s.e.Status.Adresse)
	if err != nil {
		return fmt.Errorf("Statusseite kann %s nicht belegen: %w. status.adresse ändern oder den anderen Dienst auf diesem Port beenden.", s.e.Status.Adresse, err)
	}
	srv := &http.Server{
		Handler:           status.Handler(s.zustand, s.e.Status.GesundNachIntervallen, func() time.Time { return time.Now().UTC() }, s.reg, s.e.Status.Profil),
		ReadHeaderTimeout: s.e.Status.KopfFrist.D(),
	}
	go func() {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("Statusseite beendet", "fehler", err)
		}
	}()
	go status.Speicherwache(ctx, s.e.Rohspeicher.Pfad, s.e.Speicher, s.zustand, s.log)
	go s.sichereZustandLaufend(ctx)
	go s.nachverdichter(ctx)
	s.log.Info("Sammler läuft", "quellen", len(s.laeufe), "status", l.Addr().String())

	s.planer.Starte(ctx, s.laeufe)

	abschalt, stop := context.WithTimeout(context.Background(), s.e.Status.Abschaltfrist.D())
	defer stop()
	_ = srv.Shutdown(abschalt)
	var fehler []error
	s.client.BeschneideZustand(time.Now().UTC().Add(-s.e.Rohspeicher.ZustandBehalten.D()))
	if err := s.sichereZustand(); err != nil {
		fehler = append(fehler, err)
	}
	for _, sch := range s.schreiber {
		if err := sch.Schliesse(); err != nil {
			fehler = append(fehler, err)
		}
	}
	s.log.Info("Sammler beendet, alle Segmente geschlossen")
	return errors.Join(fehler...)
}

// sichereZustandLaufend schreibt das Gedächtnis des Abrufs im Abstand rohspeicher.zustand_sichern, ohne die Einträge, die
// länger als rohspeicher.zustand_behalten keinen Abruf hatten.
func (s *Sammler) sichereZustandLaufend(ctx context.Context) {
	t := time.NewTicker(s.e.Rohspeicher.ZustandSichern.D())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.client.BeschneideZustand(time.Now().UTC().Add(-s.e.Rohspeicher.ZustandBehalten.D()))
			if err := s.sichereZustand(); err != nil {
				s.log.Error("Zustand des Abrufs ließ sich nicht sichern", "fehler", err)
			}
		}
	}
}

// nachverdichter packt jede Nacht zur Uhrzeit rohspeicher.nachverdichten_uhrzeit (UTC) alle
// abgeschlossenen Segmente der Quellen mit zstd-Kompression neu.
func (s *Sammler) nachverdichter(ctx context.Context) {
	if s.e.Rohspeicher.NachverdichtenStufe == 0 {
		return
	}
	for {
		bis := naechsterLauf(time.Now(), s.e.Rohspeicher.NachverdichtenUhrzeit)
		t := time.NewTimer(time.Until(bis))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		s.verdichteAlle(ctx)
	}
}

// verdichteAlle ist der nächtliche Lauf: inhaltsgleiche Ablage, Antwort-Abgleich, Nachverdichten, Segment für
// Segment auf einem Kern. Er endet spätestens nach rohspeicher.nachtlauf_hoechstens; das Segment in Arbeit bleibt
// dann unverändert, die übrigen folgen in der nächsten Nacht.
func (s *Sammler) verdichteAlle(ctx context.Context) {
	beginn := time.Now()
	if d := s.e.Rohspeicher.NachtlaufHoechstens.D(); d > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, d)
		defer stop()
	}
	s.nacht.laeuft.Set(1)
	heute := time.Now().UTC().Format(time.DateOnly)
	s.legeInhaltAb(ctx)
	s.legeAntwortenAb(ctx, heute)
	s.nachverdichte(ctx, heute)
	abgebrochen := errors.Is(ctx.Err(), context.DeadlineExceeded)
	s.nacht.laeuft.Set(0)
	s.nacht.dauer.Set(time.Since(beginn).Seconds())
	s.nacht.ende.Set(float64(time.Now().Unix()))
	s.nacht.abgebrochen.Set(map[bool]float64{true: 1}[abgebrochen])
	if abgebrochen {
		s.log.Warn("Nächtlicher Lauf nach rohspeicher.nachtlauf_hoechstens beendet; die übrigen Segmente folgen in der nächsten Nacht. Bleibt das so, die Grenze anheben oder rohspeicher.nachverdichten_mindestens_prozent erhöhen.",
			"sekunden", int(time.Since(beginn).Seconds()))
	} else {
		s.log.Info("Nächtlicher Lauf beendet", "sekunden", int(time.Since(beginn).Seconds()))
	}
}

// nachverdichte packt die abgeschlossenen Segmente der Quellen mit zstd-Kompression neu, wenn eine Probe genug spart.
func (s *Sammler) nachverdichte(ctx context.Context, heute string) {
	for _, l := range s.laeufe {
		if l.E.Kompression == "keine" || l.E.AntwortAbgleich {
			continue
		}
		pfade, _ := filepath.Glob(filepath.Join(s.e.Rohspeicher.Pfad, l.Name, "*", "*.seg"))
		sort.Strings(pfade)
		for _, p := range pfade {
			if ctx.Err() != nil {
				return
			}
			tagText := strings.TrimSuffix(filepath.Base(p), ".seg")
			tag, err := time.Parse(time.DateOnly, tagText)
			if err != nil || tagText >= heute {
				continue
			}
			beginn := time.Now()
			n, err := werkzeuge.VerdichteSegment(ctx, s.e.Rohspeicher, l.Name, tag, true)
			switch {
			case errors.Is(err, rohspeicher.ErrSchonVerdichtet):
			case err != nil:
				s.nacht.segment(l.Name, artNachverdichten, s.fehlerArt(ctx), time.Since(beginn), 0, 0)
				s.log.Error("Nachverdichten fehlgeschlagen, das Segment bleibt unverändert", "quelle", l.Name, "tag", tagText, "fehler", err)
			case n.Belassen:
				s.nacht.segment(l.Name, artNachverdichten, ergebnisBelassen, time.Since(beginn), n.Vorher, n.Nachher)
				s.log.Info("Segment bleibt wie aufgezeichnet, die Probe spart zu wenig", "quelle", l.Name, "tag", tagText,
					"probe_prozent", fmt.Sprintf("%.1f", 100*n.Probe), "mindestens_prozent", s.e.Rohspeicher.NachverdichtenMindestensProzent,
					"sekunden", time.Since(beginn).Seconds())
			default:
				s.nacht.segment(l.Name, artNachverdichten, ergebnisAbgelegt, time.Since(beginn), n.Vorher, n.Nachher)
				s.log.Info("Segment nachverdichtet", "quelle", l.Name, "tag", tagText, "vorher_bytes", n.Vorher, "nachher_bytes", n.Nachher,
					"probe_prozent", fmt.Sprintf("%.1f", 100*n.Probe), "sekunden", int(time.Since(beginn).Seconds()))
			}
		}
	}
}

// fehlerArt unterscheidet einen Fehler vom Ende durch rohspeicher.nachtlauf_hoechstens.
func (s *Sammler) fehlerArt(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ergebnisAbgebrochen
	}
	return ergebnisFehler
}

// legeAntwortenAb legt die abgeschlossenen Segmente der Quellen mit antwort_abgleich im Antwort-Abgleich ab, auch
// ältere, die schon nachverdichtet sind. Das ersetzt für diese Quellen das Nachverdichten.
func (s *Sammler) legeAntwortenAb(ctx context.Context, heute string) {
	for _, l := range s.laeufe {
		if !l.E.AntwortAbgleich {
			continue
		}
		pfade, _ := filepath.Glob(filepath.Join(s.e.Rohspeicher.Pfad, l.Name, "*", "*.seg"))
		sort.Strings(pfade)
		for _, p := range pfade {
			if ctx.Err() != nil {
				return
			}
			tagText := strings.TrimSuffix(filepath.Base(p), ".seg")
			tag, err := time.Parse(time.DateOnly, tagText)
			if err != nil || tagText >= heute {
				continue
			}
			beginn := time.Now()
			vorher, nachher, err := werkzeuge.LegeAntwortenAb(ctx, s.e.Rohspeicher, l.Name, tag)
			switch {
			case errors.Is(err, rohspeicher.ErrSchonAntwortAbgleich):
			case err != nil:
				s.nacht.segment(l.Name, artAntwort, s.fehlerArt(ctx), time.Since(beginn), 0, 0)
				s.log.Error("Antwort-Abgleich fehlgeschlagen, das Segment bleibt unverändert", "quelle", l.Name, "tag", tagText, "fehler", err)
			default:
				s.nacht.segment(l.Name, artAntwort, ergebnisAbgelegt, time.Since(beginn), vorher, nachher)
				s.log.Info("Segment im Antwort-Abgleich abgelegt und geprüft", "quelle", l.Name, "tag", tagText, "vorher_bytes", vorher, "nachher_bytes", nachher,
					"sekunden", int(time.Since(beginn).Seconds()))
			}
		}
	}
}

// legeInhaltAb legt die Segmente der Quellen mit inhalt_abgleich inhaltsgleich ab, sobald sie
// rohspeicher.inhalt_nach_tagen alt sind, ältere zuerst (der Abgleich verweist auf spätere Tage).
func (s *Sammler) legeInhaltAb(ctx context.Context) {
	grenze := time.Now().UTC().AddDate(0, 0, -s.e.Rohspeicher.InhaltNachTagen).Format(time.DateOnly)
	for _, l := range s.laeufe {
		if !l.E.InhaltAbgleich {
			continue
		}
		pfade, _ := filepath.Glob(filepath.Join(s.e.Rohspeicher.Pfad, l.Name, "*", "*.seg"))
		sort.Strings(pfade)
		for _, p := range pfade {
			if ctx.Err() != nil {
				return
			}
			tagText := strings.TrimSuffix(filepath.Base(p), ".seg")
			tag, err := time.Parse(time.DateOnly, tagText)
			if err != nil || tagText > grenze {
				continue
			}
			beginn := time.Now()
			vorher, nachher, err := werkzeuge.LegeInhaltAb(s.e.Rohspeicher, l.Name, tag, s.log)
			switch {
			case errors.Is(err, rohspeicher.ErrSchonAbgelegt):
			case err != nil:
				s.nacht.segment(l.Name, artInhalt, ergebnisFehler, time.Since(beginn), 0, 0)
				s.log.Error("Inhaltsgleiche Ablage fehlgeschlagen, das Segment bleibt unverändert", "quelle", l.Name, "tag", tagText, "fehler", err)
			default:
				s.nacht.segment(l.Name, artInhalt, ergebnisAbgelegt, time.Since(beginn), vorher, nachher)
				s.log.Info("Segment inhaltsgleich abgelegt und geprüft", "quelle", l.Name, "tag", tagText, "vorher_bytes", vorher, "nachher_bytes", nachher,
					"sekunden", int(time.Since(beginn).Seconds()))
			}
		}
	}
}
