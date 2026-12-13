# 架构总览

## 仓库布局

```
ncreamer/
├── cmd/ncreamer/main.go      # CLI 入口（单文件，~300 行）
├── core/                     # 规则引擎（无 UI 依赖，module "ncreamer"）
│   ├── rules.go              # Rule 接口 + 全部规则实现 + 解析
│   ├── pipeline.go           # 计划生成 / 预检 / 执行 / AI 预取
│   ├── vars.go               # <VAR> 展开、拼音
│   ├── convert.go            # OpenCC 繁简、假名→罗马音
│   ├── meta.go               # 容器元数据（EPUB/MP3/FLAC/OGG/MP4/MKV/PDF）
│   ├── nfo.go                # NFO 解析与 nfo 规则
│   ├── ai.go                 # OpenAI 兼容客户端
│   ├── aisource.go           # AI 内容采样（PDF 文本层等）
│   ├── journal.go            # 撤销日志
│   ├── csvlist.go            # CSV 导入导出（sha256 指纹）
│   ├── namecheck.go          # 文件名合法性（Windows 规则的超集）
│   ├── regexerr.go           # Go 正则错误信息中文化
│   └── *_test.go / testdata/
├── gui/                      # GUI（独立 module "ncreamer-gui"，Go 1.27，replace ncreamer => ../）
│   ├── main.go               # app 结构、三栏视图、预览/执行/撤销（4395 行）
│   ├── rules_editor.go       # 步骤目录 catalog、guiRule→spec 序列化、参数编辑器
│   ├── flows.go              # 流程预设（内置 intents + 用户 Flows）
│   ├── settings.go / settings_ui.go
│   ├── material.go / oklch.go / theme.go / control_look.go   # 主题系统（OKLCH 派生）
│   ├── fileinfo.go           # 文件类型嗅探、扩展名配色
│   ├── flowchart.go / help_ui.go / illustration.go / icons.go
│   ├── panes.go              # 可拖动分隔栏
│   ├── winborder_windows.go  # DWM 窗口边框同色
│   └── e2e_test.go 等        # 无头单测 + 真实文件端到端
├── presets/book-meta.json    # 预设示例（{"rules":[...]}）
├── build.ps1                 # PowerShell 构建脚本（当前平台 / -All 交叉编译）
├── .github/workflows/        # ci.yml / release.yml / labeler.yml
└── docs/wiki/                # 本 Wiki
```

**两个 Go module**：根 module `ncreamer`（go 1.22.5，含 core 与 CLI）；`gui/` 是独立 module `ncreamer-gui`（go 1.27.3，用 `tool github.com/egoist/mygo/cmd/mygo` 构建原生应用），通过 `replace ncreamer => ../` 引用同一份 core（`gui/go.mod`）。

## 双入口 → 单核心

CLI 与 GUI 不共享任何 UI 代码，只共享 core 的数据结构 `[]core.RenameOp`：

```mermaid
flowchart LR
    subgraph CLI["cmd/ncreamer"]
        FLAGS["flag 解析 -r/-p/-apply/-journal/-recursive"]
        EXPAND["expandInputs: 字面路径优先于 glob"]
    end
    subgraph GUI["gui 包 app 结构"]
        STEPS["步骤列表 []guiRule"]
        SPEC["guiRule.spec() → spec 字符串"]
        PREVIEW["previewRun（goroutine + ctx）"]
    end
    CORE["core.ParseRules → RunPipelineProgressCtx → preflight"]
    PLAN["plan []core.RenameOp{Dir,OldName,NewName,Err,Applied}"]
    APPLY["core.ApplyPlanReport / core.UndoJournalReport"]

    FLAGS --> EXPAND --> CORE
    SPEC --> CORE
    PREVIEW --> CORE
    CORE --> PLAN
    PLAN --> APPLY
    APPLY --> J["journal.json（撤销日志）"]
```

- CLI 侧：`cmd/ncreamer/main.go:65`（`main`）→ `expandInputs`（`cmd/ncreamer/main.go:249-297`，字面存在的路径优先于 glob 解释，这样文件名里带 `[ ] ? *` 也能用）→ `core.RunPipeline` → 逐行打印 `*`/`!` 标记 → `-apply` 时 `core.ApplyPlan`。
- GUI 侧：中栏步骤是 `[]guiRule`（`gui/rules_editor.go:16`），每条可序列化成与 CLI 完全相同的 spec 字符串（`gui/rules_editor.go:371` `spec()`），由 core 的 `ParseRules` 统一解析——**GUI 和 CLI 的规则语义天然一致**。

## 预览与执行的状态流转

```mermaid
stateDiagram-v2
    [*] --> Stale: 添加文件 / 编辑步骤 / 换主题无关项
    Stale --> Previewing: 点「预览」（含 AI 时显式）
    Previewing --> PlanReady: RunPipelineProgressCtx 返回 plan
    PlanReady --> Executable: planSpec == 当前 spec 且 planFiles == 文件数
    Executable --> Stale: spec 或文件数再变（planStale，主按钮置灰）
    Executable --> Applied: ApplyPlanReport 真改名 ≥1
    Applied --> Applied: undo / clear（写回 appliedAt/appliedCount 横幅）
    PlanReady --> AICanceled: 用户点「停止」（aiStopped，整批不标红）
```

GUI 的"计划过期"判定在 `gui/main.go:3482`（`planStale`）：因为含 `<AI:>` 的步骤不能实时重算（会联网），改了模板后 `ops` 会停在旧计划上，把 spec 记进 `planSpec`（`gui/main.go:74` 附近注释）与当前 spec 对比，过期时**执行按钮置灰并提示先点预览**——防止"按下执行的是改之前的计划"。

## 构建与发布

| 产物 | 命令 | 说明 |
|---|---|---|
| CLI（当前平台） | `go build ./cmd/ncreamer` | 无 cgo |
| GUI（Windows） | `cd gui && go build -H=windowsgui .` | 双击无黑框 |
| 全平台 | `.\build.ps1 -All` | windows/linux/darwin × amd64/arm64 到 `dist\` |
| 发布 | `git tag vX.Y.Z && git push` | release.yml 自动交叉编译 → SHA256SUMS + install.sh → draft release |

- 版本号：CLI 由 `build.ps1` 注入 `-ldflags -X main.version=`（`cmd/ncreamer/main.go:21`）；**GUI 版本以 `gui/mygo.json` 的 `version` 为准**，写进 PE 版本信息（`build.ps1:25-29`）。两者要一起升。
- CI 用 `go-version-file: gui/go.mod`（真实需求 1.27），而不是根模块的 1.22（NOTES.md 记录了这个踩坑）。
- 发布产物命名：CLI `ncreamer-<goos>-<goarch>[.exe]`；GUI Windows 为单 exe，macOS 为 `.app` zip，Linux 为 `.tar.gz` + `.deb` + `.rpm`（`.github/workflows/release.yml:103-125`）。

> **TODO-VERIFY: NOTES.md 与 release.yml 矛盾**
> NOTES.md 声称"Linux 只出 CLI，不出 GUI"，但 release.yml 与 build.ps1 均构建 Linux GUI 并随 release 发布，README 也给出 Linux GUI 安装命令。以 release.yml 为准，NOTES.md 已过时。

## CLI 子命令一览

| 子命令 | 入口 | 行为 |
|---|---|---|
| `ncreamer [flags] 文件...` | `cmd/ncreamer/main.go:65` | 规则管道，默认预览 |
| `ncreamer export -o list.csv` | `cmd/ncreamer/main.go:66` | 导出 sha256 + dir + name + new_name |
| `ncreamer import [-apply] list.csv` | `cmd/ncreamer/main.go:94` | 指纹认领生成 plan，走同一 `preflight`/`ApplyPlan` |
| `ncreamer undo -journal F` | `cmd/ncreamer/main.go:129` | 整批回放 |
| `ncreamer -v` | `cmd/ncreamer/main.go:138` | 版本 |

## GUI 运行时要点

- **单实例**：`mygo.App.RequestSingleInstanceLock()`（`gui/main.go:4145-4147`）——两个实例会互相覆盖 journal。第二个实例不静默退出，`OnSecondInstance` 把已有窗口提到前面。
- **外部文件入口**：`mygo.App.OnOpenFile`（`gui/main.go:4171`）接住双击/打开方式/拖图标与第二实例转来的文件。
- **退出前持久化步骤**：`OnBeforeQuit` → `persistSteps()`（`gui/main.go:4179-4182`），注销/关机也同步完成。
- **窗口边框同色**：整个界面自绘，唯一不由程序画的像素是 DWM 那 1px 边框，`syncWindowBorder` 每帧对色、变了才调系统调用（`gui/main.go:4235`，Windows 实现见 `gui/winborder_windows.go`）。

## 源码锚点

- `cmd/ncreamer/main.go:22`（version 变量）、`:65`（main）、`:249`（expandInputs）
- `gui/go.mod`（独立 module 与 replace）
- `gui/main.go:4143-4216`（GUI main：单实例/OnOpenFile/OnBeforeQuit/窗口创建）
- `build.ps1:25-29`（GUI 版本号来源）
- `.github/workflows/release.yml:75-125`（交叉编译与产物命名）
