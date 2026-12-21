package main

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	xdraw "golang.org/x/image/draw"
)

type libImage struct {
	path string
	fp   []float64
	img  image.Image
}

func fingerprint(img image.Image) []float64 {
	dst := image.NewGray(image.Rect(0, 0, 16, 16))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	fp := make([]float64, 256)
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			fp[y*16+x] = float64(dst.GrayAt(x, y).Y)
		}
	}
	return fp
}

func dist(a, b []float64) float64 {
	var d float64
	for i := range a {
		v := a[i] - b[i]
		d += v * v
	}
	return d / float64(len(a))
}

// extractLibrary 提取 PDF 内嵌的原始图片（无页面水印），用于替换单元格裁剪图
func extractLibrary(pdfPath string) ([]libImage, func()) {
	tmp, err := os.MkdirTemp("", "quoteimg")
	if err != nil {
		return nil, func() {}
	}
	cleanup := func() { os.RemoveAll(tmp) }
	if err := api.ExtractImagesFile(context.Background(), pdfPath, tmp, nil, model.NewDefaultConfiguration()); err != nil {
		cleanup()
		return nil, func() {}
	}
	entries, _ := os.ReadDir(tmp)
	var lib []libImage
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := strings.ToLower(e.Name())
		if !(strings.HasSuffix(n, ".jpg") || strings.HasSuffix(n, ".jpeg") || strings.HasSuffix(n, ".png")) {
			continue
		}
		p := filepath.Join(tmp, e.Name())
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil || img.Bounds().Dx() < 60 || img.Bounds().Dy() < 60 {
			continue
		}
		lib = append(lib, libImage{path: p, fp: fingerprint(img), img: img})
	}
	sort.Slice(lib, func(i, j int) bool { return lib[i].path < lib[j].path })
	return lib, cleanup
}

func matchLibrary(lib []libImage, cell image.Image) *libImage {
	if len(lib) == 0 || cell == nil {
		return nil
	}
	fp := fingerprint(cell)
	best := -1
	bestD := 1e18
	for i := range lib {
		d := dist(fp, lib[i].fp)
		if d < bestD {
			bestD = d
			best = i
		}
	}
	if best >= 0 && bestD < 6000 { // 相似度阈值内才采用原图
		return &lib[best]
	}
	return nil
}

var _ = color.Gray{}
