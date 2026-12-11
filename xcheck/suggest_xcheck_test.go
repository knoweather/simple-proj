package xcheck

// suggest_xcheck_test.go —— SuggestedWarpGrid 与 GDAL 的对拍。
//
// 金标由 xcheck/gen_warp_grid.py 用 rasterio 调 GDAL 3.12.2 的
// GDALSuggestedWarpOutput2 生成(见 warp_grid_ref.json)。本文件只做消费:
// 不依赖 Python/GDAL,文件缺失时 t.Skip。
//
// 判据:
//   - 行列数必须完全相等;
//   - 原点与像素大小的误差不超过 1e-4 个像素(几何量,与米/度单位无关)。
//     这个门远小于 GDAL 与 PROJ 版本差异带来的量(亚微米级),又能抓住
//     任何一次「差一个采样点/少一次取整」的算法错误。

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	proj "github.com/knoweather/simple-proj"
)

type warpGridDoc struct {
	Cases []warpGridCase `json:"cases"`
}

type warpGridCase struct {
	ID     string     `json:"id"`
	Src    string     `json:"src"`
	Dst    string     `json:"dst"`
	Width  int        `json:"width"`
	Height int        `json:"height"`
	Extent [4]float64 `json:"extent"`
	Want   struct {
		Width  int     `json:"width"`
		Height int     `json:"height"`
		XMin   float64 `json:"xmin"`
		YMax   float64 `json:"ymax"`
		DX     float64 `json:"dx"`
		DY     float64 `json:"dy"`
	} `json:"want"`
}

func TestSuggestedWarpGrid(t *testing.T) {
	raw, err := os.ReadFile("warp_grid_ref.json")
	if err != nil {
		t.Skipf("缺少 warp_grid_ref.json(用 xcheck/gen_warp_grid.py 生成): %v", err)
	}
	var doc warpGridDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析 warp_grid_ref.json: %v", err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("warp_grid_ref.json 没有用例")
	}

	for _, c := range doc.Cases {
		c := c
		t.Run(c.ID, func(t *testing.T) {
			srcCRS, err := proj.Parse(c.Src)
			if err != nil {
				t.Fatalf("解析源 CRS %q: %v", c.Src, err)
			}
			dstCRS, err := proj.Parse(c.Dst)
			if err != nil {
				t.Fatalf("解析目标 CRS %q: %v", c.Dst, err)
			}
			dx := (c.Extent[2] - c.Extent[0]) / float64(c.Width)
			dy := (c.Extent[3] - c.Extent[1]) / float64(c.Height)
			src, err := proj.NewGrid(c.Width, c.Height, c.Extent[0], c.Extent[3], dx, dy)
			if err != nil {
				t.Fatalf("构造源网格: %v", err)
			}

			got, err := proj.SuggestedWarpGrid(src, srcCRS, dstCRS)
			if err != nil {
				t.Fatalf("SuggestedWarpGrid: %v", err)
			}
			if got.Width != c.Want.Width || got.Height != c.Want.Height {
				t.Fatalf("尺寸 = %d×%d,GDAL 为 %d×%d",
					got.Width, got.Height, c.Want.Width, c.Want.Height)
			}

			// 1e-4 像素:原点位置的门用各自轴上的像素大小换算。
			check := func(name string, got, want, pixel float64) {
				t.Helper()
				tol := 1e-4 * pixel
				if math.Abs(got-want) > tol {
					t.Errorf("%s = %.17g,GDAL 为 %.17g(差 %.3g > %.3g)",
						name, got, want, math.Abs(got-want), tol)
				}
			}
			check("xmin", got.XMin, c.Want.XMin, c.Want.DX)
			check("ymax", got.YMax, c.Want.YMax, c.Want.DY)
			check("dx", got.DX, c.Want.DX, c.Want.DX)
			check("dy", got.DY, c.Want.DY, c.Want.DY)
		})
	}
}
