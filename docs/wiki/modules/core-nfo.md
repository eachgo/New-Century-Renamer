# NFO 编号命名（core/nfo.go）

## 职责与边界

把"文件名里的编号"和"同文件夹 `.nfo` 里的分集标题"连起来：解析 Kodi 风格 NFO，按编号对位取标题命名。设计信条（README 与源码注释一致）：**编号对不上就报错，绝不去猜**——编号是唯一锚点，兜底会把一集的标题安到另一集头上。

## 数据结构

| 类型 | 位置 | 字段 |
|---|---|---|
| `nfoInfo` | `core/nfo.go:32-39` | `title`（条目标题）、`showtitle`（剧名）、`year`、`season`、`episodes map[int]nfoEpisode`（分集） |
| `nfoEpisode` | `core/nfo.go:41-48` | `title`、`season` |

## 解析链

```mermaid
flowchart TB
    R["nfo 规则"] --> L1{"file= 指定了 NFO？"}
    L1 -- 是 --> AT["loadNFOAt(path)<br/>core/nfo.go:337"]
    L1 -- 否 --> LD["loadNFO(dir)<br/>core/nfo.go:55<br/>按 nfoExtPriority 优先 tvshow.nfo → movie.nfo → 其余 .nfo"]
    AT & LD --> PX["parseNFOXML（encoding/xml）<br/>core/nfo.go:121-194"]
    PX -- 失败 --> FB["nfoRegexFallback 正则兜底<br/>core/nfo.go:204-238"]
    FB --> INFO["*nfoInfo"]
    INFO --> NUM["fileNumber(stem)<br/>core/nfo.go:292-303：<br/>开头编号 leadingNumber(:267)<br/>或 SxxExx episodeTagRe(:287)"]
    NUM --> MATCH{"NFO 有分集标题？"}
    MATCH -- 命中该编号 --> T["title = ep.title"]
    MATCH -- 有分集但编号缺失 --> ERR["报错：NFO 里没有第 N 集的标题<br/>（绝不猜）"]
    MATCH -- 无分集标题 --> T2["title = info.title → showtitle"]
    T & T2 --> TPL["expandNFOVars 模板展开<br/>core/nfo.go:429"]
    TPL --> OUT["新文件名"]
```

## nfo 规则（nfoRule）

构造：`newNFORule(argstr)`（`core/nfo.go:317-335`），语法 `nfo[=模板][,file=路径]`；省略模板时默认 `<NFOName><.EXT>`（`core/nfo.go:417-419`），`<NFOName>` 由 `nfoComposeName`（`:477`）拼成剧集 `剧名 - S01E01 - 标题` 或电影 `标题 (年份)`。

`Apply`（`core/nfo.go:362-427`）关键分支：

1. **`.nfo` 自身不改名**：`IsSidecarFile`（`core/nfo.go:530`）放行——CLI 的错误统计也用它排除 sidecar（`cmd/ncreamer/main.go:286`）。
2. **找不到 NFO / 文件名无编号**：报错（"文件夹里没有 .nfo 文件…"、"文件名里没有可用的编号"），该文件进"有问题"行。
3. **编号存在但 NFO 有分集而缺这一集**：报错 `NFO 里没有第 %d %s的标题（编号必须与 NFO 准确对应）`（`core/nfo.go:396-399`）。
4. **季节归属**：`ep.season > 0` 时优先分集自带季节，否则用 `info.season`（`core/nfo.go:383-386`）。
5. **模板变量**（`expandNFOVars`，`core/nfo.go:429-475`）：`<NFO:title|showtitle|year|season|episode>`、`<NFOName>`，其余 `<…>` 交给通用 `ExpandVars`（所以 `<NAME>`/`<.EXT>`/`<SEQ>` 仍然可用）。
6. **结果 stem 为空**：保持原名（`:421-423`）。

## 编号识别

| 函数 | 位置 | 规则 |
|---|---|---|
| `leadingNumber` | `core/nfo.go:267-285` | stem 开头的数字串（`01`、`01x` 等） |
| `episodeTagRe` | `core/nfo.go:287` | `(?i)s(\d{1,3})[\s._-]*e(\d{1,4})` |
| `fileNumber` | `core/nfo.go:292-303` | 先试 SxxExx（返回 kind="集"），再试开头编号；都没有 `ok=false` |

## NFO 内容辅助（供 AI 使用）

`addNFOSnippet`（`core/nfo.go:306-314`）与 `nfoSummary`（`core/nfo.go:506-527`）：同文件夹有 NFO 时把剧名/标题/年份拼成摘要，AI 步骤把它捎给模型（`core/ai.go` 的 contentSnippet 流程）。无 NFO 的文件夹也能让 AI 结合剧名信息命名。

## 与 README 示例的对齐

- `nfo`（默认模板）→ `Severance - S01E01 - Good News About Hell.mkv` ✓
- `nfo=<NFO:showtitle> 第<NFO:episode>集 - <NFO:title><.EXT>` ✓（变量齐全）
- `nfo=file=D:\TV\…\tvshow.nfo` ✓（`file=` 完整路径，Windows 反斜杠照写）

> **TODO-VERIFY: README 示例路径含制表符**
> README 中该示例的路径 `D:\TV\Severance	vshow.nfo` 里的反斜杠+`t` 被 Markdown 渲染成了真实 Tab（疑为 `Severance\tvshow.nfo` 的笔误/转义事故）。`file=` 参数不做任何路径变换（`core/nfo.go:337` 直接 `os.ReadFile`），按字面复制该示例会找不到文件。建议修 README。

## 源码锚点

- `core/nfo.go:32`（nfoInfo）、`:41`（nfoEpisode）、`:51`（nfoExtPriority）、`:55`（loadNFO）、`:91`（nfoRank）、`:109`（parseNFO）、`:121`（parseNFOXML）、`:204`（nfoRegexFallback）、`:267`（leadingNumber）、`:287`（episodeTagRe）、`:292`（fileNumber）、`:306`（addNFOSnippet）、`:317`（newNFORule）、`:337`（loadNFOAt）、`:357`（nfoRule）、`:362`（Apply）、`:429`（expandNFOVars）、`:460`（nfoToken）、`:477`（nfoComposeName）、`:490`（sanitizeFileName）、`:506`（nfoSummary）、`:530`（IsSidecarFile）
- 对应测试：`core/nfo_test.go`、`core/mkv_test.go`（MKV+NFO 组合）
