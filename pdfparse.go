package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	stddraw "image/draw"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gen2brain/go-fitz"
	_ "image/png"
	"github.com/xuri/excelize/v2"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	xdraw "golang.org/x/image/draw"
)

type Config struct {
	PDF        string            `json:"pdf"`
	Excel      string            `json:"excel"`
	Output     string            `json:"output"`
	WechatName string            `json:"wechat_name"`
	WechatID   string            `json:"wechat_id"`
	Title      string            `json:"title"`
	Subtitle   string            `json:"subtitle"`
	Note       string            `json:"note"`
	VideoMode  string            `json:"video_mode"`
	Videos     map[string]string `json:"videos"`
}

func loadConfig(exeDir string) Config {
	cfgPath := ""
	// 优先用 exe 同目录 config.json，其次命令行参数
	cfgPath = exeDir + string(os.PathSeparator) + "config.json"
	if len(os.Args) > 1 {
		if _, err := os.Stat(os.Args[1]); err == nil {
			cfgPath = os.Args[1]
		}
	}
	b, err := os.ReadFile(cfgPath)
	var cfg Config
	if err != nil {
		fmt.Println("未找到配置文件 config.json，已使用默认配置")
	} else {
		if err := json.Unmarshal(b, &cfg); err != nil {
			fmt.Println("config.json 格式错误:", err)
		}
	}
	if cfg.Output == "" {
		cfg.Output = "输出"
	}
	if cfg.Title == "" {
		cfg.Title = "烟花报价单"
	}
	if cfg.Subtitle == "" {
		cfg.Subtitle = "点击商品看大图/视频"
	}
	if cfg.Note == "" {
		cfg.Note = "报价以最终确认为准，运费及其他细节请联系商家。"
	}
	if cfg.VideoMode == "" {
		cfg.VideoMode = "auto"
	}
	if cfg.Videos == nil {
		cfg.Videos = map[string]string{}
	}
	return cfg
}

type parsedProduct struct {
	Name     string
	Price    int
	Unit     string
	Img      image.Image // 图示列图片
	ImgExtra image.Image // 右侧列图片（常为二维码/背面图）
	Video    string      // Excel 视频链接列
}

func parsePDF(pdfPath string) ([]parsedProduct, error) {
	doc, err := fitz.New(pdfPath)
	if err != nil {
		return nil, err
	}
	defer doc.Close()
	var out []parsedProduct
	rePrice := regexp.MustCompile(`^(\d+)\s*(.*)$`)
	for p := 0; p < doc.NumPage(); p++ {
		txt, _ := doc.Text(p)
		var rows [][2]string
		for _, ln := range strings.Split(txt, "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" || strings.HasPrefix(ln, "产品名称") || strings.Contains(ln, "NuYoah") || strings.Contains(ln, "moyan") || strings.Contains(ln, "Nu Yoah") {
				continue
			}
			i := strings.LastIndex(ln, " ")
			if i <= 0 {
				continue
			}
			name := strings.ReplaceAll(strings.TrimSpace(ln[:i]), "/ ", "/")
			price := strings.ReplaceAll(strings.TrimSpace(ln[i+1:]), "块", "")
			rows = append(rows, [2]string{name, price})
		}
		if len(rows) == 0 {
			continue
		}
		pageImg, err := doc.Image(p)
		if err != nil {
			return nil, err
		}
		cells, extras := detectCells(pageImg, len(rows))
		for i, r := range rows {
			raw := r[1]
			m := rePrice.FindStringSubmatch(raw)
			if m == nil {
				continue
			}
			num, _ := strconv.Atoi(m[1])
			unit := strings.TrimSpace(m[2])
			var photo, extra image.Image
			if i < len(cells) {
				photo = cells[i]
			}
			if i < len(extras) {
				extra = extras[i]
			}
			out = append(out, parsedProduct{Name: r[0], Price: num, Unit: unit, Img: photo, ImgExtra: extra})
		}
	}
	return out, nil
}

// detectCells 从渲染的页面图中找出表格每一行的"图示"单元格图片（自动裁剪+去白边）
func detectCells(img image.Image, rowCount int) ([]image.Image, []image.Image) {
	b := img.Bounds()
	W, H := b.Dx(), b.Dy()
	lum := func(x, y int) int {
		r, g, bl, _ := img.At(x, y).RGBA()
		return int((299*int(r>>8) + 587*int(g>>8) + 114*int(bl>>8)) / 1000)
	}
	// 水平线：该行暗像素超过 50% 宽度
	var hl []int
	for y := 0; y < H; y++ {
		cnt := 0
		for x := 0; x < W; x += 2 {
			if lum(x, y) < 110 {
				cnt++
			}
		}
		if cnt > (W/2)*50/100 {
			hl = append(hl, y)
		}
	}
	hl = groupLines(hl, 6)
	// 垂直线
	var vl []int
	for x := 0; x < W; x++ {
		cnt := 0
		for y := 0; y < H; y += 2 {
			if lum(x, y) < 110 {
				cnt++
			}
		}
		if cnt > (H/2)*80/100 {
			vl = append(vl, x)
		}
	}
	vl = groupLines(vl, 6)
	if os.Getenv("QTDEBUG") != "" { fmt.Println("PAGE", W, H, "hl=", hl, "vl=", vl) }
	// 行区间
	var bands [][2]int
	for i := 0; i+1 < len(hl); i++ {
		if hl[i+1]-hl[i] > H/80 {
			bands = append(bands, [2]int{hl[i], hl[i+1]})
		}
	}
	// 第一行是表头，其余为产品行
	if len(bands) > rowCount {
		bands = bands[len(bands)-rowCount:]
	}
	// 图示列：取第 3、4 条竖线之间（从左到右：左边框、名称|单价、单价|图示、图示|空列…）
	x1, x2 := 0, W
	if len(vl) >= 5 {
		x1, x2 = vl[2], vl[3]
	} else if len(vl) >= 4 {
		x1, x2 = vl[2], vl[3]
	} else {
		x1, x2 = W*26/100, W*62/100
	}
	// 右侧列（第4列）：常放二维码/背面图
	x1e, x2e := 0, 0
	if len(vl) >= 5 {
		x1e, x2e = vl[3], vl[4]
	}
	var cells, extras []image.Image
	for i := 0; i < rowCount; i++ {
		var y1, y2 int
		if i < len(bands) {
			y1, y2 = bands[i][0]+3, bands[i][1]-3
		} else {
			y1, y2 = 0, 0
		}
		if y2 <= y1+5 {
			cells = append(cells, nil)
			extras = append(extras, nil)
			continue
		}
		cells = append(cells, cropTrim(img, x1+3, y1, x2-3, y2, lum))
		var ex image.Image
		if x2e > x1e+10 {
			ex = cropTrim(img, x1e+3, y1, x2e-3, y2, lum)
		}
		extras = append(extras, ex)
	}
	return cells, extras
}

func groupLines(a []int, gap int) []int {
	var out []int
	for _, v := range a {
		if len(out) > 0 && v-out[len(out)-1] <= gap {
			continue
		}
		out = append(out, v)
	}
	return out
}

// cropTrim 在给定矩形内裁掉白色边缘，返回非空图片
func cropTrim(img image.Image, x1, y1, x2, y2 int, lum func(int, int) int) image.Image {
	b := img.Bounds()
	if x1 < b.Min.X { x1 = b.Min.X }
	if y1 < b.Min.Y { y1 = b.Min.Y }
	if x2 > b.Max.X { x2 = b.Max.X }
	if y2 > b.Max.Y { y2 = b.Max.Y }
	minX, minY, maxX, maxY := x2, y2, x1, y1
	found := false
	for y := y1; y < y2; y++ {
		for x := x1; x < x2; x++ {
			if lum(x, y) < 205 { // 忽略浅灰水印
				if x < minX { minX = x }
				if x > maxX { maxX = x }
				if y < minY { minY = y }
				if y > maxY { maxY = y }
				found = true
			}
		}
	}
	if !found || maxX-minX < 30 || maxY-minY < 30 {
		return nil
	}
	pad := 4
	minX -= pad; minY -= pad; maxX += pad; maxY += pad
	if minX < x1 { minX = x1 }; if minY < y1 { minY = y1 }
	if maxX > x2 { maxX = x2 }; if maxY > y2 { maxY = y2 }
	rect := image.Rect(minX, minY, maxX, maxY)
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	stddraw.Draw(dst, dst.Bounds(), img, rect.Min, stddraw.Src)
	return dst
}

func resizeJPEG(img image.Image, maxDim int, quality int) ([]byte, error) {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	scale := 1.0
	if sw > maxDim || sh > maxDim {
		if sw > sh { scale = float64(maxDim) / float64(sw) } else { scale = float64(maxDim) / float64(sh) }
	}
	dw, dh := int(float64(sw)*scale), int(float64(sh)*scale)
	if dw < 1 { dw = 1 }; if dh < 1 { dh = 1 }
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ===== 二维码 / 视频解析 =====
var httpClient = &http.Client{Timeout: 15 * time.Second}

func httpGet(url string) (string, string, error) {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.40")
	resp, err := httpClient.Do(req)
	if err != nil { return "", "", err }
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil { return "", "", err }
	return string(body), resp.Request.URL.String(), nil
}

func decodeQR(img image.Image) string {
	if img == nil { return "" }
	try := func(im image.Image) string {
		bmp, _ := gozxing.NewBinaryBitmapFromImage(im)
		qr := qrcode.NewQRCodeReader()
		res, err := qr.Decode(bmp, nil)
		if err != nil { return "" }
		return strings.TrimSpace(res.GetText())
	}
	if t := try(img); t != "" { return t }
	b := img.Bounds()
	for _, k := range []int{2, 3} {
		dst := image.NewRGBA(image.Rect(0, 0, b.Dx()*k, b.Dy()*k))
		xdraw.BiLinear.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
		if t := try(dst); t != "" { return t }
	}
	return ""
}

// resolveVideo 把二维码里的链接解析成视频直链；解析不出返回 ""
func resolveVideo(qrURL string) string {
	if qrURL == "" { return "" }
	// 1) app.if1f.com/?pXXXX
	if strings.Contains(qrURL, "app.if1f.com") || strings.Contains(qrURL, "if1f.com/?p") {
		body, _, err := httpGet(qrURL)
		if err == nil {
			if m := regexp.MustCompile(`"video"\s*:\s*"([^"]+)"`).FindStringSubmatch(body); m != nil {
				u := strings.ReplaceAll(m[1], `\/`, `/`)
				u = strings.ReplaceAll(u, `\u0026`, "&")
				u = strings.ReplaceAll(u, "http://alicdn.", "https://alicdn.")
				return u
			}
		}
		return ""
	}
	// 2) fwmall 商品页
	if strings.Contains(qrURL, "fwmall.com.cn") {
		body, finalURL, err := httpGet(qrURL)
		if err == nil {
			store := "5"
			if m := regexp.MustCompile(`[?&]s=(\d+)`).FindStringSubmatch(finalURL + " " + body); m != nil { store = m[1] }
			if m := regexp.MustCompile(`goods_id=(\d+)`).FindStringSubmatch(qrURL); m != nil {
				api := "https://v2.fwmall.com.cn/api/wxmall/goods/goodsDetail?productId=" + m[1] + "&store_id=" + store
				ab, _, err := httpGet(api)
				if err == nil {
					if mm := regexp.MustCompile(`"video_url_com"\s*:\s*"([^"]+)"`).FindStringSubmatch(ab); mm != nil {
						return strings.ReplaceAll(mm[1], `\/`, `/`)
					}
				}
			}
		}
		return ""
	}
	// 3) fireworks-online.cn
	if strings.Contains(qrURL, "fireworks-online.cn") {
		body, _, err := httpGet(qrURL)
		if err != nil { return "" }
		if m := regexp.MustCompile(`<video[^>]+src="([^"]+\.mp4[^"]*)"`).FindStringSubmatch(body); m != nil {
			u := strings.ReplaceAll(m[1], "&amp;", "&"); u = strings.ReplaceAll(u, "http://alicdn.", "https://alicdn."); return u
		}
		if m := regexp.MustCompile(`(/common/video\.html\?[^'"\s]+)`).FindStringSubmatch(body); m != nil {
			u := qrURL
			if pu, perr := url.Parse(qrURL); perr == nil {
				u = pu.Scheme + "://" + pu.Host
			}
			vb, _, err := httpGet(u + m[1])
			if err == nil {
				if mm := regexp.MustCompile(`https?://[^'"<>\s]+\.mp4[^'"<>\s]*`).FindStringSubmatch(vb); mm != nil {
					return mm[0]
				}
			}
		}
		return ""
	}
	return ""
}

func videoSizeMax() int { return 420 }
func absInt(x int) int { if x < 0 { return -x }; return x }
func _unused() { _ = math.Abs(float64(1)); _ = sort.Ints; _ = base64.StdEncoding }

// ===== Excel 输入支持 =====
func parseExcel(path string) ([]parsedProduct, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("Excel 是空的")
	}
	// 表头列定位
	colName, colPrice, colImg, colQR, colVid := 0, 1, 2, 3, 4
	for i, h := range rows[0] {
		h = strings.TrimSpace(h)
		switch {
		case strings.Contains(h, "产品名称") || strings.Contains(h, "商品名称") || h == "名称":
			colName = i
		case strings.Contains(h, "单价") || strings.Contains(h, "价格") || strings.Contains(h, "售价"):
			colPrice = i
		case strings.Contains(h, "图片") || strings.Contains(h, "图示"):
			colImg = i
		case strings.Contains(h, "二维码"):
			colQR = i
		case strings.Contains(h, "视频"):
			colVid = i
		}
	}
	// 读取图片（按单元格）
	imgByCell := map[string]image.Image{}
	if cells, err := f.GetPictureCells(sheet); err == nil {
		for _, cell := range cells {
			pics, err := f.GetPictures(sheet, cell)
			if err != nil || len(pics) == 0 {
				continue
			}
			for _, pic := range pics {
				im, _, err := image.Decode(bytes.NewReader(pic.File))
				if err == nil {
					imgByCell[cell] = im
					break
				}
			}
		}
	}
	rePrice := regexp.MustCompile(`^(\d+)\s*(.*)$`)
	colCell := func(col, row int) string {
		name, _ := excelize.CoordinatesToCellName(col+1, row+1)
		return name
	}
	var out []parsedProduct
	for r := 1; r < len(rows); r++ {
		row := rows[r]
		if colName >= len(row) || strings.TrimSpace(row[colName]) == "" {
			continue
		}
		name := strings.TrimSpace(row[colName])
		priceRaw := ""
		if colPrice < len(row) {
			priceRaw = strings.ReplaceAll(strings.TrimSpace(row[colPrice]), "块", "")
		}
		m := rePrice.FindStringSubmatch(priceRaw)
		if m == nil {
			continue
		}
		num, _ := strconv.Atoi(m[1])
		unit := strings.TrimSpace(m[2])
		var photo, extra image.Image
		if im, ok := imgByCell[colCell(colImg, r)]; ok {
			photo = im
		}
		if colQR != colImg {
			if im, ok := imgByCell[colCell(colQR, r)]; ok {
				extra = im
			}
		}
		vid := ""
		if colVid < len(row) {
			vid = strings.TrimSpace(row[colVid])
		}
		out = append(out, parsedProduct{Name: name, Price: num, Unit: unit, Img: photo, ImgExtra: extra, Video: vid})
	}
	return out, nil
}
