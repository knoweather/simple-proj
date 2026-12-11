package proj

import (
	"errors"
	"fmt"
	"math"
)

// suggest.go — gdalwarp 的「建议输出网格」。
//
// SuggestedWarpGrid 复刻 GDAL 3.12 的 GDALSuggestedWarpOutput2
// (alg/gdaltransformer.cpp):沿源网格四条边采样、变换到目标 CRS、取包络,
// 再按 GDAL 的对角线像素数规则定像素大小、四舍五入出行列数,最后做边界
// 可达性修正与地理坐标钳位。只算网格几何,不读像素、不做重采样。
//
// 几个容易忽略、但会直接改变结果的细节(本实现逐条对齐):
//   - 采样步数 nSteps = clamp(round(min(W,H)/50), 20, 100),四边各 nSteps+1 点;
//   - 任一采样点变换失败(或反算回来对不上)时,退回 (nSteps+1)² 整幅网格;
//   - 像素大小 = 左上角到右下角的对角线距离 / 源网格对角线像素数,
//     因此目标像素恒为正方形 —— 即使目标 CRS 是经纬度;
//   - 行列数 = 包络宽/高除以像素大小后四舍五入(不是向上取整);
//   - 目标为地理 CRS 时,包络越过 ±180/±90 会被钳到边界并重算像素大小;
//   - 源图覆盖极点时(极点反算落在源图内),目标纬度扩展到 ±90。
//
// 经度边界:本库把经度规范到 [-180,180),世界范围 3857 栅格的东边缘会被
// 算成 -180。GDAL 那边 PROJ 保留 +180,所以这里显式把「源图东边缘上的
// -180」改回 +180(见 fixEastBoundary);源 CRS 本身是地理 CRS 时,采样走
// Transformer.transformGeo,避免 latlong 的反算先把 +180 折成 -180。
//
// 与 GDAL 的差异(有意为之,README 里也写明):
//   - 不支持 GCP/RPC/geoloc 与带旋转项的 geotransform,输入是轴对齐的 Grid;
//   - 不复刻 OGR TransformBounds 的额外致密化;对「源图四角落在地球视盘之外」
//     的 geos 全盘图,PROJ 的 antimeridian 处理会把经度包络扩到 [-180,180],
//     这里只取实际采样点的包络,可能窄一点(见 README 的说明);
//   - 失败点按本库的 ErrDomain 语义判定:定义域外算失败点,其余错误
//     (非法输入)直接报错,不静默跳过。

const (
	suggestStepPixels = 50
	suggestMinSteps   = 20
	suggestMaxSteps   = 100
	suggestMinPoints  = 10
	suggestBorderStep = 0.05
	suggestMaxInt     = math.MaxInt32 - 1
)

// SuggestedWarpGrid 为 src(定义在 srcCRS 上)推导出 dstCRS 上的输出网格,
// 对标 GDAL 的默认 warp 输出(未给 -te/-ts/-tr 时 gdalwarp 自己做的那次
// 几何推导)。
//
// 返回值是可以直接交给重采样器的 Grid:像素为正方形,原点在 (xmin, ymax),
// 行列数是整数。它不保证覆盖源图的每一个有效像素 —— 与 GDAL 一样,包络是
// 采样估计,弯曲的投影边缘可能被轻微低估;需要精确覆盖时请显式给出目标网格。
//
// 常见错误:srcCRS 与 dstCRS 为 nil、src 的宽高/像素尺寸非正、两个 CRS
// 之间无法建立 Transformer(例如只有一侧带 +towgs84 且另一侧不是 WGS84 系)、
// 或有效采样点少于 10 个(源图几乎整个落在投影定义域之外)。
func SuggestedWarpGrid(src Grid, srcCRS, dstCRS *CRS) (Grid, error) {
	if err := src.validate(); err != nil {
		return Grid{}, fmt.Errorf("proj: SuggestedWarpGrid 源网格: %w", err)
	}
	if srcCRS == nil || dstCRS == nil {
		return Grid{}, errors.New("proj: SuggestedWarpGrid: srcCRS/dstCRS 不能为 nil")
	}
	if srcCRS.Equals(dstCRS) {
		// GDAL 对同一 CRS(或空 CRS)直接回放源 geotransform。
		return src, nil
	}

	fwd, err := NewTransformer(srcCRS, dstCRS)
	if err != nil {
		return Grid{}, fmt.Errorf("proj: SuggestedWarpGrid 源→目标: %w", err)
	}
	rev, err := NewTransformer(dstCRS, srcCRS)
	if err != nil {
		return Grid{}, fmt.Errorf("proj: SuggestedWarpGrid 目标→源: %w", err)
	}
	// 输入侧是经纬度时(源/目标为地理 CRS)走 transformGeo,保留 +180。
	fwdT := warpTransform{tr: fwd, inputIsLonLat: srcCRS.IsGeographic()}
	revT := warpTransform{tr: rev, inputIsLonLat: dstCRS.IsGeographic()}

	steps := int(math.Floor(float64(min(src.Width, src.Height))/suggestStepPixels + 0.5))
	if steps < suggestMinSteps {
		steps = suggestMinSteps
	} else if steps > suggestMaxSteps {
		steps = suggestMaxSteps
	}
	geographic := dstCRS.IsGeographic()

	pts, err := sampleEdges(fwdT, src, steps)
	if err != nil {
		return Grid{}, err
	}
	// 地理源走 transformGeo,经度原样保留,不需要 ±180 修正;只有投影源
	// 的反算会把 +180 折成 -180。
	eastFix := geographic && !srcCRS.IsGeographic()
	if eastFix {
		fixEastBoundary(pts, float64(src.Width))
	}
	if !revertOK(revT, src, pts, steps) {
		pts, err = sampleGrid(fwdT, src, steps)
		if err != nil {
			return Grid{}, err
		}
		if eastFix {
			fixEastBoundary(pts, float64(src.Width))
		}
	}

	var (
		minX, minY, maxX, maxY float64
		first                  = true
		failed                 int
	)
	for _, p := range pts {
		if !p.ok {
			failed++
			continue
		}
		if first {
			minX, maxX, minY, maxY = p.x, p.x, p.y, p.y
			first = false
			continue
		}
		minX = math.Min(minX, p.x)
		maxX = math.Max(maxX, p.x)
		minY = math.Min(minY, p.y)
		maxY = math.Max(maxY, p.y)
	}
	if failed > len(pts)-suggestMinPoints {
		return Grid{}, fmt.Errorf(
			"proj: SuggestedWarpGrid: %d/%d 个采样点变换失败,无法确定输出范围", failed, len(pts))
	}

	// 源图覆盖极点时把目标纬度扩到 ±90。判据与 GDAL 相同:把目标极点
	// (0,±90) 反算到源 CRS,若落在源图内、且正算回来仍在极点,就认为
	// 源图包含该极点。
	if geographic && !srcCRS.IsGeographic() {
		for _, sign := range []float64{-1, 1} {
			latPole := 90 * sign
			sx, sy, err := revT.apply(0, latPole)
			if err != nil {
				continue
			}
			col, row := src.XYToPixel(sx, sy)
			eps := 1e-5
			if col < -eps || col > float64(src.Width)+eps || row < -eps || row > float64(src.Height)+eps {
				continue
			}
			_, fy, err := fwdT.apply(sx, sy)
			if err != nil || math.Abs(fy-latPole) > 1e-6 {
				continue
			}
			minX, maxX = -180, 180
			if sign < 0 {
				minY = latPole
			} else {
				maxY = latPole
			}
		}
	}

	// 像素大小沿用 GDAL 的对角线规则。
	dX, dY := maxX-minX, maxY-minY
	if pts[0].ok && pts[len(pts)-1].ok {
		dX = pts[len(pts)-1].x - pts[0].x
		dY = pts[len(pts)-1].y - pts[0].y
	}
	if dX == 0 || dY == 0 {
		dX, dY = maxX-minX, maxY-minY
	}
	diag := math.Hypot(dX, dY)
	pixel := diag / math.Hypot(float64(src.Width), float64(src.Height))
	if !(pixel > 0) || math.IsInf(pixel, 0) {
		return Grid{}, fmt.Errorf("proj: SuggestedWarpGrid: 推导出的像素大小非法(%v)", pixel)
	}

	pixels := int(math.Floor((maxX-minX)/pixel + 0.5))
	lines := int(math.Floor((maxY-minY)/pixel + 0.5))
	if pixels <= 0 || lines <= 0 {
		return Grid{}, fmt.Errorf("proj: SuggestedWarpGrid: 推导出的尺寸非法(%d×%d)", pixels, lines)
	}
	if pixels > suggestMaxInt || lines > suggestMaxInt {
		return Grid{}, fmt.Errorf("proj: SuggestedWarpGrid: 推导出的尺寸过大(%d×%d)", pixels, lines)
	}

	// GDAL 会检查包络的右边界/下边界是否还能反算回源图;不能时把像素
	// 略微缩小,最多试 5 档。对绝大多数网格第一档(原尺寸)就通过。
	pixelX, pixelY := pixel, pixel
	for _, ratio := range [...]float64{0, 0.001, 0.01, 0.1, 1} {
		try := pixelX - pixelX*ratio/float64(pixels)
		if !borderBad(revT, fwdT, src, minX, maxY, try, pixelY, pixels, lines, true) {
			pixelX = try
			break
		}
	}
	for _, ratio := range [...]float64{0, 0.001, 0.01, 0.1, 1} {
		try := pixelY - pixelY*ratio/float64(lines)
		if !borderBad(revT, fwdT, src, minX, maxY, pixelX, try, pixels, lines, false) {
			pixelY = try
			break
		}
	}

	// 重新对齐包络,并在目标为地理 CRS 时钳到 ±180/±90。
	if newMaxX := minX + float64(pixels)*pixelX; geographic &&
		((maxX <= 180 && newMaxX > 180) || maxX == 180) {
		maxX = 180
		pixelX = (maxX - minX) / float64(pixels)
	} else {
		maxX = newMaxX
	}
	if newMinY := maxY - float64(lines)*pixelY; geographic &&
		minY >= -90 && newMinY < -90 {
		minY = -90
		pixelY = (maxY - minY) / float64(lines)
	} else {
		minY = newMinY
	}

	out, err := NewGrid(pixels, lines, minX, maxY, pixelX, pixelY)
	if err != nil {
		return Grid{}, fmt.Errorf("proj: SuggestedWarpGrid: %w", err)
	}
	return out, nil
}

// warpTransform 给 Transformer 标记「输入已经是经纬度」:源 CRS 是地理 CRS
// 时跳过它的反算(transformGeo),否则照常 Transform。两者在数值上只在
// ±180 的哪一侧有区别。
type warpTransform struct {
	tr            *Transformer
	inputIsLonLat bool
}

func (w warpTransform) apply(x, y float64) (float64, float64, error) {
	if w.inputIsLonLat {
		return w.tr.transformGeo(x, y)
	}
	return w.tr.Transform(x, y)
}

// warpSample 是一个采样点:源像素坐标与它变换到目标 CRS 后的坐标。
type warpSample struct {
	col, row float64
	x, y     float64
	ok       bool
}

// sampleEdges 沿源图四条边各取 steps+1 个点(含四角),顺序与 GDAL 一致:
// 上、下、左、右。第一点是左上角,最后一点是右下角 —— 对角线规则依赖它。
func sampleEdges(fwd warpTransform, src Grid, steps int) ([]warpSample, error) {
	pts := make([]warpSample, 0, 4*(steps+1))
	w, h := float64(src.Width), float64(src.Height)
	step := 1 / float64(steps)
	ratio := func(i int) float64 {
		if i == steps {
			return 1
		}
		return float64(i) * step
	}
	add := func(col, row float64) error {
		s, err := transformSample(fwd, src, col, row)
		if err != nil {
			return err
		}
		pts = append(pts, s)
		return nil
	}
	for i := 0; i <= steps; i++ {
		if err := add(ratio(i)*w, 0); err != nil {
			return nil, err
		}
	}
	for i := 0; i <= steps; i++ {
		if err := add(ratio(i)*w, h); err != nil {
			return nil, err
		}
	}
	for i := 0; i <= steps; i++ {
		if err := add(0, ratio(i)*h); err != nil {
			return nil, err
		}
	}
	for i := 0; i <= steps; i++ {
		if err := add(w, ratio(i)*h); err != nil {
			return nil, err
		}
	}
	return pts, nil
}

// sampleGrid 是变换失败时的退路:整幅 (steps+1)² 网格,行主序。
func sampleGrid(fwd warpTransform, src Grid, steps int) ([]warpSample, error) {
	n := steps + 1
	pts := make([]warpSample, 0, n*n)
	w, h := float64(src.Width), float64(src.Height)
	for row := 0; row < n; row++ {
		for col := 0; col < n; col++ {
			s, err := transformSample(fwd, src,
				float64(col)*w/float64(steps), float64(row)*h/float64(steps))
			if err != nil {
				return nil, err
			}
			pts = append(pts, s)
		}
	}
	return pts, nil
}

// transformSample 把源像素坐标换算到目标 CRS。ErrDomain 记为失败点,
// 其余错误上抛(非法输入不该被当成「图幅之外」)。
func transformSample(fwd warpTransform, src Grid, col, row float64) (warpSample, error) {
	s := warpSample{col: col, row: row}
	x, y := src.PixelToXY(col, row)
	tx, ty, err := fwd.apply(x, y)
	if err != nil {
		if errors.Is(err, ErrDomain) {
			return s, nil
		}
		return s, fmt.Errorf("proj: SuggestedWarpGrid 源像素 (%g,%g): %w", col, row, err)
	}
	if math.IsNaN(tx) || math.IsNaN(ty) || math.IsInf(tx, 0) || math.IsInf(ty, 0) {
		return s, nil
	}
	s.x, s.y, s.ok = tx, ty, true
	return s, nil
}

// fixEastBoundary 把源图东边缘(x == Width)上被归一化成 -180 的经度改回
// +180。只应在目标为地理 CRS 时调用:此时包络的 x 就是经度,少这 360° 会
// 让世界范围栅格只剩一半或跨日界线时整个错位。
//
// 容差取 1e-6 度(赤道约 0.1 m):栅格元数据常把像素大小写成 39135.7585
// 这样的有限位小数,东边缘算出来是 -179.999999995 而不是 -180,用 1e-9
// 会漏判,进而让「左上角 → 右下角」的对角线宽度退化成近 0,输出尺寸爆掉。
func fixEastBoundary(pts []warpSample, width float64) {
	for i := range pts {
		if !pts[i].ok || pts[i].col != width {
			continue
		}
		if math.Abs(pts[i].x+180) < 1e-6 {
			pts[i].x = 180
		}
	}
}

// revertOK 检查采样点能否反算回源图:GDAL 用它识别「正算成功但不可逆」的
// 情况(极点、日界线附近的钳位),失败则改用整幅网格。
func revertOK(rev warpTransform, src Grid, pts []warpSample, steps int) bool {
	tolX := float64(src.Width) / float64(steps)
	tolY := float64(src.Height) / float64(steps)
	for _, p := range pts {
		if !p.ok {
			return false
		}
		x, y, err := rev.apply(p.x, p.y)
		if err != nil || math.IsNaN(x) || math.IsNaN(y) {
			return false
		}
		col, row := src.XYToPixel(x, y)
		if math.Abs(col-p.col) > tolX || math.Abs(row-p.row) > tolY {
			return false
		}
	}
	return true
}

// borderBad 复刻 GDAL 的 MustAdjustForRightBorder / MustAdjustForBottomBorder:
// 沿目标包络的右边界(或下边界)取 21 个点,反算到源图再正算回来;21 个点
// 全都对不上才算「边界不可达」。
func borderBad(rev, fwd warpTransform, src Grid, minX, maxY, pixelX, pixelY float64,
	pixels, lines int, right bool) bool {
	bad := 0
	for i := 0; i <= 20; i++ {
		r := float64(i) * suggestBorderStep
		if i == 20 {
			r = 1
		}
		var x, y float64
		if right {
			x, y = minX+float64(pixels)*pixelX, maxY-pixelY*r*float64(lines)
		} else {
			x, y = minX+pixelX*r*float64(pixels), maxY-float64(lines)*pixelY
		}
		sx, sy, err := rev.apply(x, y)
		if err != nil {
			bad++
			continue
		}
		col, row := src.XYToPixel(sx, sy)
		fx, fy, err := fwd.apply(src.PixelToXY(col, row))
		if err != nil || math.Abs(fx-x) > pixelX || math.Abs(fy-y) > pixelY {
			bad++
		}
	}
	return bad == 21
}
