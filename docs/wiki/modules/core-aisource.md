# AI 内容采样（core/aisource.go）

## 职责与边界

把各种格式的文件**读成人能看懂的文本片段**，喂给 AI 客户端当上下文。设计原则（README）：不用 OCR、不联网读内容；读不出文字的场合老实说"没有可用文本"，**宁可少给，也不编**。

## 资源上限

`core/aisource.go:21-26`：

| 常量 | 值 | 用途 |
|---|---|---|
| `maxTextBytes` | 8000 | 每个文件最多喂给模型的字符数 |
| `maxPdfUnzip` | 256 KB | 单个 PDF 流解压上限（防 zlib 炸弹） |
| `zipListMax` | 60 | 压缩包最多列的条目数 |
| `zipListName` | 80 | 单个条目名截断长度 |

## 各格式采样器

```mermaid
flowchart TB
    CS["contentSnippet(path)<br/>core/ai.go:320"] --> EXT{"按扩展名 + 魔数"}
    EXT --> PDF["pdfTextLayer<br/>core/aisource.go:120"]
    EXT --> EP["epubText :584"]
    EXT --> ZIP["zipListing :622"]
    EXT --> IMG["exifSummary :679"]
    EXT --> TXT["readPrefix（纯文本/MD/字幕）<br/>core/ai.go:375"]
    EXT --> AV["音视频/电子书 → 容器元数据<br/>（mkvSummary core/ai.go:432、ExtractMeta）"]
    PDF & EP & ZIP & IMG & TXT & AV --> CL["cleanSnippet :806<br/>去 XML 标签/压缩空白/截断"]
    CL --> PROMPT["拼进 user 消息"]
```

### PDF 文本层（本项目最重的一块）

`pdfTextLayer`（`core/aisource.go:120-169`）：

1. `readFileLimit`（`:48`）限量读文件；
2. `scanPDFObjects`（`:177`）用 `pdfObjRe` 扫 `N 0 obj <<…>>` 建对象表；
3. 页字典里的字体引用经 `pageFontCMaps`（`:211`）+ `pdfFontToUnicode`（`:268`）找到 `/ToUnicode` CMap，`parseBFChar`/`parseBFRange`（`:314`/`:337`）建 CID→Unicode 表（带 cache）；
4. `pdfStrings`（`:414`）遍历内容流：`Tj`/`TJ` 里的十六进制串按当前字体的 CMap 还原（`decodeCID` `:504`）；`Tf` 前隔着字号——必须往后扫数字再找 `Tf`（NOTES.md 记录的坑 2）；
5. PDF 字典嵌套 `>>` 用**贪婪**匹配到 `stream` 前最后一个 `>>`（`pdfStreamRe` `:31`；NOTES.md 坑 1）；
6. 流内容先 `inflate`（`:104`，FlateDecode，受 `maxPdfUnzip` 限制）。

中文 PDF 的文字是 `<03ED>` 这类 CID 码，必须走 `/ToUnicode` CMap 还原——NOTES.md 记录：2026-10-27 修好后，那份中文规格书从 75 字符元数据变成 7574 字符正文。另有 `pdfTextLayerLegacy`（`:63`）作为对象表方案失败时的兜底。

扫描件 PDF（无文本层）→ 返回空 → 上层老实标注"没有可用文本"。

### 其他采样器

| 函数 | 位置 | 行为 |
|---|---|---|
| `epubText` | `core/aisource.go:584-618` | ZIP 内读正文 XHTML 与版权页，剥标签取文本 |
| `zipListing` | `core/aisource.go:622-675` | 列内部条目（≤60 条）；包里的 `.txt`/`.nfo` 捎带一段前缀 |
| `exifSummary` | `core/aisource.go:679-709` | 手写 TIFF/EXIF IFD 遍历（`readIFD` `:724`），只取拍摄时间、机型等"人看得懂"的字段 |
| `pdfLiteral` | `core/aisource.go:534` | PDF 字面字符串反转义（元数据与文本层共用） |

## 工具函数

`stripTags`（`:784`）、`cleanSnippet`（`:806`，统一收口：去标签、压缩空白、限长）、`itoa`（`:833`）。

## 测试素材依赖

见 NOTES.md：`TestSnippetPDFTextLayer` 写死 `1528NP(I5-10210U)-12 V1.0y规格书.pdf`（缺素材 skip 不 fail）；`TestSnippetEPUBText` 只要求目录里有任意 `.epub`；ZIP/纯文本/二进制回落用 `t.TempDir()` 现造，不依赖素材。

## 源码锚点

- `core/aisource.go:21-26`（上限常量）、`:31`（pdfStreamRe）、`:48`（readFileLimit）、`:63`（pdfTextLayerLegacy）、`:104`（inflate）、`:120`（pdfTextLayer）、`:171`（pdfObj）、`:177`（scanPDFObjects）、`:211`（pageFontCMaps）、`:246`（pdfAllFontBlocks）、`:268`（pdfFontToUnicode）、`:287`（parseCMap）、`:314`（parseBFChar）、`:337`（parseBFRange）、`:369`（hexToUint）、`:393`（hexToUTF16）、`:414`（pdfStrings）、`:504`（decodeCID）、`:534`（pdfLiteral）、`:584`（epubText）、`:622`（zipListing）、`:679`（exifSummary）、`:711`（exifFields）、`:724`（readIFD）、`:784`（stripTags）、`:806`（cleanSnippet）
- `core/ai.go:320`（contentSnippet）、`:375`（readPrefix）、`:432`（mkvSummary）
- 对应测试：`core/aisource_test.go`、`core/mkv_test.go`
