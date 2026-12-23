package main

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type P struct {
	ID   int
	Name string
	Num  int
	Unit string
	Img  string
}

var videoMap = map[int]string{}
var extMap = map[int]string{}

func waitExit() {
	fmt.Println()
	fmt.Println("按回车键退出...")
	bufio.NewReader(os.Stdin).ReadString(0x0a)
}

func main() {
	defer waitExit()
	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)
	cfg := loadConfig(exeDir)

	resolve := func(name string) string {
		if name == "" {
			return ""
		}
		if filepath.IsAbs(name) {
			return name
		}
		cand := filepath.Join(exeDir, name)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
		if len(os.Args) > 1 {
			c2 := filepath.Join(filepath.Dir(os.Args[1]), name)
			if _, err := os.Stat(c2); err == nil {
				return c2
			}
		}
		return name
	}
	var parsed []parsedProduct
	var err error
	if cfg.Excel != "" {
		excelPath := resolve(cfg.Excel)
		if _, e := os.Stat(excelPath); e == nil {
			fmt.Println("读取 Excel:", excelPath)
			recs, rerr := readExcelRecords(excelPath)
			if rerr == nil {
				folder := filepath.Join(filepath.Dir(excelPath), "烟花")
				recs2, replaced, added := syncFolderImages(recs, folder)
				if replaced > 0 || added > 0 {
					fmt.Printf("烟花文件夹：换图 %d 款，新增 %d 款（新商品单价 999）\n", replaced, added)
					if werr := writeWPSXlsx(excelPath, recs2); werr != nil {
						fmt.Println("警告：写回报价单.xlsx 失败：", werr)
						fmt.Println("（若表格正被 WPS 打开，请关闭后再运行一次）")
					} else {
						fmt.Println("已更新:", excelPath)
					}
					recs = recs2
				}
				parsed = recordsToProducts(recs)
			} else {
				fmt.Println("Excel 解析失败:", rerr)
			}
		}
	}
	if len(parsed) == 0 {
		pdfPath := resolve(cfg.PDF)
		if pdfPath == "" {
			fmt.Println("请在 config.json 里填写 excel 或 pdf 文件名")
			return
		}
		fmt.Println("读取 PDF:", pdfPath)
		parsed, err = parsePDF(pdfPath)
		if err != nil || len(parsed) == 0 {
			fmt.Println("解析 PDF 失败:", err)
			return
		}
	}
	fmt.Println("解析到产品数:", len(parsed))

	outDir := cfg.Output
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(exeDir, outDir)
	}
	os.MkdirAll(filepath.Join(outDir, "images"), 0755)

	ps := make([]P, 0, len(parsed))
	for i, pp := range parsed {
		id := i + 1
		mainImg := pp.Img
		if mainImg == nil { mainImg = pp.ImgExtra }
		imgRel := ""
		if mainImg != nil {
			if data, err := resizeJPEG(mainImg, 420, 72); err == nil {
				name := fmt.Sprintf("%03d.jpg", id)
				if err := os.WriteFile(filepath.Join(outDir, "images", name), data, 0644); err == nil {
					imgRel = "images/" + name
				}
			}
		}
		ps = append(ps, P{ID: id, Name: pp.Name, Num: pp.Price, Unit: pp.Unit, Img: imgRel})
		// Excel 里的视频链接列
		if v := strings.TrimSpace(pp.Video); v != "" && strings.HasPrefix(v, "http") {
			if strings.Contains(v, ".mp4") || strings.Contains(v, ".m3u8") {
				videoMap[id] = v
			} else {
				extMap[id] = v
			}
		}
		// 手动指定视频优先级最高
		if v := strings.TrimSpace(cfg.Videos[pp.Name]); v != "" {
			if strings.HasPrefix(v, "http") && (strings.Contains(v, ".mp4") || strings.Contains(v, ".m3u8")) {
				videoMap[id] = v
			} else {
				extMap[id] = v
			}
		}
		// 自动识别：解码图片上的二维码并解析视频直链
		if cfg.VideoMode == "auto" && videoMap[id] == "" {
			qr := ""
			if pp.Img != nil { qr = decodeQR(pp.Img) }
			if qr == "" && pp.ImgExtra != nil { qr = decodeQR(pp.ImgExtra) }
			if qr != "" {
				if v := resolveVideo(qr); v != "" {
					videoMap[id] = v
					fmt.Println("  视频:", pp.Name, "->", v)
				} else if strings.Contains(qr, "weixin.qq.com") == false {
					extMap[id] = qr
				}
			}
		}
	}
	fmt.Println("视频数量:", len(videoMap), "外部视频页数量:", len(extMap))
	counts := map[string]int{"all": len(ps)}
	cls := func(n int) string {
		switch {
		case n <= 20:
			return "a"
		case n <= 100:
			return "b"
		case n <= 500:
			return "c"
		default:
			return "d"
		}
	}
	for _, p := range ps {
		counts[cls(p.Num)]++
	}

	var cards strings.Builder
	for _, p := range ps {
		imgTag := ""
		mediaCls := "media"
		if p.Img != "" {
			imgTag = fmt.Sprintf(`<img src="%s" alt="%s" loading="lazy">`, p.Img, html.EscapeString(p.Name))
		} else {
			mediaCls = "media noimg"
			imgTag = "暂无图示"
		}
		vid := videoMap[p.ID]
		vidAttr := ""
		vidTag := ""
		videoEl := ""
		if vid != "" {
			vidAttr = ` data-vid="1"`
			vidTag = `<span class="vid-tag">▶ 视频</span>`
			videoEl = fmt.Sprintf("\n      <video class=\"lb-video\" controls playsinline webkit-playsinline preload=\"none\" poster=\"%s\" src=\"%s\"></video>", p.Img, html.EscapeString(vid))
		}
		priceUnit := ""
		capUnit := ""
		if p.Unit != "" {
			priceUnit = fmt.Sprintf(`<span class="unit">/%s</span>`, html.EscapeString(p.Unit))
			capUnit = " /" + html.EscapeString(p.Unit)
		}
		var qtyChips strings.Builder
		for i := 1; i <= 20; i++ {
			checkedAttr := ""
			if i == 1 {
				checkedAttr = " checked"
			}
			prev := i - 1
			if prev < 1 {
				prev = 1
			}
			next := i + 1
			if next > 20 {
				next = 20
			}
			fmt.Fprintf(&qtyChips, `<input class="qr" type="radio" name="q%d" id="q%d-%d"%s><label class="sminus" for="q%d-%d">−</label><span class="snum">%d</span><label class="splus" for="q%d-%d">+</label>`, p.ID, p.ID, i, checkedAttr, p.ID, prev, i, p.ID, next)
		}
		ext := ""
		if e := extMap[p.ID]; e != "" {
			ext = fmt.Sprintf(`<br><a href="%s" target="_blank" rel="noopener">打开原视频页</a>`, html.EscapeString(e))
		}
		fmt.Fprintf(&cards, "\n    <article class=\"card\" id=\"p%d\" data-price=\"%d\"%s>\n      <input class=\"lb-chk\" type=\"checkbox\" id=\"lb%d\" aria-label=\"查看%s大图\">\n      <input class=\"sel-chk\" type=\"checkbox\" id=\"sel%d\" aria-label=\"选购%s\">\n      <label class=\"%s\" for=\"lb%d\" aria-label=\"查看%s大图\">%s%s</label>%s\n      <a class=\"lb-mask\" href=\"?c=%d\" aria-label=\"关闭\"></a>\n      <a class=\"lb-close\" href=\"?c=%d\" aria-label=\"关闭\">✕</a>\n      <div class=\"lb-cap\">%s · ¥%d%s%s</div>\n      <div class=\"info\">\n        <div class=\"name\">%s</div>\n        <div class=\"bottom-row\">\n          <div class=\"price\"><span class=\"cur\">¥</span>%d%s</div>\n          <label class=\"btn-buy\" for=\"sel%d\"><span class=\"t-buy\">选购</span><span class=\"t-done\">已选 ✓</span></label>\n        </div>\n        <div class=\"qty-row\">\n          <span class=\"qty-label\">数量</span>\n          <span class=\"qty-js\"><button class=\"qty-btn qty-minus\" type=\"button\" aria-label=\"减少\">−</button><span class=\"qty-num\">1</span><button class=\"qty-btn qty-plus\" type=\"button\" aria-label=\"增加\">+</button></span>\n          <span class=\"qty-nojs\">%s</span>\n        </div>\n      </div>\n    </article>",
			p.ID, p.Num, vidAttr, p.ID, html.EscapeString(p.Name), p.ID, html.EscapeString(p.Name), mediaCls, p.ID, html.EscapeString(p.Name), imgTag, vidTag, videoEl, p.ID, p.ID, html.EscapeString(p.Name), p.Num, capUnit, ext, html.EscapeString(p.Name), p.Num, priceUnit, p.ID, qtyChips.String())
	}

	css := `
  :root { --red:#c62828; --red-deep:#8e1b1b; --gold:#d4a017; --bg:#f6f1ea; --card:#fff; --ink:#2b2320; --ink-2:#6b5f58; --line:#e9dfd2; --shadow:0 6px 22px rgba(90,40,20,.10); }
  * { box-sizing:border-box; -webkit-tap-highlight-color:transparent; }
  html,body { margin:0; padding:0; }
  body { font-family:"PingFang SC","Hiragino Sans GB","Microsoft YaHei","Noto Sans SC",sans-serif; background:var(--bg); color:var(--ink); line-height:1.5; padding-bottom:100px; }
  .wrap { max-width:1180px; margin:0 auto; padding:0 10px 28px; }
  header { background:linear-gradient(160deg,var(--red) 0%,var(--red-deep) 100%); color:#fff; padding:16px 14px 20px; text-align:center; position:relative; overflow:hidden; }
  header::after { content:""; position:absolute; left:0; right:0; bottom:0; height:5px; background:repeating-linear-gradient(90deg,var(--gold) 0 18px,transparent 18px 36px); opacity:.8; }
  header h1 { margin:0; font-size:20px; letter-spacing:2px; font-weight:700; }
  header .sub { margin-top:4px; font-size:12px; color:#ffe9c4; letter-spacing:.5px; }
  .marquee { overflow:hidden; background:#fff4d6; border-bottom:1px solid #f0d58a; white-space:nowrap; }
  .marquee-track { display:inline-block; white-space:nowrap; padding:8px 0; animation:marquee-move 14s linear infinite; }
  .mq-item { display:inline-block; padding-right:60px; font-size:14px; font-weight:700; color:#a03a00; }
  .mq-item b { color:var(--red); }
  @keyframes marquee-move { from { transform:translateX(0); } to { transform:translateX(-50%); } }
  .noscript-tip { background:#fff4d6; color:#7a4a00; border-bottom:1px solid #f0d58a; padding:12px 14px; font-size:13.5px; line-height:1.65; text-align:center; }
  .toolbar { display:flex; align-items:center; gap:8px; margin-top:10px; background:var(--card); border:1px solid var(--line); border-radius:12px; box-shadow:var(--shadow); padding:7px 10px; }
  .toolbar label { font-size:13px; font-weight:600; color:var(--ink); flex-shrink:0; }
  .toolbar select { font-family:inherit; font-size:13px; color:var(--ink); background:#f7f2ea; border:1px solid var(--line); border-radius:8px; padding:5px 8px; min-width:120px; max-width:60%; }
  .result-count { margin-left:auto; font-size:12px; color:var(--ink-2); white-space:nowrap; }
  .grid { display:flex; flex-wrap:wrap; margin:5px -4px 0; }
  .card { width:calc(20% - 8px); margin:4px; background:var(--card); border-radius:10px; overflow:hidden; box-shadow:0 2px 8px rgba(90,40,20,.08); border:1px solid var(--line); display:flex; flex-direction:column; }
  .card.hide { display:none; }
  @media (max-width:1100px) { .card { width:calc(25% - 8px); } }
  @media (max-width:860px)  { .card { width:calc(33.333% - 8px); } }
  @media (max-width:640px)  { .card { width:calc(50% - 8px); } }
  .media { position:relative; display:flex; align-items:center; justify-content:center; width:100%; height:100px; padding:0; border:0; font-family:inherit; background:#fff; cursor:pointer; overflow:hidden; text-decoration:none; }
  .media img { max-width:100%; max-height:100%; width:auto; height:auto; display:block; background:#fff; transition:transform .25s ease; }
  .media:hover img, .media:active img { transform:scale(1.05); }
  .media.noimg { background:#faf6ef; color:var(--ink-2); font-size:11px; text-align:center; padding:6px; }
  .vid-tag { position:absolute; right:4px; top:4px; background:rgba(198,40,40,.9); color:#fff; font-size:9.5px; line-height:1; padding:3px 6px; border-radius:99px; pointer-events:none; }
  .info { padding:5px 7px 7px; display:flex; flex-direction:column; gap:2px; flex:1; }
  .name { font-size:12px; font-weight:700; line-height:1.3; color:var(--ink); }
  .bottom-row { margin-top:auto; padding-top:4px; display:flex; align-items:center; justify-content:space-between; gap:4px; border-top:1px dashed var(--line); }
  .price { font-size:15px; font-weight:800; color:var(--red); line-height:1.1; white-space:nowrap; }
  .price .cur { font-size:10px; font-weight:700; margin-right:1px; }
  .price .unit { font-size:10px; font-weight:500; color:var(--ink-2); margin-left:1px; }
  .sel-chk { position:absolute; opacity:0; width:1px; height:1px; margin:0; pointer-events:none; }
  .btn-buy { flex-shrink:0; display:inline-flex; align-items:center; justify-content:center; border:1.5px solid var(--red); color:var(--red); background:#fff; border-radius:99px; padding:6px 14px; font-size:13.5px; font-weight:700; font-family:inherit; cursor:pointer; user-select:none; }
  .btn-buy .t-done { display:none; }
  .sel-chk:checked ~ .info .btn-buy { background:var(--red); color:#fff; }
  .sel-chk:checked ~ .info .btn-buy .t-buy { display:none; }
  .sel-chk:checked ~ .info .btn-buy .t-done { display:inline; }
  .qty-row { display:none; align-items:center; gap:6px; margin-top:6px; padding-top:6px; border-top:1px dashed var(--line); font-size:12px; color:var(--ink-2); }
  .sel-chk:checked ~ .info .qty-row { display:flex; }
  article:has(.sel-chk:checked) { border-color:var(--red); box-shadow:0 0 0 1px var(--red) inset; }
  .qty-label { margin-right:auto; }
  .qty-js { display:inline-flex; align-items:center; gap:8px; }
  .qty-nojs { display:none; }
  .qty-btn { width:32px; height:32px; line-height:1; border:1px solid var(--line); background:#f7f2ea; border-radius:8px; font-size:20px; color:var(--ink); cursor:pointer; font-family:inherit; padding:0; }
  .qty-num { min-width:22px; text-align:center; font-size:16px; font-weight:700; color:var(--ink); }
  .qr { position:absolute; opacity:0; width:1px; height:1px; pointer-events:none; }
  .sminus, .splus { display:none; width:32px; height:32px; line-height:1; border:1px solid var(--line); background:#f7f2ea; border-radius:8px; font-size:20px; color:var(--ink); cursor:pointer; align-items:center; justify-content:center; }
  .snum { display:none; min-width:24px; text-align:center; font-size:16px; font-weight:700; color:var(--ink); }
  .qr:checked + .sminus, .qr:checked + .sminus + .snum, .qr:checked + .sminus + .snum + .splus { display:inline-flex; }
  .cart-bar { position:sticky; top:0; z-index:95; margin-top:8px; display:flex; flex-direction:column; gap:4px; padding:8px 12px; background:rgba(255,255,255,.97); border:1px solid var(--line); border-radius:12px; box-shadow:var(--shadow); }
  .cart-tip { font-size:12px; color:var(--ink-2); text-align:center; }
  .cart-tip b { color:var(--red); }
  .cart-row { display:flex; align-items:center; justify-content:space-between; gap:10px; }
  .cart-info { font-size:14px; color:var(--ink); }
  .cart-info b { color:var(--red); font-size:16px; }
  .btn-done { border:0; background:linear-gradient(135deg,var(--red),#e0452b); color:#fff; border-radius:99px; padding:12px 30px; font-size:16px; font-weight:700; font-family:inherit; cursor:pointer; box-shadow:0 3px 10px rgba(198,40,40,.3); display:inline-flex; align-items:center; justify-content:center; text-decoration:none; }
  .nojs-done { display:none; }
  #nojs-hint { position:absolute; opacity:0; width:1px; height:1px; pointer-events:none; }
  .nojs-panel { display:none; position:fixed; left:0; top:0; right:0; bottom:0; z-index:300; background:rgba(0,0,0,.8); align-items:center; justify-content:center; padding:20px; }
  #nojs-hint:checked ~ .nojs-panel { display:flex; }
  .nojs-card { background:#fff; border-radius:14px; padding:18px 16px; max-width:320px; text-align:center; font-size:14px; color:var(--ink); line-height:1.7; }
  .nojs-card b { color:var(--red); }
  .nojs-close { display:inline-block; margin-top:12px; background:var(--red); color:#fff; border-radius:99px; padding:8px 26px; font-weight:700; cursor:pointer; }
  .foot { margin-top:14px; text-align:center; font-size:12px; color:var(--ink-2); line-height:1.8; padding:0 8px; }
  .modal { position:fixed; top:0; left:0; right:0; bottom:0; z-index:200; display:none; align-items:center; justify-content:center; background:rgba(0,0,0,.85); padding:14px; }
  .modal.open { display:flex; }
  .modal-box { position:relative; width:100%; max-width:430px; display:flex; flex-direction:column; align-items:center; }
  .modal-close { position:absolute; top:6px; right:6px; z-index:2; width:36px; height:36px; border-radius:50%; border:0; background:#eee; color:#333; font-size:20px; line-height:1; cursor:pointer; display:flex; align-items:center; justify-content:center; }
  .done-box { background:#fff; border-radius:14px; padding:18px 16px 16px; width:100%; max-width:430px; align-items:stretch; }
  .done-title { font-size:16px; font-weight:700; color:var(--red); text-align:center; margin-bottom:8px; }
  .done-tip { font-size:14px; color:var(--ink); text-align:center; margin-bottom:10px; }
  .done-tip b { color:var(--red); }
  #done-text { width:100%; min-height:150px; border:1px solid var(--line); border-radius:10px; padding:8px 10px; font-size:13px; line-height:1.6; color:var(--ink); background:#faf6ef; font-family:inherit; resize:none; box-sizing:border-box; }
  /* 纯 CSS 大图/视频预览（不依赖脚本，点击商品图即放大） */
  .lb-mask, .lb-close, .lb-video, .lb-cap { display:none; }
  .lb-mask { text-decoration:none; }
  .lb-close { position:fixed; top:14px; right:14px; z-index:170; width:38px; height:38px; border-radius:50%; background:rgba(255,255,255,.22); color:#fff; font-size:20px; line-height:1; text-decoration:none; align-items:center; justify-content:center; }
  .lb-cap { position:fixed; left:0; right:0; bottom:20px; z-index:165; text-align:center; color:#fff; font-size:14px; font-weight:600; padding:0 16px; text-shadow:0 1px 4px rgba(0,0,0,.6); }
  .lb-cap a { color:#ffd9a8; font-size:12.5px; font-weight:400; text-decoration:underline; }
  .lb-chk { position:absolute; opacity:0; width:1px; height:1px; margin:0; pointer-events:none; }
  .lb-mask { cursor:pointer; }
  .lb-close { cursor:pointer; }
  .lb-chk:checked ~ .lb-mask { display:block; position:fixed; left:0; top:0; right:0; bottom:0; z-index:150; background:rgba(0,0,0,.86); }
  .lb-chk:checked ~ .lb-close { display:flex; }
  .lb-chk:checked ~ .lb-cap { display:block; }
  .lb-chk:checked ~ .media { position:fixed; left:50%; top:50%; transform:translate(-50%,-50%); z-index:160; width:auto; height:auto; max-width:92vw; max-height:74vh; background:transparent; overflow:visible; }
  .lb-chk:checked ~ .media img { max-width:92vw; max-height:74vh; width:auto; height:auto; border-radius:10px; box-shadow:0 10px 40px rgba(0,0,0,.55); }
  .lb-chk:checked ~ .media.noimg { background:#222; color:#fff; font-size:15px; padding:40px 24px; border-radius:12px; }
  .lb-chk:checked ~ .media .vid-tag { display:none; }
  .card[data-vid="1"] .lb-chk:checked ~ .media { display:none; }
  .card[data-vid="1"] .lb-chk:checked ~ .lb-video { display:block; position:fixed; left:50%; top:50%; transform:translate(-50%,-50%); z-index:161; max-width:92vw; max-height:70vh; width:auto; height:auto; background:#000; border-radius:10px; }
`

	htmlDoc := `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover">
<meta name="format-detection" content="telephone=no">
<meta name="robots" content="noindex, nofollow">
<title>烟花报价单（选购版）</title>
<style>` + css + `</style>
<noscript><style>.cart-info{display:none}.cart-row{justify-content:center}.btn-done#btn-done{display:none}.nojs-done{display:inline-flex}.qty-js{display:none}.qty-nojs{display:inline-flex;align-items:center;gap:8px}</style></noscript>
</head>
<body>
<noscript>
  <div class="noscript-tip">
    当前是文件预览：选购、选数量可以点，但「选好了」复制清单需要在手机浏览器里打开。<br>
    请点右上角「…」→「用其他浏览器打开」→ 选择手机浏览器（如 vivo 浏览器 / Chrome）。
  </div>
</noscript>

<header>
  <h1>烟花报价单</h1>
  <div class="sub">2026年烟花价格表 · 共 ` + strconv.Itoa(len(ps)) + ` 款 · 点击商品看大图/视频</div>
</header>
<div class="marquee" aria-label="购买联系方式">
  <div class="marquee-track">
    <span class="mq-item">购买请添加微信：<b class="mq-name">微信名</b>，微信号：<b class="mq-id">微信号</b></span>
    <span class="mq-item">购买请添加微信：<b class="mq-name">微信名</b>，微信号：<b class="mq-id">微信号</b></span>
  </div>
</div>

<div class="wrap">
  <div class="cart-bar" id="cart-bar">
    <div class="cart-tip">选好后点「选好了」复制清单，发送给微信：<b id="tip-wechat"></b></div>
    <div class="cart-row">
      <div class="cart-info">已选 <b id="cart-count">0</b> 款，共 <b id="cart-qty">0</b> 件</div>
      <button class="btn-done" id="btn-done" type="button">选好了</button>
      <label class="btn-done nojs-done" for="nojs-hint">选好了</label>
    </div>
  </div>

  <div class="toolbar">
    <label for="price-filter">价格筛选</label>
    <select id="price-filter">
      <option value="all">全部（` + strconv.Itoa(counts["all"]) + `）</option>
      <option value="a">20元及以下（` + strconv.Itoa(counts["a"]) + `）</option>
      <option value="b">21–100元（` + strconv.Itoa(counts["b"]) + `）</option>
      <option value="c">101–500元（` + strconv.Itoa(counts["c"]) + `）</option>
      <option value="d">500元以上（` + strconv.Itoa(counts["d"]) + `）</option>
    </select>
    <div class="result-count" id="result-count">共 ` + strconv.Itoa(len(ps)) + ` 款</div>
  </div>

  <main>
  <div class="grid" id="product-grid">` + cards.String() + `
  </div>
  </main>

  <div class="foot">
    <div>价格与图示均来自《2026年nuyoah烟花价格表（新）》；报价以最终确认为准，运费及其他细节请联系商家。</div>
  </div>
</div>
<input type="checkbox" id="nojs-hint">
<div class="nojs-panel">
  <div class="nojs-card">
    当前是微信文件预览，无法自动复制清单。<br>
    请点右上角「…」→<b>用其他浏览器打开</b>→ 选手机浏览器，<br>
    打开后再点「选好了」，即可复制清单发送给微信：<b id="nojs-wechat">xxx</b>。<br>
    <label class="nojs-close" for="nojs-hint">知道了</label>
  </div>
</div>

<div class="modal" id="done-modal" role="dialog" aria-modal="true" aria-label="选购清单">
  <div class="modal-box">
    <div class="done-box">
      <button class="modal-close" id="done-close" aria-label="关闭">✕</button>
      <div class="done-title" id="done-title">已复制到剪贴板</div>
      <div class="done-tip">请把清单发送给微信：<b id="done-wechat"></b></div>
      <textarea id="done-text" readonly></textarea>
    </div>
  </div>
</div>

<script>
/* 微信名 / 微信号（由 config.json 生成） */
var WECHAT_NAME = "微信名";
var WECHAT_ID = "微信号";

(function () {
  /* ===== 价格筛选 ===== */
  var select = document.getElementById("price-filter");
  var cards = document.querySelectorAll(".card");
  var countEl = document.getElementById("result-count");
  function cls(n) { return n <= 20 ? "a" : n <= 100 ? "b" : n <= 500 ? "c" : "d"; }
  function applyFilter(v) {
    var shown = 0;
    for (var j = 0; j < cards.length; j++) {
      var ok = v === "all" || cls(parseInt(cards[j].getAttribute("data-price"), 10)) === v;
      cards[j].className = ok ? "card" : "card hide";
      if (ok) shown++;
    }
    if (countEl) countEl.textContent = "共 " + shown + " 款";
  }
  select.addEventListener("change", function () { applyFilter(this.value); });

  /* ===== 选购 / 清单 ===== */
  var grid = document.getElementById("product-grid");
  var cartBar = document.getElementById("cart-bar");
  var cartCount = document.getElementById("cart-count");
  var cartQty = document.getElementById("cart-qty");
  var doneModal = document.getElementById("done-modal");
  var doneClose = document.getElementById("done-close");
  var doneTitle = document.getElementById("done-title");
  var doneText = document.getElementById("done-text");
  var CONTACT = WECHAT_NAME + "（微信号：" + WECHAT_ID + "）";
  var doneWechat = document.getElementById("done-wechat");
  var tipWechat = document.getElementById("tip-wechat");
  if (doneWechat) doneWechat.textContent = CONTACT;
  if (tipWechat) tipWechat.textContent = CONTACT;
  var nojsWechat = document.getElementById("nojs-wechat");
  if (nojsWechat) nojsWechat.textContent = CONTACT;
  var mqNames = document.querySelectorAll(".mq-name");
  var mqIds = document.querySelectorAll(".mq-id");
  for (var mq = 0; mq < mqNames.length; mq++) mqNames[mq].textContent = WECHAT_NAME;
  for (var mq2 = 0; mq2 < mqIds.length; mq2++) mqIds[mq2].textContent = WECHAT_ID;

  function getCard(el) {
    while (el && el !== grid) {
      if (el.className && (" " + el.className + " ").indexOf(" card ") > -1) return el;
      el = el.parentNode;
    }
    return null;
  }
  function checked(card) {
    var c = card.querySelector(".sel-chk");
    return !!(c && c.checked);
  }
  function cardQty(card) {
    var el = card.querySelector(".qty-num");
    var n = parseInt(el ? el.textContent : "1", 10);
    if (isNaN(n) || n < 1) n = 1;
    return n;
  }
  function updateCart() {
    var all = grid.querySelectorAll(".card");
    var kinds = 0, qty = 0;
    for (var i = 0; i < all.length; i++) {
      if (checked(all[i])) { kinds++; qty += cardQty(all[i]); }
    }
    cartCount.textContent = String(kinds);
    cartQty.textContent = String(qty);
  }
  grid.addEventListener("change", function (e) {
    var t = e.target;
    if (!getCard(t)) return;
    updateCart();
  });
  grid.addEventListener("click", function (e) {
    var t = e.target;
    var cls = " " + (t.className || "") + " ";
    var plus = cls.indexOf(" qty-plus ") > -1;
    var minus = cls.indexOf(" qty-minus ") > -1;
    if (!plus && !minus) return;
    var c = getCard(t);
    if (!c) return;
    var el = c.querySelector(".qty-num");
    var n = cardQty(c) + (plus ? 1 : -1);
    if (n < 1) n = 1;
    if (n > 999) n = 999;
    el.textContent = String(n);
    var chk = c.querySelector(".sel-chk");
    if (chk) chk.checked = true;
    updateCart();
  });
  updateCart();

  function buildListText() {
    var all = grid.querySelectorAll(".card");
    var lines = ["烟花报价单选购清单"];
    var idx = 0;
    for (var i = 0; i < all.length; i++) {
      if (!checked(all[i])) continue;
      idx++;
      lines.push(idx + ". " + all[i].querySelector(".name").textContent + " × " + cardQty(all[i]));
    }
    return lines.join("\n");
  }
  function fallbackCopy(text) {
    try {
      var ta = document.createElement("textarea");
      ta.value = text;
      ta.style.position = "fixed";
      ta.style.top = "-1000px";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.focus();
      ta.select();
      try { ta.setSelectionRange(0, 99999); } catch (e) {}
      var ok = document.execCommand("copy");
      document.body.removeChild(ta);
      return ok;
    } catch (e) { return false; }
  }
  function showDone(ok, text) {
    doneText.value = text;
    doneTitle.textContent = ok ? "已复制到剪贴板" : "自动复制失败，请长按下方文字手动复制";
    if (!ok) {
      try { doneText.focus(); doneText.select(); } catch (e) {}
    }
    doneModal.className = "modal open";
    document.body.style.overflow = "hidden";
  }
  document.getElementById("btn-done").addEventListener("click", function () {
    var text = buildListText();
    if (text === "烟花报价单选购清单") return;
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () {
        showDone(true, text);
      }, function () {
        var ok = fallbackCopy(text);
        showDone(ok, text);
      });
    } else {
      var ok = fallbackCopy(text);
      showDone(ok, text);
    }
  });
  doneClose.addEventListener("click", function () {
    doneModal.className = "modal";
    document.body.style.overflow = "";
  });
  doneModal.addEventListener("click", function (e) {
    if (e.target === doneModal) { doneModal.className = "modal"; document.body.style.overflow = ""; }
  });
  document.addEventListener("keydown", function (e) {
    if ((e.key === "Escape" || e.keyCode === 27) && doneModal.className.indexOf("open") > -1) {
      doneModal.className = "modal"; document.body.style.overflow = "";
    }
  });

  /* 大图/视频弹层：与手机返回手势配合，并控制视频暂停 */
  function pauseAllVideos() {
    var vs = document.querySelectorAll(".lb-video");
    for (var vi = 0; vi < vs.length; vi++) {
      try { vs[vi].pause(); } catch (e) {}
    }
  }
  function closeAllLights() {
    var cs = document.querySelectorAll(".lb-chk");
    for (var ci = 0; ci < cs.length; ci++) cs[ci].checked = false;
    pauseAllVideos();
  }
  function findCard(el) {
    while (el && el.nodeType === 1) {
      if (el.className && (" " + el.className + " ").indexOf(" card ") > -1) return el;
      el = el.parentNode;
    }
    return null;
  }
  var lbPushed = false;
  document.addEventListener("click", function (e) {
    var t = e.target;
    var cls = " " + (t.className || "") + " ";
    if (cls.indexOf(" media ") > -1) {
      var card = findCard(t);
      if (!card) return;
      var chk = card.querySelector(".lb-chk");
      if (!chk) return;
      e.preventDefault();
      if (chk.checked) {
        chk.checked = false;
        pauseAllVideos();
        if (lbPushed) { lbPushed = false; try { history.back(); } catch (err) {} }
      } else {
        closeAllLights();
        chk.checked = true;
        try { history.pushState({ lb: 1 }, ""); lbPushed = true; } catch (err) { try { location.hash = "lb"; lbPushed = true; } catch (e2) { lbPushed = false; } }
      }
    } else if (cls.indexOf(" lb-close ") > -1 || cls.indexOf(" lb-mask ") > -1) {
      var card2 = findCard(t);
      if (!card2) return;
      var chk2 = card2.querySelector(".lb-chk");
      if (chk2 && chk2.checked) {
        e.preventDefault();
        chk2.checked = false;
        pauseAllVideos();
        if (lbPushed) { lbPushed = false; try { history.back(); } catch (err) {} }
      }
    }
  });
  window.addEventListener("popstate", function () {
    closeAllLights();
    lbPushed = false;
  });
  window.addEventListener("hashchange", function () {
    closeAllLights();
    lbPushed = false;
  });
})();
</script>
</body>
</html>
`

	// 把配置里的微信名/微信号写入页面
	htmlDoc = strings.Replace(htmlDoc, `var WECHAT_NAME = "微信名";`, `var WECHAT_NAME = `+strconv.Quote(cfg.WechatName)+`;`, 1)
	htmlDoc = strings.Replace(htmlDoc, `var WECHAT_ID = "微信号";`, `var WECHAT_ID = `+strconv.Quote(cfg.WechatID)+`;`, 1)
	htmlDoc = strings.ReplaceAll(htmlDoc, `>微信名<`, `>`+html.EscapeString(cfg.WechatName)+`<`)
	htmlDoc = strings.ReplaceAll(htmlDoc, `>微信号<`, `>`+html.EscapeString(cfg.WechatID)+`<`)
	if err := os.WriteFile(filepath.Join(outDir, "index.html"), []byte(htmlDoc), 0644); err != nil {
		panic(err)
	}

	// ===== 查看版（去掉选购、数量、选好了、购物车相关代码） =====
	viewDoc := htmlDoc
	// remove cart bar (between cart-bar div and toolbar)
	if a := strings.Index(viewDoc, `<div class="cart-bar" id="cart-bar">`); a >= 0 {
		if b := strings.Index(viewDoc[a:], `<div class="toolbar">`); b >= 0 {
			viewDoc = viewDoc[:a] + viewDoc[a+b:]
		}
	}
	// remove nojs hint + nojs panel + done modal (between nojs-hint input and <script>)
	if a := strings.Index(viewDoc, `<input type="checkbox" id="nojs-hint">`); a >= 0 {
		if b := strings.Index(viewDoc[a:], `<script>`); b >= 0 {
			viewDoc = viewDoc[:a] + viewDoc[a+b:]
		}
	}
	// remove noscript blocks
	reNoScriptHead := regexp.MustCompile(`(?s)<noscript><style>.*?</style></noscript>\s*`)
	viewDoc = reNoScriptHead.ReplaceAllString(viewDoc, "")
	reNoScriptBody := regexp.MustCompile(`(?s)<noscript>\s*<div class="noscript-tip">.*?</noscript>\s*`)
	viewDoc = reNoScriptBody.ReplaceAllString(viewDoc, "")
	// remove hidden select checkbox
	reSel := regexp.MustCompile(`\s*<input class="sel-chk"[^>]*>`)
	viewDoc = reSel.ReplaceAllString(viewDoc, "")
	// remove buy label
	reBuy := regexp.MustCompile(`(?s)\s*<label class="btn-buy"[^>]*>.*?</label>`)
	viewDoc = reBuy.ReplaceAllString(viewDoc, "")
	// remove qty-row
	reQty := regexp.MustCompile(`(?s)\s*<div class="qty-row">.*?</div>`)
	viewDoc = reQty.ReplaceAllString(viewDoc, "")
	// replace script with view-only script
	viewScript := `<script>
(function () {
  var select = document.getElementById("price-filter");
  var cards = document.querySelectorAll(".card");
  var countEl = document.getElementById("result-count");
  function cls(n) { return n <= 20 ? "a" : n <= 100 ? "b" : n <= 500 ? "c" : "d"; }
  function applyFilter(v) {
    var shown = 0;
    for (var j = 0; j < cards.length; j++) {
      var ok = v === "all" || cls(parseInt(cards[j].getAttribute("data-price"), 10)) === v;
      cards[j].className = ok ? "card" : "card hide";
      if (ok) shown++;
    }
    if (countEl) countEl.textContent = "共 " + shown + " 款";
  }
  if (select) select.addEventListener("change", function () { applyFilter(this.value); });
  /* 大图/视频弹层：与手机返回手势配合，并控制视频暂停 */
  function pauseAllVideos() {
    var vs = document.querySelectorAll(".lb-video");
    for (var vi = 0; vi < vs.length; vi++) {
      try { vs[vi].pause(); } catch (e) {}
    }
  }
  function closeAllLights() {
    var cs = document.querySelectorAll(".lb-chk");
    for (var ci = 0; ci < cs.length; ci++) cs[ci].checked = false;
    pauseAllVideos();
  }
  function findCard(el) {
    while (el && el.nodeType === 1) {
      if (el.className && (" " + el.className + " ").indexOf(" card ") > -1) return el;
      el = el.parentNode;
    }
    return null;
  }
  var lbPushed = false;
  document.addEventListener("click", function (e) {
    var t = e.target;
    var cls = " " + (t.className || "") + " ";
    if (cls.indexOf(" media ") > -1) {
      var card = findCard(t);
      if (!card) return;
      var chk = card.querySelector(".lb-chk");
      if (!chk) return;
      e.preventDefault();
      if (chk.checked) {
        chk.checked = false;
        pauseAllVideos();
        if (lbPushed) { lbPushed = false; try { history.back(); } catch (err) {} }
      } else {
        closeAllLights();
        chk.checked = true;
        try { history.pushState({ lb: 1 }, ""); lbPushed = true; } catch (err) { try { location.hash = "lb"; lbPushed = true; } catch (e2) { lbPushed = false; } }
      }
    } else if (cls.indexOf(" lb-close ") > -1 || cls.indexOf(" lb-mask ") > -1) {
      var card2 = findCard(t);
      if (!card2) return;
      var chk2 = card2.querySelector(".lb-chk");
      if (chk2 && chk2.checked) {
        e.preventDefault();
        chk2.checked = false;
        pauseAllVideos();
        if (lbPushed) { lbPushed = false; try { history.back(); } catch (err) {} }
      }
    }
  });
  window.addEventListener("popstate", function () {
    closeAllLights();
    lbPushed = false;
  });
  window.addEventListener("hashchange", function () {
    closeAllLights();
    lbPushed = false;
  });
})();
</script>`
	if a := strings.Index(viewDoc, `<script>`); a >= 0 {
		if b := strings.LastIndex(viewDoc, `</script>`); b >= a {
			viewDoc = viewDoc[:a] + viewScript + viewDoc[b+len("</script>"):]
		}
	}
	// view version: display only, change title
	viewDoc = strings.Replace(viewDoc, "<title>烟花报价单（选购版）</title>", "<title>烟花报价单（查看版）</title>", 1)
	viewDoc = strings.Replace(viewDoc, "2026年烟花价格表 · 共 111 款 · 点击商品看大图/视频", "2026年烟花价格表 · 共 111 款 · 点击商品看大图/视频（查看版）", 1)
	// 查看版去掉购买滚动字幕
	viewDoc = regexp.MustCompile(`(?s)<div class="marquee"[^>]*>.*?</div>\s*</div>\s*`).ReplaceAllString(viewDoc, "")
	// 查看版（方案B）：无视频卡片用 :target 弹层；视频卡片用复选框弹层（不产生历史记录）
	// 先把视频卡片抽出来，避免被下面的无视频转换处理
	reCard := regexp.MustCompile(`(?s)<article class="card" id="p\d+"[^>]*data-vid="1">.*?</article>`)
	var vidCards []string
	viewDoc = reCard.ReplaceAllStringFunc(viewDoc, func(c string) string {
		idx := len(vidCards)
		vidCards = append(vidCards, c)
		return "@@VIDCARD" + strconv.Itoa(idx) + "@@"
	})
	reLbChk := regexp.MustCompile(`\s*<input class="lb-chk"[^>]*>`)
	viewDoc = reLbChk.ReplaceAllString(viewDoc, "")
	reMediaLbl := regexp.MustCompile(`(?s)<label class="(media[^"]*)" for="lb(\d+)"([^>]*)>(.*?)</label>`)
	viewDoc = reMediaLbl.ReplaceAllString(viewDoc, `<a class="$1" href="#p$2"$3>$4</a>`)
	reCloseLink := regexp.MustCompile(`<a class="(lb-mask|lb-close)" href="\?c=\d+"`)
	viewDoc = reCloseLink.ReplaceAllString(viewDoc, `<a class="$1" href="#_close"`)
	// 恢复视频卡片：遮罩改为不可点的 div，去掉 ✕（方案B：不提供点空白关闭）
	reMaskV := regexp.MustCompile(`<a class="lb-mask" href="\?c=\d+" aria-label="关闭"></a>`)
	reCloseV := regexp.MustCompile(`\s*<a class="lb-close" href="\?c=\d+" aria-label="关闭">✕</a>`)
	for i, c := range vidCards {
		c = reMaskV.ReplaceAllString(c, `<div class="lb-mask"></div>`)
		c = reCloseV.ReplaceAllString(c, "")
		viewDoc = strings.Replace(viewDoc, "@@VIDCARD"+strconv.Itoa(i)+"@@", c, 1)
	}
	viewExtraCss := `<style>
  .card:target .lb-mask { display:block; position:fixed; left:0; top:0; right:0; bottom:0; z-index:150; background:rgba(0,0,0,.86); }
  .card:target .lb-close { display:flex; }
  .card:target .lb-cap { display:block; }
  .card:target .media { position:fixed; left:50%; top:50%; transform:translate(-50%,-50%); z-index:160; width:auto; height:auto; max-width:92vw; max-height:74vh; background:transparent; overflow:visible; display:flex; }
  .card:target .media img { max-width:92vw; max-height:74vh; width:auto; height:auto; border-radius:10px; box-shadow:0 10px 40px rgba(0,0,0,.55); }
  .card:target .media.noimg { background:#222; color:#fff; font-size:15px; padding:40px 24px; border-radius:12px; }
  .card:target .media .vid-tag { display:none; }
  .card[data-vid="1"] .lb-mask { pointer-events:none; }
  .card[data-vid="1"] .lb-video { display:none; }
  .card[data-vid="1"] .lb-chk:checked ~ .lb-video { display:block; position:fixed; left:50%; top:50%; transform:translate(-50%,-50%); z-index:161; max-width:92vw; max-height:70vh; width:auto; height:auto; background:#000; border-radius:10px; }
  .card[data-vid="1"] .lb-chk:checked ~ .lb-mask { display:block; position:fixed; left:0; top:0; right:0; bottom:0; z-index:150; background:rgba(0,0,0,.86); }
  .card[data-vid="1"] .lb-chk:checked ~ .lb-cap { display:block; }
  .card[data-vid="1"] .lb-chk:checked ~ .media { display:none; }
</style>`
	viewDoc = strings.Replace(viewDoc, "</head>", viewExtraCss+"</head>", 1)
	viewPauseScript := `<script>window.addEventListener("hashchange",function(){var vs=document.querySelectorAll(".lb-video");for(var i=0;i<vs.length;i++){try{vs[i].pause();}catch(e){}}});</script>`
	viewDoc = strings.Replace(viewDoc, "</body>", viewPauseScript+"</body>", 1)

	inline := func(doc string) string {
		out := doc
		for _, p := range ps {
			if p.Img == "" {
				continue
			}
			b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(p.Img)))
			if err != nil {
				panic(err)
			}
			data := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)
			out = strings.ReplaceAll(out, p.Img, data)
		}
		return out
	}
	singleFull := inline(htmlDoc)
	singleView := inline(viewDoc)
	if err := os.WriteFile(filepath.Join(outDir, "用浏览器打开选购.shtml"), []byte(singleFull), 0644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "报价查看.html"), []byte(singleView), 0644); err != nil {
		panic(err)
	}
	fmt.Println("生成完成！")
	fmt.Println("  浏览器选购版:", filepath.Join(outDir, "用浏览器打开选购.shtml"), len(singleFull), "字节")
	fmt.Println("  微信查看版  :", filepath.Join(outDir, "报价查看.html"), len(singleView), "字节")
}
