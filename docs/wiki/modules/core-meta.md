# 元数据读取（core/meta.go）

## 职责与边界

按扩展名把文件的"自带名字"读成 `map[string]string`（键如 `title`、`author`、`album`、`artist`、`year`），供 `<META:…>` 变量使用。**全部手写二进制解析，零第三方解析库**（只依赖标准库 + 惰性读文件头）。**不做**：写入标签（README 路线图明确"只读不写"）、AI 内容采样（那是 `aisource.go`，本文件的输出也会被 `mkvSummary` 复用）。

## 入口 ExtractMeta

`core/meta.go:19-48`。按扩展名分发（`headBytes` 读文件头判断魔数兜底）：

| 扩展名 | 处理器 | 读取内容 | 源码 |
|---|---|---|---|
| `.epub` | `epubMeta` | ZIP 内 OPF 包的 `dc:title` / `dc:creator` | `core/meta.go:52-134` |
| `.mp4` `.m4v` `.mov`（`.m4a` 等音频同理走 ilst） | `mp4Meta` | ISO BMFF `moov.udta.meta.ilst` 的 `©nam`/`©ART`/`©alb` 等 | `core/meta.go:138-243` |
| `.pdf` | `pdfMeta` | 字面 `/Title (…)` `/Author (…)`（带 `\)` 转义还原） | `core/meta.go:247-284` |
| `.flac` | `flacMeta` | METADATA_BLOCK_VORBIS_COMMENT（块类型 4） | `core/meta.go:288-346` |
| `.mp3` | `id3Meta` | ID3v2.3/2.4 文本帧 TPE1/TIT2/TALB 等 | `core/meta.go:401-493` |
| `.ogg` `.opus` 等 | `oggMeta` | 首个 Vorbis 注释头页 | `core/meta.go:497-506` |
| `.mkv` `.webm` | `mkvMeta` | EBML Segment.Info 的 Title/MuxingApp/WritingApp/DateUTC | `core/meta.go:534-740` |

调用时机由 pipeline 的 `analyze()` 决定（`core/pipeline.go:379-397`）：只有规则里真的出现 `<META:…>`（含 `nfoRule` 模板）才读，且按文件路径缓存（`metaCache`，`core/pipeline.go:52-53`）——同一文件多步引用只读一次盘。

## 解析器要点

- **EPUB**（`core/meta.go:52-134`）：把 EPUB 当 ZIP 读，找 container.xml → OPF → 用最小 XML 提取 `dc:title`/`dc:creator`。坏 ZIP / 无 OPF 返回空表（不报错——"文件没有元数据"是正常分支）。
- **MP4 ilst**（`core/meta.go:138-243`）：手写 atom 遍历（`mp4Atom` 按路径 `moov/udta/meta/ilst` 下钻，`:162`），`mp4DataString`（`:225`）处理 data box 的 type flag（UTF-8 文本才取）。
- **PDF 字面串**（`core/meta.go:247-284`）：正则 `(?i)/(Title|Author)\s*\(((?:[^()\\]|\\.)*)\)`（`:247`），`pdfUnescape`（`:270`）还原 `\)` `\\` 与八进制转义。只覆盖字面字符串——Type0/CID 字体的**正文文本**归 `aisource.go` 的 `pdfTextLayer` 管。
- **FLAC Vorbis Comment**（`core/meta.go:288-346`）：沿 `fLaC` 魔数后的块头走，块类型 4 解析 `TITLE=`/`ARTIST=`/`ALBUM=` 小注释；`leReader`（`:348`）是手写小端 reader。
- **ID3v2**（`core/meta.go:401-493`）：解析 v2.3/2.4 头（`syncsafe` 同步安全整数 `:491`），逐帧读文本帧，`id3Text`（`:447`）按编码字节（0=Latin-1、1=UTF-16 BOM、2=UTF-16BE、3=UTF-8）解码（`utf16Decode` `:468`）。
- **MKV EBML**（`core/meta.go:534-740`）：完整手写 EBML——`readEBMLID`（`:679`）、`readEBMLSize`（`:703`，含全 1 无长度位的情况）、`mkvParseInfo`（`:626`）读 Info 段；找不到 Info 时 `mkvScanForInfo`（`:598`）线性扫描兜底。`mkvDate`（`:740`）把 DateUTC 纳秒转文本。这些键同样被 AI 的 `mkvSummary`（`core/ai.go:432`）复用。

## 数据流

```mermaid
flowchart LR
    P["文件路径"] --> EX["ExtractMeta<br/>core/meta.go:19"]
    EX --> BYEXT{"扩展名"}
    BYEXT --> EP["epubMeta"]
    BYEXT --> MP4["mp4Meta"]
    BYEXT --> PDF["pdfMeta"]
    BYEXT --> FL["flacMeta"]
    BYEXT --> ID3["id3Meta"]
    BYEXT --> OG["oggMeta"]
    BYEXT --> MK["mkvMeta"]
    EP & MP4 & PDF & FL & ID3 & OG & MK --> M["map[string]string"]
    M --> CTX["ctx.Meta（pipeline 填充）"]
    CTX --> EV["ExpandVars 的 &lt;META:key&gt; 分支"]
    CTX --> TR["templateRule.Apply：全空则跳过该文件"]
```

## 与模板规则的安全网

`templateRule.Apply`（`core/rules.go:222-247`）对 META 有三层保护：`<META:>` 空键=笔错（报错）；模板引用的全部 META 键都为空=文件无元数据（**保持原名跳过**，防止 `"作者 - 标题"` 退化成 `" - "` 且批量同名）；展开结果 stem 为空也保持原名。

## 源码锚点

- `core/meta.go:19`（ExtractMeta）、`:52`（epubMeta）、`:138`（mp4Meta）、`:162`（mp4Atom）、`:225`（mp4DataString）、`:247`（pdfMeta）、`:270`（pdfUnescape）、`:288`（flacMeta）、`:318`（parseVorbisComment）、`:348`（leReader）、`:388`（headBytes）、`:401`（id3Meta）、`:447`（id3Text）、`:468`（utf16Decode）、`:491`（syncsafe）、`:497`（oggMeta）、`:534`（mkvMeta）、`:571`（mkvInfo）、`:598`（mkvScanForInfo）、`:626`（mkvParseInfo）、`:665`（readEBMLHeader）、`:679`（readEBMLID）、`:703`（readEBMLSize）、`:740`（mkvDate）
- 对应测试：`core/nfo_test.go`（部分）、`core/testdata/`、外部素材 `testfile/`（见 NOTES.md：断言只依赖素材"存在和类型"）
