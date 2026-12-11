package proj

import (
	"fmt"
	"math"
)

// grid.go — 规则栅格几何(只描述坐标,不含数据、不含 CRS)。
//
// 这是栅格重投影需要的像素网格抽象:一个左上角、像素宽高和行列数。
// 它不持有像素值,也不绑定 CRS —— CRS 由调用方给出(本包的
// SuggestedWarpGrid,或 simple-sat 的 geom.AreaDefinition)。
//
// 约定与 GDAL 的 geotransform、simple-sat 的 AreaDefinition 一致:
//   - 行 0 在上、列 0 在左;
//   - (XMin, YMax) 是左上像素的**外边缘**,不是像素中心;
//   - DX、DY 是像素宽/高,必须 > 0;行号向下增大时 y 减小;
//   - 像素 (col, row) 的中心是
//     (XMin + (col+0.5)·DX, YMax - (row+0.5)·DY)。
//
// 零值不可用:Width/Height 非正或 DX/DY 非正时坐标换算没有意义。
// 请用 NewGrid 构造。字段导出是为了能直接对照 GeoTIFF 的
// ModelPixelScale/ModelTiepoint 之类的栅格元数据;构造后应视为只读,
// 与 CRS 一样不保证并发改写安全。
type Grid struct {
	// XMin、YMax 是左上像素外边缘的 x/y,单位与所属 CRS 一致(米或度)。
	XMin, YMax float64
	// DX、DY 是像素宽/高,单位与所属 CRS 一致,必须为正。
	DX, DY float64
	// Width、Height 是列数、行数,必须为正。
	Width, Height int
}

// NewGrid 校验并构造一个 Grid。
//
// 拒绝 NaN/Inf、非正的宽高与像素尺寸,不做任何修正:栅格元数据错一位,
// 整幅图就会静默偏移,所以这里只接受自洽的输入。
func NewGrid(width, height int, xmin, ymax, dx, dy float64) (Grid, error) {
	g := Grid{XMin: xmin, YMax: ymax, DX: dx, DY: dy, Width: width, Height: height}
	if err := g.validate(); err != nil {
		return Grid{}, fmt.Errorf("proj: NewGrid: %w", err)
	}
	return g, nil
}

// validate 检查 Grid 的不变量。NewGrid 与 SuggestedWarpGrid 共用。
func (g Grid) validate() error {
	if g.Width <= 0 {
		return fmt.Errorf("宽度 %d 必须 > 0", g.Width)
	}
	if g.Height <= 0 {
		return fmt.Errorf("高度 %d 必须 > 0", g.Height)
	}
	for _, v := range []struct {
		name string
		val  float64
	}{
		{"XMin", g.XMin}, {"YMax", g.YMax}, {"DX", g.DX}, {"DY", g.DY},
	} {
		if math.IsNaN(v.val) || math.IsInf(v.val, 0) {
			return fmt.Errorf("%s=%v 非有限", v.name, v.val)
		}
	}
	if g.DX <= 0 {
		return fmt.Errorf("DX=%v 必须 > 0", g.DX)
	}
	if g.DY <= 0 {
		return fmt.Errorf("DY=%v 必须 > 0", g.DY)
	}
	return nil
}

// Bounds 返回外边缘范围 (xmin, ymin, xmax, ymax)。
// xmax = XMin + Width·DX,ymin = YMax - Height·DY。
func (g Grid) Bounds() (xmin, ymin, xmax, ymax float64) {
	return g.XMin, g.YMax - float64(g.Height)*g.DY,
		g.XMin + float64(g.Width)*g.DX, g.YMax
}

// PixelToXY 把浮点像素坐标 (col, row) 换成 CRS 坐标。像素中心是
// (col+0.5, row+0.5),所以传整数 col/row 得到的是像素左上角。col/row
// 可以为负或超出图幅:重采样需要图幅外的位置,这里不做范围检查。
func (g Grid) PixelToXY(col, row float64) (x, y float64) {
	return g.XMin + col*g.DX, g.YMax - row*g.DY
}

// XYToPixel 是 PixelToXY 的逆:CRS 坐标 → 浮点像素坐标。不做范围检查,
// 返回的 col/row 可能落在 [0,Width]×[0,Height] 之外。
func (g Grid) XYToPixel(x, y float64) (col, row float64) {
	return (x - g.XMin) / g.DX, (g.YMax - y) / g.DY
}

// Contains 报告浮点像素坐标是否落在图幅内:[0,Width)×[0,Height)。
// 外边缘(x == Width)不算在内;NaN 返回 false。
func (g Grid) Contains(col, row float64) bool {
	if math.IsNaN(col) || math.IsNaN(row) {
		return false
	}
	return col >= 0 && col < float64(g.Width) && row >= 0 && row < float64(g.Height)
}
