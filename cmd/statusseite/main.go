// Statusseite von oepnv.net (status.oepnv.net): liest Prometheus und liefert die Seite und /status.json.
//
//	statusseite                 Dienst starten (Einstellungen aus der Umgebung, siehe unten)
//	statusseite -pruefe         Gesundheitsprüfung für Docker: fragt /gesund und endet mit 0 oder 1
//
// Umgebung: STATUS_PROMETHEUS (http://oepnv-prometheus:9090), STATUS_STAPEL (live), STATUS_ADRESSE (:8080),
// STATUS_SEITE (/seite), STATUS_TAGE (90).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // Europe/Berlin auch ohne Zeitzonen im Abbild

	"github.com/oepnvnet/server/internal/statusseite"
)

func umgebung(name, vorgabe string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return vorgabe
}

func main() {
	pruefe := flag.Bool("pruefe", false, "fragt /gesund des laufenden Dienstes (für den healthcheck von Docker)")
	flag.Parse()
	adresse := umgebung("STATUS_ADRESSE", ":8080")
	if *pruefe {
		_, port, _ := net.SplitHostPort(adresse)
		c := http.Client{Timeout: 3 * time.Second}
		res, err := c.Get("http://127.0.0.1:" + port + "/gesund")
		if err != nil || res.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		os.Exit(0)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := starte(log, adresse); err != nil {
		log.Error("Statusseite beendet", "fehler", err)
		os.Exit(1)
	}
}

func starte(log *slog.Logger, adresse string) error {
	ort, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return fmt.Errorf("Zeitzone Europe/Berlin: %w", err)
	}
	tage, err := strconv.Atoi(umgebung("STATUS_TAGE", "90"))
	if err != nil || tage < 1 || tage > 400 {
		return errors.New("STATUS_TAGE muss eine Zahl von 1 bis 400 sein")
	}
	d := statusseite.Neu(statusseite.Optionen{
		Prometheus:  &statusseite.Prometheus{Adresse: umgebung("STATUS_PROMETHEUS", "http://oepnv-prometheus:9090"), Client: &http.Client{Timeout: 90 * time.Second}},
		Stapel:      umgebung("STATUS_STAPEL", "live"),
		Ort:         ort,
		Tage:        tage,
		Takt:        30 * time.Second,
		VerlaufTakt: statusseite.Schritt,
		Grenzen:     statusseite.StandardGrenzen(),
		Log:         log,
	})
	h, err := d.Handler(umgebung("STATUS_SEITE", "/seite"))
	if err != nil {
		return fmt.Errorf("Seite fehlt: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go d.Laufe(ctx)
	srv := &http.Server{Addr: adresse, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		<-ctx.Done()
		c, s := context.WithTimeout(context.Background(), 5*time.Second)
		defer s()
		srv.Shutdown(c)
	}()
	log.Info("Statusseite startet", "adresse", adresse)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
