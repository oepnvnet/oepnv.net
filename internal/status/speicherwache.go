package status

import (
	"context"
	"log/slog"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// Stufe: 0 normal, 1 ab Warnschwelle, 2 ab Notschwelle.
func Stufe(prozent float64, warn, not int) int {
	switch {
	case prozent >= float64(not):
		return 2
	case prozent >= float64(warn):
		return 1
	}
	return 0
}

// Speicherwache prüft im Abstand e.Pruefabstand die Belegung des Datenträgers unter pfad.
func Speicherwache(ctx context.Context, pfad string, e einstellungen.Speicher, z *Zustand, log *slog.Logger) {
	for {
		u, err := disk.Usage(pfad)
		if err != nil {
			log.Error("Belegung des Rohspeichers lässt sich nicht lesen. rohspeicher.pfad prüfen.", "pfad", pfad, "fehler", err)
		} else {
			z.Speicher(u.UsedPercent, Stufe(u.UsedPercent, e.Warnschwelle, e.Notschwelle), time.Now().UTC())
		}
		t := time.NewTimer(e.Pruefabstand.D())
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
