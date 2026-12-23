# 项目上下文摘要（烟花报价单）

> 整理时间：2026-12-21。给后续接手的人/AI 看的工作上下文。

## 1. 需求与硬约束

- 给烟花批发客户看的报价单：图片、价格、点击看大图/视频、选购清单。
- **不要网址/不发链接/不部署线上**：只交付本地单文件 HTML（图片 base64 内嵌）。
- 手机端使用场景：微信里直接点开文件，或微信里"用其他浏览器打开"。
- 交付物最终形态：一个 Windows 生成器 exe + config.json + Excel/PDF 输入 → 输出两个 HTML。

## 2. 数据来源

- 原始数据：`2026年nuyoah烟花价格表（新）.pdf`（14 页表格：`产品名称 | 销售单价 | 图示 | 右侧列(常放二维码/背面图)`）。
- 解析结果：111 款商品（名称、价格、图片），其中部分商品图上有二维码。
- 视频来源：二维码解码出的链接再联网解析成 mp4 直链：
  - `app.if1f.com/?pXXXX` → 页面内 `"video":"https://.../xxx.mp4"`
  - `fwmall.com.cn` 商品页 → `v2.fwmall.com.cn/api/wxmall/goods/goodsDetail`
  - `fireworks-online.cn` 商品页 → 页面 `<video src=...>` 或 `/common/video.html?...`
  - `ziti6.com` 视频有 Referer 防盗链，本地页面无法直接播，只能提供"原视频页"链接
- 价格写法：原表有 `5`、`15一根`、`10块3包`、`15一盒2根` 等，显示为 `¥15/一根`、`¥10/3包` 这种格式。
- 右侧列图片：部分行的二维码图/背面图放在第 4 列（右侧栏），例如超级礼花弹、2寸炮打花、拉布布喷花、凡美888、惊喜连连、东风5c闪屏等；`80波彩珠筒` 原表无图。

## 3. 最终文件布局（用户电脑 `C:\Users\liuaiqing\Desktop\产品\`）

- `报价单生成器\`
  - `报价单生成器.exe`：Go 编译的单文件工具（约 28MB），运行结束停在"按回车键退出..."
  - `config.json`：微信名/微信号、输入文件、输出目录、视频模式、手动视频表
  - `报价单.xlsx`：WPS 嵌入单元格格式的 Excel 模板（111 款商品 + 116 张图，C/D 列 DISPIMG 嵌入，E 列视频链接）
  - `2026年nuyoah烟花价格表（新）.pdf`：PDF 备用输入
  - `使用说明.txt`
  - `输出\报价查看.html`（纯查看版）、`输出\用浏览器打开选购.shtml`（选购版）
- 根目录还有旧版 `老款产品报价单.html`（最初 4 款商品的 JS 弹窗版）、对比副本 `报价查看1.html/2.html`、`报价查看-小体积.html`（用户要求不要动这几个）、测试文件 `test-reload.html`、`test-reload2.html`、`test-iframe.html`。
- 源生成脚本在临时目录 `gen2`（HTML 模板），最终工具源码已上传本仓库。

## 4. 工具（exe）配置与流程

`config.json`：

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

- 有 Excel 且存在 → 用 Excel；否则回退 PDF。
- Excel 列：`产品名称 | 销售单价 | 图片 | 二维码图(可选) | 视频链接(可选)`。图片按锚点单元格读取（兼容浮动图、Excel 365 嵌入图、WPS DISPIMG 嵌入图）。
- 视频优先级：Excel E 列/ config `videos` 手动 → 自动二维码识别（`video_mode: auto`）→ 无。
- 读取方式为自动识别表头列名；图片缩放最大边 420px 后 base64 内嵌；两个 HTML 都是单文件。
- 网页功能：
  - 查看版（`报价查看.html`）：价格筛选（浏览器生效）、点图放大、视频点开全屏（方案B：视频弹层无关闭按钮，用视频自带控件暂停或右滑退出预览；无视频图片用锚点弹层，右滑关闭不退出页面、点空白/✕ 关闭）。
  - 选购版（`用浏览器打开选购.shtml`）：选购按钮（复选框变红"已选 ✓"）、数量加减（JS 模式 +/−，无脚本模式退化为纯 CSS 1~20 步进器）、底部/顶部"已选 N 款"和"选好了"（复制清单到剪贴板并提示发给微信）、顶部滚动字幕"购买请添加微信：{wechat_name}，微信号：{wechat_id}"、JS 弹窗关闭即暂停视频、pushState 管理弹层历史。
- 浏览器版验证：Edge/Chromium 实测一切正常（含清单复制、历史返回、暂停）。

## 5. 关键结论：微信文件预览的限制（已逐项实测）

微信内置文件预览**不执行 JavaScript**，并且拦截普通跳转/刷新，只允许页内锚点。实测：
- `<a href="?r=1">`、同文件名链接、`./文件名`、表单提交 → 无反应
- iframe 加载 mp4 → 空白，target 按钮点不了
- 锚点 `#end` → 只能跳页内位置，视频继续播放
- CSS 隐藏（`display:none`）→ 画面消失但声音继续（不会自动 pause）
- 结论：微信预览里**无法做到"点关闭同时停视频"**，只有退出预览页（销毁页面）才能停。
- 因此查看版采用方案 B；浏览器里脚本可用，关闭即暂停。
- 另外，预览器版本差异导致某些文件不能预览（用户曾反馈），非文件体积问题。

## 6. Excel / WPS 嵌入单元格图片

- 普通 xlsx 图片是"浮动在单元格上方"（drawing 层）。
- 用户用 WPS，要求"嵌入单元格"。WPS 的格式为：
  - `xl/cellimages.xml`（命名空间 `http://www.wps.cn/officeDocument/2017/etCustomData`）
  - `xl/_rels/cellimages.xml.rels`
  - workbook.xml.rels 关系：`Type="http://www.wps.cn/officeDocument/2020/cellImage" Target="cellimages.xml"`
  - Content_Types Override：`application/vnd.wps-officedocument.cellimage+xml`
  - 单元格：`<c r="C2" t="str"><f>_xlfn.DISPIMG(&quot;ID_xxx&quot;,1)</f><v>=DISPIMG(&quot;ID_xxx&quot;,1)</v></c>`
  - cellimages 中 `xdr:spPr` 带非零 `a:off/a:ext`
- 已实现：先 excelize 生成基础表，再 post-process zip 写入上述部件，模板 `报价单.xlsx` 全部 116 张图都是 WPS 嵌入单元格格式（经用户给的 WPS 样例验证）。
- 只嵌了 3 张的样例文件里能看到 WPS 实际写法（关键细节：`<v>` 缓存值必须写 `=DISPIMG(&quot;ID...&quot;,1)`）。

## 7. 已知待完善

- 自动二维码识别目前能识别 19 款左右（PDF 裁剪图带浅色水印影响识别），之前手工整理出 22 款直链（含 42 号梦幻少年为 ziti 防盗链外链）；Excel 模板 E 列已填好 22 条视频链接。PDF 自动识别漏的用 `config.json` 的 `videos` 或 Excel E 列补。
- 查看版在微信预览里：视频没有"关闭按钮"，用自带暂停/右滑退出（限制无法绕过）。
- exe 运行时 MuPDF 会打印 `syntax error: cannot find builtin CJK font` 警告，不影响解析结果。
- 生成器源码中 `matcher.go` 里的内嵌图匹配函数（matchLibrary）实测相似度匹配会配错图，已停用（保留代码未调用）；请勿启用。
- 仓库未包含 exe 二进制和大文件（PDF/xlsx/图片素材不在仓库）。

## 8. 2026-12-22 更新

- 生成器新增"烟花文件夹自动同步"：读取 `报价单.xlsx` → 扫描 exe 同级 `烟花\` 文件夹图片（文件名=商品名）→
  已有商品换图、没有商品的自动新增一行（单价 999）、`商品名-二维码.jpg` 放 D 列 →
  按 WPS 嵌入单元格格式写回 `报价单.xlsx` → 再生成两个 HTML。
- 本次同步了源码到本仓库（含 `excelfolder.go`）。
- 新规划：做一个手机端 App（操作逻辑不同，生成结果与电脑端一致）。

## 9. 手机版 App（报价单生成器App.html）

- 形态：单个 HTML 文件，手机浏览器离线打开（可"添加到主屏幕"当 App 用），无网址无服务器。
- 与电脑端不同的操作流程：
  1. 「选表」：选择 `报价单.xlsx`（浏览器内解压解析：商品名/单价/图片/视频链接，支持 WPS DISPIMG 嵌入图和普通浮动图）
  2. 「商品」：搜索、改价格、换图（相册/拍照，自动压缩到 420px）、填视频链接、新增（默认 999）、删除
  3. 「设置生成」：填微信名/微信号（存 localStorage）→ 生成查看版 / 选购版 / 两个都生成 → 下载
- 生成结果与电脑端一致：`报价查看.html`、`用浏览器打开选购.shtml`（同样的 CSS/JS、价格筛选、弹层逻辑）。
- 限制：App 里不解析 PDF（只吃 xlsx）；不自动识别二维码（视频用 E 列视频链接，或商品编辑里手填）；
  依赖浏览器 `DecompressionStream`（新版 Chrome / 系统浏览器 / iOS 16.4+）。
- App 页面模板（CSS/JS）是从电脑端生成的输出文件中提取后内嵌的，电脑端模板大改后需重新生成 App。

- 2026-12-23：App 打开即内置当前报价单全部商品（112 款，含图片/视频），可搜索、改名、改价、换图、增删，也可重新选 Excel 覆盖。
