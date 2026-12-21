# 烟花报价单生成器（报价单生成器.exe 源码）

读取价格表 Excel（推荐）或 PDF，生成两个单文件 HTML 报价单：

- `报价查看.html`：纯查看版（微信里直接预览，点图放大/看视频，无选购）
- `用浏览器打开选购.shtml`：完整选购版（浏览器里打开，支持选购、加减数量、选好了复制清单、滚动微信字幕）

## 输入方式

- **Excel**（推荐）：`报价单.xlsx`，表头列：`产品名称 | 销售单价 | 图片 | 二维码图(可选) | 视频链接(可选)`
- **PDF**：表格格式 `产品名称 | 销售单价 | 图示 | 右侧二维码图列`（程序按表格线自动裁剪图片并识别二维码）

## 配置 `config.json`

```json
{
  "excel": "报价单.xlsx",
  "pdf": "2026年nuyoah烟花价格表（新）.pdf",
  "output": "输出",
  "wechat_name": "微信名",
  "wechat_id": "微信号",
  "video_mode": "auto",
  "videos": {}
}
```

- `video_mode`: `auto` 自动识别图片上的二维码并联网解析视频直链；`off` 关闭自动识别；`manual` 只用 `videos`
- `videos`: 手动指定视频，优先于自动识别，例如 `{"商品名": "https://...mp4"}` 或页面链接
- 有 Excel 且文件存在时优先用 Excel，否则回退到 PDF

## 编译

需要 Go 1.21+（Windows）：

```
go mod tidy
go build -o 报价单生成器.exe .
```

依赖：`github.com/gen2brain/go-fitz`（PDF 解析/渲染）、`github.com/pdfcpu/pdfcpu`（提取 PDF 原始图片）、`github.com/makiuchi-d/gozxing`（二维码识别）、`github.com/xuri/excelize/v2`（Excel 读写）、`golang.org/x/image`。

## 运行流程

1. 读取 `config.json`（与 exe 同目录）
2. 解析 Excel / PDF 得到商品（名称、价格、图片、可选二维码图、可选视频链接）
3. 图片缩放到 420px 内嵌 base64；自动二维码识别与视频直链解析（需要联网）
4. 生成两个单文件 HTML 到 `输出\` 目录，结束后等待按回车退出

注意：微信文件预览不执行脚本，查看版里视频用视频自带控件暂停/右滑退出；浏览器里全部交互正常。
