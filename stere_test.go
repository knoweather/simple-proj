package proj

// stere_test.go — golden consumer for the stereographic fixture. Shared loader
// lives in golden_test.go.
//
// Tolerances: forward <= 1e-6 m absolute (with the relative floor of tol),
// inverse <= 1e-9 deg absolute, round-trip <= 1e-9 deg.

import (
	"errors"
	"math"
	"testing"
)

func TestGoldenStere(t *testing.T) {
	g := loadGolden(t, "golden_stere.json")
	p := goldenParams(g.CRS)
	a, b := ellipsoidFor(p, g.CRS)

	lat0 := geoDegToRad(p["lat_0"])
	lon0 := geoDegToRad(p["lon_0"])
	latTs := geoDegToRad(p["lat_ts"])
	k0 := p["k"]
	if k0 == 0 {
		k0 = 1
	}
	k := stereEffectiveK(a, b, lat0, latTs, k0)
	q := newStereKernel(a, b, lat0, lon0, k)

	for _, r := range g.Forward {
		x, y := q.forward(geoDegToRad(r.Lon), geoDegToRad(r.Lat))
		if math.IsNaN(x) || math.IsNaN(y) {
			t.Fatalf("forward NaN at (%v, %v): %s", r.Lon, r.Lat, r.Desc)
		}
		if math.Abs(x-r.X) > tol(r.X) || math.Abs(y-r.Y) > tol(r.Y) {
			t.Fatalf("forward mismatch at (%v, %v): got (%.6f, %.6f) want (%.6f, %.6f)",
				r.Lon, r.Lat, x, y, r.X, r.Y)
		}
	}

	for _, r := range g.Inverse {
		lon, lat, ok := q.inverse(r.X, r.Y)
		if !ok {
			t.Fatalf("inverse rejected at (%v, %v)", r.X, r.Y)
		}
		lon, lat = geoNormLon(geoRadToDeg(lon)), geoRadToDeg(lat)
		if lonDiff(lon, r.Lon) > 1e-9 || math.Abs(lat-r.Lat) > 1e-9 {
			t.Fatalf("inverse mismatch at (%v, %v): got (%.10f, %.10f) want (%.10f, %.10f)",
				r.X, r.Y, lon, lat, r.Lon, r.Lat)
		}
	}

	for _, r := range g.Specials {
		if !r.ExpectNaN {
			continue
		}
		if r.X != 0 || r.Y != 0 {
			lon, lat, ok := q.inverse(r.X, r.Y)
			if ok || !math.IsNaN(lon) || !math.IsNaN(lat) {
				t.Fatalf("expected ErrDomain/NaN for %s, got (%v, %v)", r.Desc, lon, lat)
			}
			continue
		}
		x, y := q.forward(geoDegToRad(r.Lon), geoDegToRad(r.Lat))
		if !math.IsNaN(x) || !math.IsNaN(y) {
			t.Fatalf("expected NaN for %s, got (%v, %v)", r.Desc, x, y)
		}
	}
}

// TestStereEffectiveK pins the +lat_ts / +k_0 semantics against pyproj 3.8.0:
// OBLIQ ignores +lat_ts, the polar aspect uses the raw akm1, and PROJ refuses
// k_0 != 1 in the polar aspect when lat_ts is not the pole.
func TestStereEffectiveK(t *testing.T) {
	cases := []struct {
		crs            string
		lon, lat, x, y float64
	}{
		{"+proj=stere +lat_0=45 +lon_0=0 +lat_ts=30 +ellps=WGS84", 10, 40, 854524.2786795973, -505314.70313599025},
		{"+proj=stere +lat_0=45 +lon_0=0 +ellps=WGS84", 10, 40, 854524.2786795973, -505314.70313599025},
		{"+proj=stere +lat_0=90 +lat_ts=60 +lon_0=-100 +ellps=WGS84", -70, 40, 2777764.454821, -4811229.167209},
	}
	for _, c := range cases {
		cr, err := Parse(c.crs)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.crs, err)
		}
		p, err := cr.NewProjection()
		if err != nil {
			t.Fatalf("NewProjection(%q): %v", c.crs, err)
		}
		x, y, err := p.Forward(c.lon, c.lat)
		if err != nil {
			t.Fatalf("Forward: %v", err)
		}
		if math.Abs(x-c.x) > 1e-6 || math.Abs(y-c.y) > 1e-6 {
			t.Fatalf("%s at (%v, %v): got (%.6f, %.6f) want (%.6f, %.6f)",
				c.crs, c.lon, c.lat, x, y, c.x, c.y)
		}
	}

	// PROJ refuses this combination; our adapter must report the same, not fold it.
	cr, err := Parse("+proj=stere +lat_0=90 +lat_ts=60 +lon_0=-100 +ellps=WGS84 +k_0=2")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, err := cr.NewProjection(); err == nil {
		t.Fatal("polar aspect with lat_ts != 90 and k_0 != 1 must be rejected")
	}
	// The same string with k_0 = 1 is fine.
	cr, err = Parse("+proj=stere +lat_0=90 +lat_ts=60 +lon_0=-100 +ellps=WGS84 +k_0=1")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, err := cr.NewProjection(); err != nil {
		t.Fatalf("k_0 = 1 must be accepted: %v", err)
	}
}

// TestStereKernelSignature exercises the kernel entry points directly
// (stereForward/stereInverse), which the adapter tests do not reach.
func TestStereKernelSignature(t *testing.T) {
	g := loadGolden(t, "golden_stere.json")
	p := goldenParams(g.CRS)
	a, b := ellipsoidFor(p, g.CRS)
	lat0, lon0, latTs := geoDegToRad(p["lat_0"]), geoDegToRad(p["lon_0"]), geoDegToRad(p["lat_ts"])
	k0 := p["k"]
	if k0 == 0 {
		k0 = 1
	}
	k := stereEffectiveK(a, b, lat0, latTs, k0)

	for _, r := range g.Forward[:10] {
		x, y := stereForward(a, b, lat0, lon0, k, geoDegToRad(r.Lon), geoDegToRad(r.Lat))
		if math.Abs(x-r.X) > tol(r.X) || math.Abs(y-r.Y) > tol(r.Y) {
			t.Fatalf("stereForward at (%v, %v): got (%.6f, %.6f) want (%.6f, %.6f)",
				r.Lon, r.Lat, x, y, r.X, r.Y)
		}
		lon, lat, ok := stereInverse(a, b, lat0, lon0, k, r.X, r.Y)
		if !ok {
			t.Fatalf("stereInverse rejected (%v, %v)", r.X, r.Y)
		}
		lon, lat = geoNormLon(geoRadToDeg(lon)), geoRadToDeg(lat)
		if lonDiff(lon, r.Lon) > 1e-9 || math.Abs(lat-r.Lat) > 1e-9 {
			t.Fatalf("stereInverse at (%v, %v): got (%.10f, %.10f) want (%.10f, %.10f)",
				r.X, r.Y, lon, lat, r.Lon, r.Lat)
		}
	}
}

// TestStereAdapter runs the golden points through the full public path
// (Parse → NewProjection → Forward/Inverse): the kernel-only tests leave the
// adapter and the register path uncovered.
func TestStereAdapter(t *testing.T) {
	g := loadGolden(t, "golden_stere.json")
	c, err := Parse(g.CRS)
	if err != nil {
		t.Fatalf("Parse(%q): %v", g.CRS, err)
	}
	p, err := c.NewProjection()
	if err != nil {
		t.Fatalf("NewProjection: %v", err)
	}
	if p.CRS() != c {
		t.Fatal("CRS() must return the CRS the projection was built from")
	}

	for _, r := range g.Forward[:25] {
		x, y, err := p.Forward(r.Lon, r.Lat)
		if err != nil {
			t.Fatalf("adapter Forward(%v, %v): %v", r.Lon, r.Lat, err)
		}
		if math.Abs(x-r.X) > tol(r.X) || math.Abs(y-r.Y) > tol(r.Y) {
			t.Fatalf("adapter forward at (%v, %v): got (%.6f, %.6f) want (%.6f, %.6f)",
				r.Lon, r.Lat, x, y, r.X, r.Y)
		}
		lon, lat, err := p.Inverse(x, y)
		if err != nil {
			t.Fatalf("adapter Inverse: %v", err)
		}
		if lonDiff(lon, r.Lon) > 1e-9 || math.Abs(lat-r.Lat) > 1e-9 {
			t.Fatalf("adapter round trip (%v, %v) -> (%.10f, %.10f)", r.Lon, r.Lat, lon, lat)
		}
	}

	// Illegal input must be a plain error, not ErrDomain.
	if _, _, err := p.Forward(0, 91); err == nil || errors.Is(err, ErrDomain) {
		t.Fatalf("lat=91 should be a plain error, got %v", err)
	}
	if _, _, err := p.Forward(math.NaN(), 0); err == nil {
		t.Fatal("NaN input must be rejected")
	}
}

// TestStereAspects covers the three projection aspects (equatorial lat_0=0,
// oblique lat_0=45, polar) through the full public path. The golden fixture
// only exercises the polar aspect (lat_0=90), and TestStereVariants only pins a
// couple of oblique forward points — so the equatorial/oblique FORWARD and the
// equatorial INVERSE branches were unverified. Values are pyproj 3.8.0 /
// PROJ 9.8.1 ground truth.
func TestStereAspects(t *testing.T) {
	// pyproj reference for equatorial (lat_0=0) and oblique (lat_0=45).
	forwardRef := []struct {
		crs            string
		lon, lat, x, y float64
	}{
		{"+proj=stere +lat_0=0 +lon_0=0 +ellps=WGS84", 10, 40, 968726.947836, 4649742.655420},
		{"+proj=stere +lat_0=0 +lon_0=0 +ellps=WGS84", -170, 60, -2203716.057171, 21833902.609421},
		{"+proj=stere +lat_0=0 +lon_0=0 +ellps=WGS84", 179, 80, 47151.116933, 15219624.952877},
		{"+proj=stere +lat_0=0 +lon_0=0 +ellps=WGS84", 10, -30, 1036266.482543, -3422349.026030},
		{"+proj=stere +lat_0=45 +lon_0=0 +ellps=WGS84", 10, 40, 854524.278680, -505314.703136},
		{"+proj=stere +lat_0=45 +lon_0=0 +ellps=WGS84", -170, 60, -883242.645320, 9738671.542770},
		{"+proj=stere +lat_0=45 +lon_0=0 +ellps=WGS84", 179, 80, 24744.512702, 6665713.357645},
		{"+proj=stere +lat_0=45 +lon_0=0 +ellps=WGS84", 10, -30, 1527936.033253, -9686836.601875},
	}
	for _, c := range forwardRef {
		cr, err := Parse(c.crs)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.crs, err)
		}
		p, err := cr.NewProjection()
		if err != nil {
			t.Fatalf("NewProjection(%q): %v", c.crs, err)
		}
		x, y, err := p.Forward(c.lon, c.lat)
		if err != nil {
			t.Fatalf("Forward(%q, %v, %v): %v", c.crs, c.lon, c.lat, err)
		}
		if math.Abs(x-c.x) > 5e-4 || math.Abs(y-c.y) > 5e-4 {
			t.Fatalf("%s at (%v, %v): got (%.6f, %.6f) want (%.6f, %.6f)",
				c.crs, c.lon, c.lat, x, y, c.x, c.y)
		}
		// Inverse of our own forward must round trip (catches the equatorial
		// inverse branch, which the golden fixture never reaches).
		rl, ra, err := p.Inverse(x, y)
		if err != nil {
			t.Fatalf("Inverse(%q): %v", c.crs, err)
		}
		if lonDiff(rl, c.lon) > 1e-9 || math.Abs(ra-c.lat) > 1e-9 {
			t.Fatalf("%s round trip (%v, %v) -> (%.10f, %.10f)", c.crs, c.lon, c.lat, rl, ra)
		}
	}
}

// TestStereSouthPolar pins the southern polar aspect. PROJ folds +lat_ts in
// as |lat_ts| (stere_setup: Q->phits = fabs(Q->phits)); using the signed
// value shrinks the map by ~14x at lat_ts = -70 and would silently put an
// Antarctic raster in the northern hemisphere. The golden fixture is
// north-polar only, so this case is pinned directly against pyproj 3.8.0 /
// PROJ 9.8.1.
func TestStereSouthPolar(t *testing.T) {
	const crs = "+proj=stere +lat_0=-90 +lat_ts=-70 +lon_0=0 +ellps=WGS84"
	c, err := Parse(crs)
	if err != nil {
		t.Fatalf("Parse(%q): %v", crs, err)
	}
	p, err := c.NewProjection()
	if err != nil {
		t.Fatalf("NewProjection: %v", err)
	}

	forward := []struct {
		lon, lat, x, y float64
	}{
		{-45, -60, -2349829.1623399756, 2349829.1623399756},
		{30, -75, 816939.7487353925, 1414981.1515322526},
		{0, -90, 0, 0},
		{120, -45, 4444161.405737097, -2565837.7839244576},
	}
	for _, r := range forward {
		x, y, err := p.Forward(r.lon, r.lat)
		if err != nil {
			t.Fatalf("Forward(%v, %v): %v", r.lon, r.lat, err)
		}
		if math.Abs(x-r.x) > 1e-6 || math.Abs(y-r.y) > 1e-6 {
			t.Errorf("Forward(%v, %v) = (%.9f, %.9f), want (%.9f, %.9f)",
				r.lon, r.lat, x, y, r.x, r.y)
		}
	}

	inverse := []struct {
		x, y, lon, lat float64
	}{
		{3000000, 0, 90, -62.80769951036124},
		{0, -3000000, -180, -62.80769951036124}, // pyproj says +180; same meridian
		{-2000000, 2000000, -45, -64.31174192653533},
	}
	for _, r := range inverse {
		lon, lat, err := p.Inverse(r.x, r.y)
		if err != nil {
			t.Fatalf("Inverse(%v, %v): %v", r.x, r.y, err)
		}
		if lonDiff(lon, r.lon) > 1e-9 || math.Abs(lat-r.lat) > 1e-9 {
			t.Errorf("Inverse(%v, %v) = (%.12f, %.12f), want (%.12f, %.12f)",
				r.x, r.y, lon, lat, r.lon, r.lat)
		}
	}
}

// TestStereRoundTrip is the "at least 3 sanity checks" gate,
// run through our own kernel rather than through pyproj.
func TestStereRoundTrip(t *testing.T) {
	g := loadGolden(t, "golden_stere.json")
	p := goldenParams(g.CRS)
	a, b := ellipsoidFor(p, g.CRS)
	lat0, lon0, latTs := geoDegToRad(p["lat_0"]), geoDegToRad(p["lon_0"]), geoDegToRad(p["lat_ts"])
	k0 := p["k"]
	if k0 == 0 {
		k0 = 1
	}
	k := stereEffectiveK(a, b, lat0, latTs, k0)
	q := newStereKernel(a, b, lat0, lon0, k)

	for _, r := range []struct{ lon, lat float64 }{
		{0, 0}, {-100, 90}, {-100, 60}, {170, -85}, {-100, 89.9}, {0, -89.9},
	} {
		x, y := q.forward(geoDegToRad(r.lon), geoDegToRad(r.lat))
		lon, lat, ok := q.inverse(x, y)
		if !ok {
			t.Fatalf("round trip lost (%v, %v)", r.lon, r.lat)
		}
		lon, lat = geoNormLon(geoRadToDeg(lon)), geoRadToDeg(lat)
		if lonDiff(lon, r.lon) > 1e-9 || math.Abs(lat-r.lat) > 1e-9 {
			t.Fatalf("round trip (%v, %v) -> (%.12f, %.12f)", r.lon, r.lat, lon, lat)
		}
	}
}
