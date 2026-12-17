package kalender

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/oepnvnet/server/internal/einstellungen"
)

// TestEchterKalender fragt die OpenHolidays API (FS_TEST_KALENDER=1).
func TestEchterKalender(t *testing.T) {
	if os.Getenv("FS_TEST_KALENDER") == "" {
		t.Skip("FS_TEST_KALENDER nicht gesetzt")
	}
	e := einstellungen.Vorgaben().Editor
	k := Neu(e.FeiertageURL, e.FerienURL, "fahrtenschreiber-test", e.KalenderZeitlimit.D(), e.KalenderPause.D())
	for _, f := range []struct{ land, tag, art, feiertag, ferien string }{
		{"DE-HE", "2026-10-07", WerktagFerien, "", "Herbstferien"},
		{"DE-NI", "2026-10-31", Feiertag, "Reformationstag", ""},
		{"DE-BY", "2026-11-01", Feiertag, "Allerheiligen", ""},
		{"DE-BE", "2026-10-03", Feiertag, "Tag der Deutschen Einheit", ""},
	} {
		d, _ := time.Parse("2006-01-02", f.tag)
		art, fei, fer, err := k.Tag(context.Background(), f.land, d)
		if err != nil || art != f.art || fei != f.feiertag || (f.ferien != "" && fer != f.ferien) {
			t.Errorf("%s %s: %q %q %q %v", f.land, f.tag, art, fei, fer, err)
		}
	}
}
