#!/usr/bin/env python3
# 生成 xcheck/warp_grid_ref.json:GDAL 的「建议输出网格」金标。
#
# 金标事实源是 GDAL(通过 rasterio 调用 GDALSuggestWarpOutput2),不是本库的
# 算法 —— 这样 SuggestedWarpGrid 才是被独立实现检验的。
#
# 运行(需要 rasterio,它会自带 GDAL):
#   python xcheck/gen_warp_grid.py
#
# 只有「源图四角都在投影定义域内」的用例才会收进来。geos 全盘图的四角落在
# 视盘外,PROJ 的 antimeridian 处理会把经度包络扩到 [-180,180],而本库只取
# 实际采样点的包络;这类用例的差异是已知且有意的,不放进精确对拍。
import json
from pathlib import Path

import rasterio
from rasterio.warp import calculate_default_transform

# (id, 源 CRS, 目标 CRS, 宽, 高, [xmin, ymin, xmax, ymax])
CASES = [
    ("world3857", "EPSG:3857", "EPSG:4326", 1024, 1024,
     [-20037508.342789244, -20037508.342789244, 20037508.342789244, 20037508.342789244]),
    ("world3857_wide", "EPSG:3857", "EPSG:4326", 2048, 1024,
     [-20037508.342789244, -20037508.342789244, 20037508.342789244, 20037508.342789244]),
    ("beijing3857", "EPSG:3857", "EPSG:4326", 1000, 800,
     [12900000.0, 4800000.0, 13000000.0, 4900000.0]),
    ("world4326", "EPSG:4326", "EPSG:3857", 720, 360, [-180.0, -90.0, 180.0, 90.0]),
    ("region4326", "EPSG:4326", "EPSG:3857", 200, 100, [100.0, 20.0, 110.0, 30.0]),
    ("utm4326", "+proj=utm +zone=50 +ellps=WGS84", "EPSG:4326", 800, 600,
     [200000.0, 4000000.0, 900000.0, 4700000.0]),
    ("utm3857", "+proj=utm +zone=50 +ellps=WGS84", "EPSG:3857", 800, 600,
     [200000.0, 4000000.0, 900000.0, 4700000.0]),
    ("lcc4326", "+proj=lcc +lat_1=25 +lat_2=47 +lat_0=0 +lon_0=105 +ellps=WGS84", "EPSG:4326",
     1200, 900, [-2000000.0, 1000000.0, 2500000.0, 6000000.0]),
    ("lcc3857", "+proj=lcc +lat_1=25 +lat_2=47 +lat_0=0 +lon_0=105 +ellps=WGS84", "EPSG:3857",
     1200, 900, [-2000000.0, 1000000.0, 2500000.0, 6000000.0]),
    ("stere_south4326", "+proj=stere +lat_0=-90 +lat_ts=-70 +lon_0=0 +ellps=WGS84", "EPSG:4326",
     900, 900, [-3000000.0, -3000000.0, 3000000.0, 3000000.0]),
    ("stere_north4326", "+proj=stere +lat_0=90 +lat_ts=70 +lon_0=0 +ellps=WGS84", "EPSG:4326",
     900, 900, [-6000000.0, -6000000.0, 6000000.0, 6000000.0]),
    # lon_0=0 且不跨日界线:geos 的几何本身可以精确对拍。
    ("geos_center4326", "+proj=geos +h=35785831 +lon_0=0 +ellps=WGS84", "EPSG:4326",
     900, 900, [-3500000.0, -3500000.0, 3500000.0, 3500000.0]),
    # 源图覆盖极点:目标纬度应被扩到 ±90。
    ("pole3857", "EPSG:3857", "EPSG:4326", 512, 512,
     [-20037508.342789244, -242528680.94374272, 20037508.342789244, 242528680.94374272]),
    ("small3857", "EPSG:3857", "EPSG:4326", 10, 8,
     [12900000.0, 4800000.0, 13000000.0, 4900000.0]),
    ("big3857", "EPSG:3857", "EPSG:4326", 6000, 4000,
     [-20037508.342789244, -20037508.342789244, 20037508.342789244, 20037508.342789244]),
    ("antimeridian3857", "EPSG:3857", "EPSG:4326", 300, 200,
     [19000000.0, -1000000.0, 20037508.342789244, 1000000.0]),
    ("same4326", "EPSG:4326", "EPSG:4326", 360, 180, [-180.0, -90.0, 180.0, 90.0]),
]


def main():
    cases = []
    for cid, src, dst, w, h, (left, bottom, right, top) in CASES:
        tr, out_w, out_h = calculate_default_transform(
            src, dst, w, h, left=left, bottom=bottom, right=right, top=top)
        case = {
            "id": cid,
            "src": src,
            "dst": dst,
            "width": w,
            "height": h,
            "extent": [left, bottom, right, top],
            "want": {
                "width": out_w,
                "height": out_h,
                "xmin": tr.c,
                "ymax": tr.f,
                "dx": tr.a,
                "dy": -tr.e,
            },
        }
        cases.append(case)

    doc = {
        "generator": "rasterio %s / GDAL %s" % (rasterio.__version__, rasterio.__gdal_version__),
        "note": "GDALSuggestedWarpOutput2 的输出;geos 全盘图(四角在视盘外)不在精确对拍范围内。",
        "cases": cases,
    }
    out = Path(__file__).with_name("warp_grid_ref.json")
    out.write_text(json.dumps(doc, indent=1, ensure_ascii=False) + "\n",
                   encoding="utf-8", newline="\n")
    print("wrote", out, len(cases), "cases")


if __name__ == "__main__":
    main()
