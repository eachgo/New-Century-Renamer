# 跨向更名器（New Century Renamer）项目 Wiki

> DeepWiki 风格的结构化项目文档。所有源码引用均标注真实路径与行号（基于 2026-11-22 的 master 工作区快照）。

> **TODO-VERIFY: SPEC.md 不存在**
> 仓库全树检索（`find -iname "SPEC*"`）未发现任何 SPEC.md。本 Wiki 以 `README.md` 作为规格基线（它完整描述了功能、规则语法、变量、AI 约束与使用方式），并在 [实现与规格对齐](#实现与-spec-的对齐与差异) 一节记录了所有"实现超出 README"或"文档互相矛盾"的待确认点。若后续补入 SPEC.md，请按文末《目录索引》的增量更新流程同步。

---

## 项目定位与核心能力

**跨向更名器**是一个纯 Go（无 cgo、无 WebView）的跨平台批量文件更名工具，核心设计是把"改名字"当作一条**可反复走的规则流水线**：

```
添加文件 → 加步骤 → 加步骤 → 加步骤 → 预览 → 执行 → 撤销
```

核心能力（均已在源码中验证）：

| 能力 | 说明 | 实现位置 |
|---|---|---|
| 多步规则管道 | 十余条规则按 `-r` 顺序串联，支持 `filter`/`scope` 状态步与 `if:模式>>规则` 单规则筛选 | `core/rules.go:38`（`ParseRules`） |
| 预览优先 | 默认只出计划不动文件；冲突、非法名、AI 失败在预览中标红 | `core/pipeline.go:326`（`preflight`） |
| 一键整批撤销 | 执行成功才写 JSON 日志，撤销按逆序回放 | `core/journal.go:114`（`UndoJournalReport`） |
| 元数据命名 | EPUB / MP3(ID3v2) / FLAC/OGG(Vorbis) / MP4(ilst) / MKV(EBML) / PDF(`/Title`) | `core/meta.go:19`（`ExtractMeta`） |
| NFO 编号命名 | 用文件名编号（`01` / `SxxExx`）对到 `.nfo` 那一集，对不上**报错不猜** | `core/nfo.go:362`（`nfoRule.Apply`） |
| AI 按内容命名 | `<AI:指示>` 变量接任意 OpenAI 兼容接口；先并发预取再进主循环，带熔断与进度回调 | `core/ai.go:255`、`core/pipeline.go:181` |
| 内容采样 | PDF 文本层（含 ToUnicode CID 还原）、EPUB 正文、压缩包清单、EXIF——不用 OCR | `core/aisource.go:120` |
| CSV 清单即备份 | 导出带 sha256 指纹；导入按指纹认领（名字改乱也能找回来） | `core/csvlist.go:40`、`core/csvlist.go:124` |
| 中文名处理 | 汉字转拼音、OpenCC 繁简、假名转罗马音、非法字符转全角 | `core/vars.go:138`、`core/convert.go`、`core/rules.go:685`（`sanitizeRule`） |
| 原生 GUI | 基于 mygo 自绘 GPU UI，三栏布局，实时预览，单实例 | `gui/main.go:4143`（`main`） |
| 双入口 | 同一套 core 同时服务 CLI（`cmd/ncreamer`）与 GUI（`gui/`） | `cmd/ncreamer/main.go:65`、`gui/main.go` |

**安全底线**（来自 README，且在实现中可验证）：默认不动文件、预览标错的执行时跳过、只有真改名才写日志（`core/pipeline.go:558-565`）、危险操作二次确认。

---

## 系统整体架构

### 模块级架构图

```mermaid
flowchart TB
    subgraph User["用户入口"]
        CLI["CLI<br/>cmd/ncreamer/main.go"]
        GUI["GUI（mygo 自绘）<br/>gui/main.go"]
        EXT["外部文件入口<br/>双击/打开方式/拖到图标"]
    end

    subgraph Core["core 包（规则引擎，无 UI 依赖）"]
        PR["ParseRules 规则解析<br/>core/rules.go:38"]
        PIPE["RunPipelineProgressCtx<br/>core/pipeline.go:50"]
        PREFETCH["prefetchAI AI 预取（并发+熔断）<br/>core/pipeline.go:181"]
        APPLY["ApplyPlanReport 执行<br/>core/pipeline.go:499"]
        VARS["ExpandVars 变量展开<br/>core/vars.go:60"]
        META["ExtractMeta 元数据读取<br/>core/meta.go:19"]
        NFO["nfoRule NFO 编号命名<br/>core/nfo.go:362"]
        AISRC["contentSnippet 内容采样<br/>core/ai.go:320 + aisource.go"]
        JOURNAL["WriteJournal / UndoJournal<br/>core/journal.go"]
        CSV["ExportCSV / ImportCSV<br/>core/csvlist.go"]
        NAMECHK["CheckName 文件名合法性<br/>core/namecheck.go:35"]
    end

    subgraph Services["外部服务 / 存储"]
        LLM["OpenAI 兼容接口<br/>（Ollama / llama.cpp / 云 API）"]
        DISK["磁盘文件"]
        JF["journal.json<br/>撤销日志"]
        SF["ncreamer-settings.json<br/>GUI 设置"]
    end

    CLI --> PR
    GUI --> PR
    GUI -- "步骤 spec 字符串" --> PR
    PR --> PIPE
    PIPE --> PREFETCH --> LLM
    AISRC --> LLM
    PIPE --> META --> DISK
    PIPE --> NFO --> DISK
    PIPE --> VARS
    PIPE --> NAMECHK
    PIPE --> APPLY --> DISK
    APPLY -- "仅当真有改名" --> JF
    JF --> JOURNAL --> JF
    GUI --> CSV
    CLI --> CSV
    CSV --> DISK
    GUI --> SF
    EXT --> GUI
```

### GUI 预览→执行→撤销 时序

```mermaid
sequenceDiagram
    participant U as 用户
    participant GUI as gui/app（主线程）
    participant Core as core 包
    participant LLM as OpenAI 兼容接口
    participant Disk as 磁盘

    U->>GUI: 添加文件 / 编辑步骤
    GUI->>GUI: planStale？（spec/文件数变了）
    U->>GUI: 点「预览」
    GUI->>Core: RunPipelineProgressCtx(ctx, rules, files, aiProgress)
    Core->>Core: analyze() 判断 needsMeta / needsAI
    alt 步骤含 <AI:…>
        Core->>LLM: 并发 POST /chat/completions（默认 4 路）
        LLM-->>Core: 名字片段 / 错误
        Core-->>GUI: aiProgress(done, total) 进度回调
    end
    Core->>Disk: 读元数据 / NFO / CRC32
    Core->>Core: preflight() 冲突+合法性预检
    Core-->>GUI: plan []RenameOp（每文件一行：原名→新名）
    GUI-->>U: 实时列表 + 红字原因
    U->>GUI: 点「执行更名」
    GUI->>Core: ApplyPlanReport(plan, journalPath)
    Core->>Core: 二次 CheckName + 目标存在检查
    Core->>Disk: os.Rename（大小写改名走临时名）
    Core-->>GUI: ApplyReport{Renamed/Failed/Skipped/Unchanged}
    Core->>Disk: 仅当 Renamed>0 写 journal.json
    U->>GUI: 点「撤销上次」
    GUI->>Core: UndoJournalReport(journalPath)
    Core->>Disk: 逆序 os.Rename 回放 + 标记 Applied=false
```

### 关键设计决策（源码注释中明示的理由）

1. **AI 预取与主循环分离**（`core/pipeline.go:63-77`）：网络调用串行会让 N 个文件等 N 个往返；先并发预取进 cache，主循环只读 cache。cache key 为 `路径 + "\x00" + 指令`，与 `ExpandVars` 的查找 key 一致（`core/vars.go:117-124` 有历史 bug 注释）。
2. **preflight 与执行双层校验**（`core/pipeline.go:326`、`core/pipeline.go:517`）：执行是真正动磁盘的一步，不能指望调用方一定先跑过 preflight——plan 可能是测试/脚本手搓的。
3. **计数在 rename 现场统计**（`core/pipeline.go:477-486` `ApplyReport`）：界面不再回读可变的 `op.Applied`，物理上保证统计与磁盘一致。
4. **`if:` 前缀与 `filter` 步是两条筛选通道**：前者是单条规则的包装（`core/rules.go:80-96` `filteredRule`），后者改变流水线状态（`Active`），`unfilter` 恢复（`core/rules.go:139-158`）。

---

## 核心模块导航

| 模块 | 负责目录 / 文件 | 核心职责 | 文档 |
|---|---|---|---|
| 规则系统 | `core/rules.go` | `Rule` 接口、规则解析、全部 15 种规则、filter/scope 状态步 | [modules/core-rules.md](modules/core-rules.md) |
| 执行流水线 | `core/pipeline.go` | 计划生成、AI 预取、preflight、执行与统计、大小写改名 | [modules/core-pipeline.md](modules/core-pipeline.md) |
| 变量与文本转换 | `core/vars.go`、`core/convert.go` | `<VAR>` 展开（内置/META/AI/Pinyin）、拼音、繁简、罗马音 | [modules/core-vars.md](modules/core-vars.md) |
| 元数据读取 | `core/meta.go` | EPUB/MP3/FLAC/OGG/MP4/MKV/PDF 元数据解析（全部手写二进制解析） | [modules/core-meta.md](modules/core-meta.md) |
| NFO 命名 | `core/nfo.go` | NFO 解析、编号对位、`nfo` 规则与 `<NFO:…>` 变量 | [modules/core-nfo.md](modules/core-nfo.md) |
| AI 客户端 | `core/ai.go` | OpenAI 兼容调用、配置优先级、超时/并发/熔断/取消 | [modules/core-ai.md](modules/core-ai.md) |
| 内容采样 | `core/aisource.go` | PDF 文本层（CID 还原）、EPUB 正文、压缩包清单、EXIF | [modules/core-aisource.md](modules/core-aisource.md) |
| 撤销与 CSV | `core/journal.go`、`core/csvlist.go`、`core/namecheck.go` | 日志写入/撤销回放、CSV 导入导出与指纹认领、文件名合法性 | [modules/core-io.md](modules/core-io.md) |
| GUI 应用 | `gui/*.go`（单包 `main`） | 三栏布局、实时预览、步骤编辑器、设置、主题、流程预设 | [modules/gui-app.md](modules/gui-app.md) |
| CLI 入口 | `cmd/ncreamer/main.go` | 参数解析、export/import/undo 子命令、输入展开（glob/递归） | [architecture.md](architecture.md) |

---

## 实现与 SPEC 的对齐与差异

> 基线：`README.md`（功能列表与规则/变量表）。逐条核对过源码。

### 已验证对齐的关键承诺

| README 承诺 | 源码证据 |
|---|---|
| "默认不动文件，先预览" | CLI `-apply` 缺省即预览（`cmd/ncreamer/main.go:212`）；GUI 执行按钮才调 `apply`（`gui/main.go:4006`） |
| "预览里标了错的文件，执行时会被跳过" | `ApplyPlanReport` 对 `op.Err != nil` 直接 `rep.Skipped++`（`core/pipeline.go:512-515`） |
| "只有真改了东西才写日志" | `len(ops) == 0` 时不写 journal（`core/pipeline.go:558-565`） |
| "元数据全空时保持原名，不产出 ` - .ext`" | `templateRule.Apply` 全空 META 跳过 + 空结果保护（`core/rules.go:203-237`） |
| "编号在 NFO 里找不到就报错跳过，绝不猜" | NFO 有分集标题但编号缺失时报错（`core/nfo.go:396-399`） |
| "非法字符转全角" | `sanitizeRule` 的 `reserved` 映射表（`core/rules.go:684-691`） |
| "AI 结果缓存，反复改参数不重复请求" | `prefetchAIProgressCtx` 的 cache（`core/pipeline.go:181`）——注意：缓存生命周期是**单次运行**，跨次运行不缓存 |
| "执行前告知 AI 请求量" | `AICallCount`（`core/pipeline.go:148`），GUI 用它显示"将调用 AI N 次"（`gui/main.go:3626`） |
| "AI 默认超时 300 秒 / 并发 4" | `DefaultAITimeoutSeconds`（`core/ai.go:72`）、`DefaultAIConcurrency`（`core/pipeline.go:120`） |
| "GUI 默认设计是本地优先" | AI 地址/模型默认留空，不写死 OpenAI（`gui/settings.go:96-110` 注释） |

### 实现超出 README 的部分（README 未记载，非虚构）

> **TODO-VERIFY: 文档未覆盖的变量**
> `ExpandVars` 实际支持以下变量，但 README 的变量表未列出：`<SIZE>`（字节数，`core/vars.go:76-79`）、`<R>`（8 位随机字母数字，`core/vars.go:81-82`）、`<DATE>` `<TIME>` `<Y>` `<M>` `<D>` `<H>` `<TM>` `<S>`（文件修改时间）、`<CDATE>` 系列（当前时间，`core/vars.go:89-91`）、`<SELF>`/`<PARENT>`（`core/vars.go:72-74`）。这些是 xTools 风格的遗留能力，建议补进 README 或确认是否打算保留。

> **TODO-VERIFY: NOTES.md 与 release.yml 矛盾**
> `NOTES.md`（本地笔记，不入库）说"Linux 只出 CLI，不出 GUI"，但 `.github/workflows/release.yml:212-217` 明确构建并发布 `ncreamer-gui-linux-*.tar.gz`、`.deb`、`.rpm`，README 也给了 Linux GUI 下载命令。**以 release.yml 与 README 为准**，NOTES.md 该条已过时。

### CLI 与 GUI 的日志路径差异（有意设计，但 README 未说明）

- CLI 默认 `-journal .ncreamer-journal.json`（相对当前目录，`cmd/ncreamer/main.go:154`）
- GUI 默认日志在用户配置目录：`os.UserConfigDir()/ncreamer/journal.json`（`gui/settings.go:87-95`），理由是相对路径换目录启动后"撤销上次"会失效

### 文档疑似笔误

> **TODO-VERIFY: README 中 NFO 示例路径含制表符**
> README「按 NFO 编号命名」一节示例写作 `ncreamer -r 'nfo=file=D:\TV\Severance	vshow.nfo'`，其中 `Severance` 与 `vshow.nfo` 之间是一个真实的 Tab 字符，疑为 `Severance\tvshow.nfo` 被 Markdown/编辑器吃掉反斜杠所致。`nfo` 规则的 `file=` 参数按原始路径读取（`core/nfo.go:337` `loadNFOAt`），示例按字面复制会找不到文件。

### 行为细节提醒（阅读代码时容易踩的坑）

1. `<AI:…>` 解析失败的文件被标记为错误并**原样保留**，不会改名字面量 `<AI:…>` 或空片段（`core/pipeline.go:87-95`，`core/ai.go:305-310`）。
2. 大小写/全角半角这类"同一文件换个写法"的改名走**临时名中转**（`core/pipeline.go:584-599` `rename`），否则在不区分大小写的卷上 OS 会拒绝。
3. `SplitExt` 按最后一个 `.` 切分扩展名（`core/rules.go`），与 GUI 卡片显示保持同源；仅前导点（`.gitignore`）与尾随点（`foo.`）不拆扩展名，带空格的扩展名（如 `.jpge bak`）照常识别。
4. seq 的组计数器 `Counters` 跨文件共享于整批（`core/pipeline.go:52`），`group:ext|dir` 决定计数是否重开。

---

## 目录索引（供增量更新）

> 修改了下列源码文件时，按映射更新对应 Wiki 页。每页文末的「源码锚点」列出该页引用的全部行号。

| 源码路径 | 对应 Wiki 页 |
|---|---|
| `README.md` / `SPEC.md`（若补入） | [index.md](index.md) |
| `cmd/ncreamer/main.go` | [architecture.md](architecture.md) |
| `core/rules.go` | [modules/core-rules.md](modules/core-rules.md) |
| `core/pipeline.go` | [modules/core-pipeline.md](modules/core-pipeline.md)、[architecture.md](architecture.md) |
| `core/vars.go`、`core/convert.go` | [modules/core-vars.md](modules/core-vars.md) |
| `core/meta.go` | [modules/core-meta.md](modules/core-meta.md) |
| `core/nfo.go` | [modules/core-nfo.md](modules/core-nfo.md) |
| `core/ai.go` | [modules/core-ai.md](modules/core-ai.md)、[modules/core-pipeline.md](modules/core-pipeline.md) |
| `core/aisource.go` | [modules/core-aisource.md](modules/core-aisource.md) |
| `core/journal.go`、`core/csvlist.go`、`core/namecheck.go`、`core/regexerr.go` | [modules/core-io.md](modules/core-io.md) |
| `gui/main.go`、`gui/panes.go`、`gui/rules_editor.go`、`gui/flows.go`、`gui/fileinfo.go` | [modules/gui-app.md](modules/gui-app.md) |
| `gui/settings.go`、`gui/settings_ui.go`、`gui/theme.go`、`gui/material.go`、`gui/oklch.go`、`gui/control_look.go`、`gui/dialog_style.go` | [modules/gui-app.md](modules/gui-app.md) |
| `gui/flowchart.go`、`gui/help_ui.go`、`gui/winborder_windows.go` | [modules/gui-app.md](modules/gui-app.md) |
| `build.ps1`、`.github/workflows/*.yml`、`presets/` | [architecture.md](architecture.md) |

### 全部页面

- [index.md](index.md) — 总览与导航（本页）
- [architecture.md](architecture.md) — 仓库布局、双入口数据流、构建与发布
- [modules/core-rules.md](modules/core-rules.md) — 规则系统
- [modules/core-pipeline.md](modules/core-pipeline.md) — 执行流水线与预检
- [modules/core-vars.md](modules/core-vars.md) — 变量展开与文本转换
- [modules/core-meta.md](modules/core-meta.md) — 元数据读取
- [modules/core-nfo.md](modules/core-nfo.md) — NFO 编号命名
- [modules/core-ai.md](modules/core-ai.md) — AI 客户端
- [modules/core-aisource.md](modules/core-aisource.md) — AI 内容采样
- [modules/core-io.md](modules/core-io.md) — 撤销日志 / CSV / 文件名检查
- [modules/gui-app.md](modules/gui-app.md) — GUI 应用
