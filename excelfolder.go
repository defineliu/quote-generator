package main

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type excelRecord struct {
	Name     string
	PriceRaw string
	Video    string
	Img      []byte
	ImgExt   string
	QR       []byte
	QRExt    string
}

// 读取报价单.xlsx（当前模板列：A 名称 B 单价 C 图片 D 二维码图 E 视频链接）
func readExcelRecords(path string) ([]excelRecord, error) {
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
	imgByCell := map[string][]byte{}
	extByCell := map[string]string{}
	if cells, err := f.GetPictureCells(sheet); err == nil {
		for _, cell := range cells {
			pics, err := f.GetPictures(sheet, cell)
			if err != nil || len(pics) == 0 {
				continue
			}
			imgByCell[cell] = pics[0].File
			ext := strings.ToLower(pics[0].Extension)
			if strings.Contains(ext, "png") {
				extByCell[cell] = "png"
			} else {
				extByCell[cell] = "jpeg"
			}
		}
	}
	var out []excelRecord
	for r := 1; r < len(rows); r++ {
		row := rows[r]
		get := func(i int) string {
			if i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		name := get(0)
		if name == "" {
			continue
		}
		rec := excelRecord{Name: name, PriceRaw: get(1), Video: get(4)}
		rec.Img = imgByCell[fmt.Sprintf("C%d", r+1)]
		rec.ImgExt = extByCell[fmt.Sprintf("C%d", r+1)]
		rec.QR = imgByCell[fmt.Sprintf("D%d", r+1)]
		rec.QRExt = extByCell[fmt.Sprintf("D%d", r+1)]
		if rec.ImgExt == "" {
			rec.ImgExt = "jpeg"
		}
		if rec.QRExt == "" {
			rec.QRExt = "jpeg"
		}
		out = append(out, rec)
	}
	return out, nil
}

// 根据 烟花 文件夹里的图片完善记录：已有→换图；没有→新增（价格 999）
// 文件命名：商品名.jpg 为主图；商品名-二维码.jpg 为二维码图
func syncFolderImages(recs []excelRecord, folder string) ([]excelRecord, int, int) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return recs, 0, 0
	}
	mainImgs := map[string]string{}
	qrImgs := map[string]string{}
	var names []string
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(n, "~$") || strings.HasPrefix(n, ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(n))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" {
			continue
		}
		base := strings.TrimSuffix(n, filepath.Ext(n))
		if strings.HasSuffix(base, "-二维码") {
			prod := strings.TrimSuffix(base, "-二维码")
			qrImgs[prod] = filepath.Join(folder, n)
			if !seen[prod] {
				seen[prod] = true
				names = append(names, prod)
			}
		} else {
			mainImgs[base] = filepath.Join(folder, n)
			if !seen[base] {
				seen[base] = true
				names = append(names, base)
			}
		}
	}
	sort.Strings(names)
	replaced := 0
	added := 0
	norm := func(s string) string {
		s = strings.ReplaceAll(s, "/", "、")
		s = strings.ReplaceAll(s, " ", "")
		return s
	}
	index := map[string]int{}
	for i, r := range recs {
		index[norm(r.Name)] = i
	}
	for _, name := range names {
		readFile := func(p string) ([]byte, string, bool) {
			if p == "" {
				return nil, "", false
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, "", false
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext == ".png" {
				return b, "png", true
			}
			return b, "jpeg", true
		}
		if i, ok := index[norm(name)]; ok {
			changed := false
			if b, ext, ok2 := readFile(mainImgs[name]); ok2 && !bytes.Equal(recs[i].Img, b) {
				recs[i].Img = b
				recs[i].ImgExt = ext
				changed = true
			}
			if b, ext, ok2 := readFile(qrImgs[name]); ok2 && !bytes.Equal(recs[i].QR, b) {
				recs[i].QR = b
				recs[i].QRExt = ext
				changed = true
			}
			if changed {
				replaced++
			}
		} else {
			rec := excelRecord{Name: name, PriceRaw: "999"}
			rec.ImgExt = "jpeg"
			rec.QRExt = "jpeg"
			if b, ext, ok2 := readFile(mainImgs[name]); ok2 {
				rec.Img = b
				rec.ImgExt = ext
			}
			if b, ext, ok2 := readFile(qrImgs[name]); ok2 {
				rec.QR = b
				rec.QRExt = ext
			}
			recs = append(recs, rec)
			index[norm(name)] = len(recs) - 1
			added++
		}
	}
	return recs, replaced, added
}

type wpsEntry struct {
	id   string
	rid  string
	cell string
	alt  string
	file []byte
	ext  string
	w, h int
}

// 按 WPS 嵌入单元格图片格式重写 报价单.xlsx
func writeWPSXlsx(path string, recs []excelRecord) error {
	xl := excelize.NewFile()
	sheet := "报价单"
	xl.SetSheetName("Sheet1", sheet)
	headers := []string{"产品名称", "销售单价", "图片", "二维码图(可选)", "视频链接(可选)"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		xl.SetCellValue(sheet, cell, h)
	}
	xl.SetColWidth(sheet, "A", "A", 28)
	xl.SetColWidth(sheet, "B", "B", 14)
	xl.SetColWidth(sheet, "C", "C", 22)
	xl.SetColWidth(sheet, "D", "D", 22)
	xl.SetColWidth(sheet, "E", "E", 45)
	style, _ := xl.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 12}, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"}})
	xl.SetCellStyle(sheet, "A1", "E1", style)

	var entries []wpsEntry
	seq := 0
	addImg := func(cell string, data []byte, ext string, alt string) {
		if len(data) == 0 {
			return
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return
		}
		seq++
		h := md5.Sum([]byte(fmt.Sprintf("%s-%d", alt, seq)))
		id := "ID_" + strings.ToUpper(hex.EncodeToString(h[:]))
		rid := fmt.Sprintf("rId%d", seq)
		xl.SetCellFormula(sheet, cell, fmt.Sprintf(`_xlfn.DISPIMG("%s",1)`, id))
		entries = append(entries, wpsEntry{id: id, rid: rid, cell: cell, alt: alt, file: data, ext: ext, w: cfg.Width, h: cfg.Height})
	}
	for i, r := range recs {
		row := i + 2
		xl.SetCellValue(sheet, fmt.Sprintf("A%d", row), r.Name)
		xl.SetCellValue(sheet, fmt.Sprintf("B%d", row), r.PriceRaw)
		addImg(fmt.Sprintf("C%d", row), r.Img, r.ImgExt, r.Name)
		addImg(fmt.Sprintf("D%d", row), r.QR, r.QRExt, r.Name+"二维码")
		if r.Video != "" {
			xl.SetCellValue(sheet, fmt.Sprintf("E%d", row), r.Video)
		}
		xl.SetRowHeight(sheet, row, 88)
	}
	xl.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	tmp, err := os.CreateTemp("", "quote-*.xlsx")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpName)
	if err := xl.SaveAs(tmpName); err != nil {
		return err
	}
	// 输出到同目录再替换，避免直接写被占用
	outTmp := path + ".tmp"
	os.Remove(outTmp)
	if err := postProcessWPS(tmpName, outTmp, entries); err != nil {
		return err
	}
	if err := os.Rename(outTmp, path); err != nil {
		// 目标可能被 WPS 占用：保留 .tmp 并返回错误
		return fmt.Errorf("无法写入 %s（可能正被 WPS 打开，请关闭后重试）: %v", path, err)
	}
	return nil
}

func postProcessWPS(src, dst string, entries []wpsEntry) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	read := func(name string) string {
		for _, f := range zr.File {
			if f.Name == name {
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				rc.Close()
				return string(b)
			}
		}
		return ""
	}
	ctXML := read("[Content_Types].xml")
	relsXML := read("xl/_rels/workbook.xml.rels")
	sheetXML := read("xl/worksheets/sheet1.xml")

	hasPNG := false
	for _, e := range entries {
		if e.ext == "png" {
			hasPNG = true
		}
	}
	ins := ""
	if !strings.Contains(ctXML, `Extension="jpeg"`) {
		ins += `<Default Extension="jpeg" ContentType="image/jpeg"/>`
	}
	if hasPNG && !strings.Contains(ctXML, `Extension="png"`) {
		ins += `<Default Extension="png" ContentType="image/png"/>`
	}
	if ins != "" {
		if i := strings.Index(ctXML, "<Types"); i >= 0 {
			if j := strings.Index(ctXML[i:], ">"); j >= 0 {
				pos := i + j + 1
				ctXML = ctXML[:pos] + ins + ctXML[pos:]
			}
		}
	}
	if !strings.Contains(ctXML, "cellimages.xml") {
		ctXML = strings.Replace(ctXML, "</Types>", `<Override PartName="/xl/cellimages.xml" ContentType="application/vnd.wps-officedocument.cellimage+xml"/></Types>`, 1)
	}
	if !strings.Contains(relsXML, "cellimages.xml") {
		relsXML = strings.Replace(relsXML, "</Relationships>", `<Relationship Id="rIdWpsCellImg" Type="http://www.wps.cn/officeDocument/2020/cellImage" Target="cellimages.xml"/></Relationships>`, 1)
	}
	sheetXML = strings.ReplaceAll(sheetXML, "&#34;", "&quot;")
	re := regexp.MustCompile(`(<f>(_xlfn\.DISPIMG\(&quot;(ID_[0-9A-Fa-f]+)&quot;,1\))</f>)</c>`)
	sheetXML = re.ReplaceAllString(sheetXML, `<f>$2</f><v>=DISPIMG(&quot;$3&quot;,1)</v></c>`)

	var ci, cir strings.Builder
	ci.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	ci.WriteString(`<etc:cellImages xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:etc="http://www.wps.cn/officeDocument/2017/etCustomData">`)
	cir.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	cir.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, e := range entries {
		scale := 0.38
		cx := int(float64(e.w) * scale * 9525)
		cy := int(float64(e.h) * scale * 9525)
		ci.WriteString(fmt.Sprintf(`<etc:cellImage><xdr:pic><xdr:nvPicPr><xdr:cNvPr id="%d" name="%s" descr="%s"/><xdr:cNvPicPr/></xdr:nvPicPr><xdr:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></xdr:blipFill><xdr:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></xdr:spPr></xdr:pic></etc:cellImage>`, i+2, e.id, xmlEsc(e.alt), e.rid, cx, cy))
		ext := "jpeg"
		if e.ext == "png" {
			ext = "png"
		}
		cir.WriteString(fmt.Sprintf(`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image%d.%s"/>`, e.rid, i+1, ext))
	}
	ci.WriteString(`</etc:cellImages>`)
	cir.WriteString(`</Relationships>`)

	outf, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer outf.Close()
	zw := zip.NewWriter(outf)
	add := func(name string, data []byte) {
		w, _ := zw.Create(name)
		w.Write(data)
	}
	for _, f := range zr.File {
		if f.Name == "[Content_Types].xml" || f.Name == "xl/_rels/workbook.xml.rels" || f.Name == "xl/worksheets/sheet1.xml" {
			continue
		}
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		add(f.Name, b)
	}
	add("xl/worksheets/sheet1.xml", []byte(sheetXML))
	add("[Content_Types].xml", []byte(ctXML))
	add("xl/_rels/workbook.xml.rels", []byte(relsXML))
	add("xl/cellimages.xml", []byte(ci.String()))
	add("xl/_rels/cellimages.xml.rels", []byte(cir.String()))
	for i, e := range entries {
		ext := "jpeg"
		if e.ext == "png" {
			ext = "png"
		}
		add(fmt.Sprintf("xl/media/image%d.%s", i+1, ext), e.file)
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return nil
}

func xmlEsc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// 金额字符串解析（如 "999"、"15一根"、"10块3包"）
func parsePriceRaw(raw string) (int, string, bool) {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "块", "")
	re := regexp.MustCompile(`^(\d+)\s*(.*)$`)
	m := re.FindStringSubmatch(raw)
	if m == nil {
		return 0, "", false
	}
	n, _ := strconv.Atoi(m[1])
	return n, strings.TrimSpace(m[2]), true
}

func recordsToProducts(recs []excelRecord) []parsedProduct {
	var out []parsedProduct
	for _, r := range recs {
		n, unit, ok := parsePriceRaw(r.PriceRaw)
		if !ok {
			continue
		}
		var img, qr image.Image
		if len(r.Img) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(r.Img)); err == nil {
				img = im
			}
		}
		if len(r.QR) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(r.QR)); err == nil {
				qr = im
			}
		}
		out = append(out, parsedProduct{Name: r.Name, Price: n, Unit: unit, Img: img, ImgExtra: qr, Video: r.Video})
	}
	return out
}
