package umwelt

import "testing"

// Ecken des 900-x-900-Rasters nach der RADOLAN-Beschreibung des DWD (Mittelpunkt der Eckzellen liegt 0,5 km innen).
func TestRadolanZelleAnDenEcken(t *testing.T) {
	for _, f := range []struct {
		lat, lon float64
		zelle    int
	}{
		{46.9526 + 0.004, 3.5889 + 0.007, 0},            // Südwesten
		{47.0705 + 0.004, 14.6209 - 0.007, 899},         // Südosten
		{54.5877 - 0.004, 2.0715 + 0.008, 899 * 900},    // Nordwesten
		{54.7405 - 0.004, 15.7208 - 0.008, 900*900 - 1}, // Nordosten
	} {
		if z, ok := RadolanZelle(f.lat, f.lon); !ok || z != f.zelle {
			t.Errorf("%.4f, %.4f: Zelle %d (%v), erwartet %d", f.lat, f.lon, z, ok, f.zelle)
		}
	}
	if _, ok := RadolanZelle(40, 10); ok {
		t.Error("Rom liegt im Raster")
	}
}
