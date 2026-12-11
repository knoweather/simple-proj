package proj

// suggest_test.go — SuggestedWarpGrid 的行为边界。
//
// 数值对拍在 xcheck/suggest_xcheck_test.go(金标由 GDAL 生成);这里只测
// 单元级契约:同 CRS 恒等、非法输入、极点扩展、有效点不足,以及 geos 全盘
// 图这类「源图四角在投影定义域外」的冒烟用例。

import (
	"strings"
	"testing"
)

func mustCRS(t *testing.T, s string) *CRS {
	t.Helper()
	c, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return c
}

// TestSuggestedWarpGridIdentity:同一 CRS 直接回放源网格,与 GDAL 一致。
func TestSuggestedWarpGridIdentity(t *testing.T) {
	src, err := NewGrid(100, 50, -180, 90, 3.6, 3.6)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	cases := [][2]string{
		{"EPSG:4326", "EPSG:4326"},
		{"+proj=latlong +ellps=WGS84", "EPSG:4326"}, // 结构等价
		{"EPSG:3857", "EPSG:900913"},                // 900913 归一为 3857
	}
	for _, c := range cases {
		got, err := SuggestedWarpGrid(src, mustCRS(t, c[0]), mustCRS(t, c[1]))
		if err != nil {
			t.Fatalf("%s -> %s: %v", c[0], c[1], err)
		}
		if got != src {
			t.Fatalf("%s -> %s: got %+v, want the source grid unchanged", c[0], c[1], got)
		}
	}
}

func TestSuggestedWarpGridErrors(t *testing.T) {
	good, _ := NewGrid(10, 10, 0, 0, 1, 1)
	if _, err := SuggestedWarpGrid(good, nil, mustCRS(t, "EPSG:4326")); err == nil {
		t.Error("nil srcCRS 应当报错")
	}
	if _, err := SuggestedWarpGrid(good, mustCRS(t, "EPSG:4326"), nil); err == nil {
		t.Error("nil dstCRS 应当报错")
	}
	// 零值 Grid 没有有效尺寸。
	if _, err := SuggestedWarpGrid(Grid{}, mustCRS(t, "EPSG:4326"), mustCRS(t, "EPSG:3857")); err == nil {
		t.Error("零值源网格应当报错")
	}
}

// TestSuggestedWarpGridPole:源图覆盖极点时,目标纬度扩到 ±90 —— GDAL 的
// 极区特例。3857 的世界范围只到 ±85.05,把范围扩到极点投影的极限
// (±2.425e8 m)才会触发。
func TestSuggestedWarpGridPole(t *testing.T) {
	src, err := NewGrid(256, 256,
		-20037508.342789244, 242528680.94374272,
		40075016.685578488/256, 485057361.88748544/256)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	got, err := SuggestedWarpGrid(src, mustCRS(t, "EPSG:3857"), mustCRS(t, "EPSG:4326"))
	if err != nil {
		t.Fatalf("SuggestedWarpGrid: %v", err)
	}
	if got.YMax != 90 {
		t.Errorf("YMax = %v, want 90(源图覆盖北极)", got.YMax)
	}
	if xmin, _, _, _ := got.Bounds(); xmin != -180 {
		t.Errorf("xmin = %v, want -180(极区特例把经度包络扩到全域)", xmin)
	}
}

// TestSuggestedWarpGridGeosFullDisk:geos 全盘图的四角落在视盘之外,GDAL 的
// PROJ 会用 TransformBounds 把经度包络扩到 [-180,180];本库只取实际采样点,
// 包络可能窄一点。这里只断言结果可用(有限、正尺寸、落在合法经纬度内),
// 精确对拍不在金标范围内(见 gen_warp_grid.py 的说明)。
func TestSuggestedWarpGridGeosFullDisk(t *testing.T) {
	src, err := NewGrid(900, 900, -5500000, 5500000, 11000000.0/900, 11000000.0/900)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	got, err := SuggestedWarpGrid(src,
		mustCRS(t, "+proj=geos +h=35785831 +lon_0=140 +ellps=WGS84"),
		mustCRS(t, "EPSG:4326"))
	if err != nil {
		t.Fatalf("SuggestedWarpGrid: %v", err)
	}
	if got.Width <= 0 || got.Height <= 0 {
		t.Fatalf("尺寸非法: %d×%d", got.Width, got.Height)
	}
	xmin, ymin, xmax, ymax := got.Bounds()
	if xmin < -180 || xmax > 180 || ymin < -90 || ymax > 90 {
		t.Fatalf("包络越界: (%v,%v)-(%v,%v)", xmin, ymin, xmax, ymax)
	}
	// 采样的有效点都在视盘上,包络必须覆盖视盘中心(140°E, 0°)。
	if col, row := got.XYToPixel(140, 0); !got.Contains(col, row) {
		t.Fatalf("目标包络没有覆盖视盘中心(140,0)")
	}
}

// TestSuggestedWarpGridRoundedWorld: a pixel size stored with four decimals
// (39135.7585, as GeoTIFF tiepoint metadata often is) puts the east edge a few
// centimetres past the canonical Mercator limit. The +180 correction has to
// recognise that, otherwise the top-left/bottom-right diagonal collapses to a
// few nanodegrees and the suggested size explodes (GDAL's own suggestion
// degenerates on this input).
func TestSuggestedWarpGridRoundedWorld(t *testing.T) {
	src, err := NewGrid(1024, 1024,
		-20037508.342789244, 20037508.342789244, 39135.7585, 39135.7585)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	got, err := SuggestedWarpGrid(src, mustCRS(t, "EPSG:3857"), mustCRS(t, "EPSG:4326"))
	if err != nil {
		t.Fatalf("SuggestedWarpGrid: %v", err)
	}
	if got.Width != 1309 || got.Height != 619 {
		t.Fatalf("尺寸 = %d×%d, want 1309×619", got.Width, got.Height)
	}
	if got.XMin != -180 {
		t.Errorf("XMin = %v, want -180", got.XMin)
	}
}

// TestSuggestedWarpGridAllPointsFail:源图整个落在投影定义域之外时,应当
// 明确报错而不是给出一个空网格。geos 的视盘半径约 5.5e6 m,把源图放到
// 100e6 m 之外即可。
func TestSuggestedWarpGridAllPointsFail(t *testing.T) {
	src, err := NewGrid(64, 64, 1e8, 1.1e8, 1e5, 1e5)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	_, err = SuggestedWarpGrid(src,
		mustCRS(t, "+proj=geos +h=35785831 +lon_0=0 +ellps=WGS84"),
		mustCRS(t, "EPSG:4326"))
	if err == nil {
		t.Fatal("所有采样点都在定义域外时应当报错")
	}
	if !strings.Contains(err.Error(), "采样点变换失败") {
		t.Fatalf("错误信息应说明采样点失败: %v", err)
	}
}

// TestSuggestedWarpGridInvalidSource:源图纬度越过 ±90 是非法输入,必须作为
// 普通错误上抛,而不是悄悄记成「定义域外的失败点」。
func TestSuggestedWarpGridInvalidSource(t *testing.T) {
	src, err := NewGrid(20, 10, 100, 95, 0.5, 0.5) // 纬度 95..90.5 越界
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	_, err = SuggestedWarpGrid(src, mustCRS(t, "EPSG:4326"), mustCRS(t, "EPSG:3857"))
	if err == nil {
		t.Fatal("纬度越界应当报错")
	}
	if strings.Contains(err.Error(), "采样点变换失败") {
		t.Fatalf("非法输入不应被当成失败点: %v", err)
	}
}
