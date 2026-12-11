package proj

// grid_test.go — Grid 几何单元测试。
//
// 只测几何本身(像素 ↔ 坐标、包络、校验),不涉及 CRS;与 GDAL 的对拍见
// xcheck/suggest_xcheck_test.go。

import (
	"math"
	"testing"
)

func TestGridPixelCenterAndInverse(t *testing.T) {
	// 1024×512,左上角 (-180, 90),像素 0.25°×0.25°。
	g, err := NewGrid(1024, 512, -180, 90, 0.25, 0.25)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}

	xmin, ymin, xmax, ymax := g.Bounds()
	if xmin != -180 || ymin != -38 || xmax != 76 || ymax != 90 {
		t.Fatalf("Bounds() = (%v,%v,%v,%v), want (-180,-38,76,90)", xmin, ymin, xmax, ymax)
	}

	// 像素 (0,0) 的中心是左上角往右下各半个像素。
	x, y := g.PixelToXY(0.5, 0.5)
	if x != -179.875 || y != 89.875 {
		t.Fatalf("PixelToXY(0.5,0.5) = (%v,%v), want (-179.875,89.875)", x, y)
	}

	// 左上外边缘是整数像素坐标 (0,0)。
	if x, y := g.PixelToXY(0, 0); x != -180 || y != 90 {
		t.Fatalf("PixelToXY(0,0) = (%v,%v), want (-180,90)", x, y)
	}

	// 右下外边缘是 (Width,Height)。
	if x, y := g.PixelToXY(float64(g.Width), float64(g.Height)); x != 76 || y != -38 {
		t.Fatalf("PixelToXY(W,H) = (%v,%v), want (76,-38)", x, y)
	}

	// 往返:浮点像素坐标 → 坐标 → 像素坐标。
	for _, p := range [][2]float64{{0, 0}, {0.5, 0.5}, {1023.5, 511.5}, {1024, 512}, {-3.25, 7.75}} {
		xx, yy := g.PixelToXY(p[0], p[1])
		col, row := g.XYToPixel(xx, yy)
		if math.Abs(col-p[0]) > 1e-12 || math.Abs(row-p[1]) > 1e-12 {
			t.Errorf("round trip %v -> (%v,%v) -> (%v,%v)", p, xx, yy, col, row)
		}
	}
}

func TestGridContains(t *testing.T) {
	g, err := NewGrid(10, 5, 0, 50, 2, 3)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	cases := []struct {
		col, row float64
		want     bool
	}{
		{0, 0, true},
		{9.999, 4.999, true},
		{10, 5, false}, // 外边缘不算图幅内
		{-0.001, 2, false},
		{3, -0.001, false},
		{math.NaN(), 1, false},
		{1, math.NaN(), false},
	}
	for _, c := range cases {
		if got := g.Contains(c.col, c.row); got != c.want {
			t.Errorf("Contains(%v,%v) = %v, want %v", c.col, c.row, got, c.want)
		}
	}
}

func TestNewGridRejectsInvalid(t *testing.T) {
	cases := []struct {
		name               string
		w, h               int
		xmin, ymax, dx, dy float64
	}{
		{"零宽度", 0, 10, 0, 0, 1, 1},
		{"负高度", 10, -1, 0, 0, 1, 1},
		{"零像素宽", 10, 10, 0, 0, 0, 1},
		{"负像素高", 10, 10, 0, 0, 1, -1},
		{"XMin NaN", 10, 10, math.NaN(), 0, 1, 1},
		{"YMax Inf", 10, 10, 0, math.Inf(1), 1, 1},
		{"DX Inf", 10, 10, 0, 0, math.Inf(1), 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NewGrid(c.w, c.h, c.xmin, c.ymax, c.dx, c.dy); err == nil {
				t.Fatal("应当拒绝非法 Grid")
			}
		})
	}
}
