# GUI 应用（gui/ 包）

## 职责与边界

单包 `main`（module `ncreamer-gui`，Go 1.27，`replace ncreamer => ../`），基于 [mygo](https://github.com/egoist/mygo) 框架自绘 GPU 原生 UI（无 HTML/JS/浏览器内核，Linux 经 `purego` 动态加载 libepoxy/libEGL/libpango/libX11）。**所有改名语义都委托 core**：GUI 只产生 spec 字符串（与 CLI `-r` 同格式），调用 `core.ParseRules`/`RunPipelineProgressCtx`/`ApplyPlanReport`。

## 文件地图

| 文件 | 职责 | 关键锚点 |
|---|---|---|
| `main.go`（4395 行） | `app` 结构、三栏视图、预览/执行/撤销、文件列表、拖放、快捷键、单实例 | `app` `:44`、`view` `:251`、`main` `:4143` |
| `rules_editor.go` | 步骤目录 `catalog`、`guiRule`↔spec 序列化、参数编辑器、模板变量插入 | `guiRule` `:16`、`catalog` `:145`、`spec()` `:371` |
| `flows.go` | 流程预设：内置 intents + 用户保存的 Flows（`{"steps":[…]}`） | `flow` `:23`、`flowFromRules` `:39`、`builtinFlows` `:176` |
| `settings.go` / `settings_ui.go` | 设置持久化与对话框 | `Settings` `:14`、`ApplySettings` `:131` |
| `material.go` / `oklch.go` / `theme.go` / `control_look.go` / `dialog_style.go` | 主题系统：种子色→OKLCH→整套派生色 | `themeFor` `:71`、`buildTheme` `:87`（material.go）、`colorToOklch` `:14`（oklch.go） |
| `fileinfo.go` | 文件类型嗅探（魔数）、格式标签、扩展名配色 | `sniffMagic` `:236`、`assignExtColors` `:392` |
| `panes.go` | 三栏可拖分隔，位置持久化 | `splitPanes` `:24`、`persistSplit` `:106` |
| `flowchart.go` / `help_ui.go` | 帮助页内的泳道流程图（Painter 自绘） | `flowDiagram` `:66` |
| `winborder_windows.go` | DWM 窗口边框同色（测试缝 `setWindowBorder` `gui/main.go:4216`） | — |

## app 结构与三栏布局

`app`（`gui/main.go:44-247`）持有全部状态。README 的三栏对应三个视图函数：

```mermaid
flowchart TB
    VIEW["app.view(c) — gui/main.go:251"]
    VIEW --> CAT["catalogView :714<br/>左栏：功能目录<br/>（分组吸顶、钉选「常用」、折叠、搜索）"]
    VIEW --> STEPS["stepsView :1199<br/>中栏：任务步骤卡片<br/>（多选/拖拽重排/删除可撤销/参数编辑）"]
    VIEW --> FILES["filesView :2095<br/>右栏：文件列表<br/>（原名→新名、红字原因、分组吸顶、行内 flash 高亮）"]
    VIEW --> BAR["statusBar :452<br/>底栏：状态/警示文字 +「执行更名」主按钮 +「撤销上次」"]
    CAT & STEPS & FILES & BAR --> PANES["splitPanes（panes.go:24）<br/>两条分隔线位置存 Settings.SplitL/SplitM"]
```

状态语义（源码注释是第一手文档）：

- `planSpec` / `planFiles`：算出 `ops` 时的步骤 spec 与文件数快照。含 `<AI:>` 的步骤不能实时重算（要联网），所以 spec 一变主按钮置灰并提示"先点预览"（`planStale` `:3482`）。
- `aiCancel` / `aiStopped`：「停止」按钮的取消句柄与"用户自己停的"标记——取消让未发请求以 `errAICanceled` 结束，但底栏不把整批标红。
- `appliedAt` / `appliedCount`："刚才这一批"的时间与成功数，用于执行完的横幅。
- `stepUndo` 栈：删除步骤是**低危**操作，做成可撤销条（几秒消失）；"撤销上次""清空列表"是高危，保留红色二次确认——README"危险该在手落下去那一刻才显现"的实现。

## 预览数据流

```mermaid
sequenceDiagram
    participant U as 用户
    participant A as app（主线程）
    participant G as previewRun goroutine
    participant C as core

    U->>A: 编辑步骤（spec 变化）
    A->>A: specKey() 与 lastSpec 比较
    alt 不含 AI 且无 planStale
        A->>A: 实时同步重算（即时预览）
    else 含 <AI:> 或点「预览」
        A->>G: previewAsync（:3513）
        G->>C: RunPipelineProgressCtx(runCtx, rules, files, aiProgress)
        C-->>G: aiProgress(done,total)（多 goroutine，aiMu 加锁）
        G-->>A: plan（回到主线程更新 ops）
    end
    A-->>U: 右栏逐行"原名 → 新名"+ 结果 chip
    Note over A: AI 请求量提示：aiCallCount(:3626)<br/>"将调用 AI N 次"
```

- 同步入口 `preview`/`previewSync`（`gui/main.go:3586`/`:3698`），异步 `previewAsync`（`:3513`）→ `previewRun`（`:3707`）。
- `stopAI`（`:3590`）：取消 `aiCancel` 并标记 `aiStopped`。
- 行状态 `rowOutcome`（`:2791`）/ `resultChip`（`:2829`）：`*` 将改名、`!` 有问题、空 不变。

## 执行与撤销

- `apply`（`gui/main.go:4006`）：调 `core.ApplyPlanReport`，用返回的 `ApplyReport`（在 rename 现场统计，见 [pipeline 模块](core-pipeline.md)）渲染"成功 N 失败 M"；执行前若 `planStale` 主按钮置灰。
- `undo`（`:4059`）：调 `core.UndoJournalReport`，按 `UndoReport.Restored/Failed` 恢复行内状态；日志路径来自 `Settings.Journal`（默认 `os.UserConfigDir()/ncreamer/journal.json`，`gui/settings.go:87-95`）。
- 撤销信息条 `undoTip`（`:3952`）用 `JournalSummary` 显示"上次改了 N 个文件"。

## 设置（Settings）

`gui/settings.go:14-66`，JSON 存在**可执行文件旁边**（`settingsPath` `:71-80`）：

| 字段组 | 内容 |
|---|---|
| `ai` | `base/key/model/timeout/concurrency/prompt`（0/空=用 core 默认，见 [AI 模块](core-ai.md) 的优先级链） |
| `journal` | 日志路径（默认用户配置目录） |
| `theme` | `mode`（跟随系统/浅色/深色）、`seed`（hex，空=跟随桌面强调色） |
| `pinned` / `folded` | 左栏钉选条目 id、手动折叠的分组 |
| `split_l` / `split_m` | 两条分隔线位置 |
| `steps` | 退出时的中栏步骤（与 Flows 同格式，只存与默认不同的参数） |
| `flows` | 用户保存的流程（内置 intents 每次现算，不落盘） |

持久化钩子：`OnBeforeQuit` → `persistSteps()`（`gui/main.go:4179`）。设置对话框的草稿模型：`settingsDraft` 编辑副本，取消即丢弃（`gui/main.go:104`）。

## 主题系统（matugen 思路）

```mermaid
flowchart LR
    SEED["种子色<br/>（跟随桌面强调色 or 用户 hex）"] --> OK["colorToOklch<br/>gui/oklch.go:14"]
    OK --> BT["buildTheme(seed)<br/>gui/material.go:87<br/>按 Material 3 海拔分层：<br/>基底→卡片→更高一层的步骤卡"]
    BT --> DT["derivedTheme<br/>（四档基底/中栏/右栏/卡片 + 分组类别色）"]
    DT --> WB["syncWindowBorder<br/>gui/main.go:4235：DWM 1px 边框<br/>每帧对色，变了才调系统调用"]
    DT --> FC["assignExtColors<br/>fileinfo.go:392：扩展名 chip 配色<br/>（常用扩展名固定色相，其余 hash 分配并避让）"]
```

- 明暗切换：`mygo.Theme.OnUpdated` 实时跟随（`gui/main.go:4211`），`seedFollow` 支持跟随桌面强调色（`systemAccent` `theme.go:63`）。
- 对比度保障：`oklch.go` 的 `relativeLuminance`/`contrastRatio`/`over`（`:39`/`:51`/`:91`），`inkOn`（material.go:360）决定前景墨色。

## 单实例与外部文件入口

`main`（`gui/main.go:4143-4214`）：

1. `RequestSingleInstanceLock` 失败即退出——两个实例会互相覆盖 journal；
2. `OnSecondInstance`：第二个实例把已有窗口提到前面（不静默退出）；
3. `OnOpenFile`：资源管理器双击/打开方式/拖到图标 → `openExternal`（`:4297`）进列表；
4. `OnFileDrop`：整窗接受拖放 → `addPaths`（`:2956`，按文件夹拖入自动分组）。

## 测试

- 无头单测：`cd gui && go test -skip '^TestE2E' .`（覆盖主题、布局、目录折叠、AI 停止、设置导入导出等约 60 个文件）；
- 端到端：`go test -run TestE2E`（`e2e_test.go`）真实建目录/改名/撤销；素材从当前目录逐级向上找 `testfile/`（最多 4 层，`NCREAMER_E2E_DIR` 可改工作副本位置，见 NOTES.md）。

## 源码锚点（gui/）

- `gui/main.go:44`（app）、`:251`（view）、`:452`（statusBar）、`:714`（catalogView）、`:966`（pinGroup）、`:1199`（stepsView）、`:2095`（filesView）、`:2791`（rowOutcome）、`:2956`（addPaths）、`:3107`（exportCSV）、`:3149`（importCSV）、`:3456`（stepSpecs）、`:3482`（planStale）、`:3513`（previewAsync）、`:3560`（aiPrefetchHook）、`:3590`（stopAI）、`:3626`（aiCallCount）、`:3707`（previewRun）、`:4006`（apply）、`:4059`（undo）、`:4143`（main）、`:4235`（syncWindowBorder）、`:4278`（bringToFront）、`:4297`（openExternal）
- `gui/rules_editor.go:16`（guiRule）、`:80`（ruleKinds）、`:145`（catalog）、`:308`（intents）、`:371`（spec()）、`:478`（summary()）、`:550`（templateVars）、`:768`（paramsEditor）
- `gui/flows.go:23`（flow）、`:39`（flowFromRules）、`:176`（builtinFlows）、`:196`（saveFlow）、`:223`（applyFlow）、`:291`（flowDialog）
- `gui/settings.go:14`（Settings）、`:71`（settingsPath）、`:87`（defaultJournalPath）、`:96`（defaultSettings）、`:109`（LoadSettings）、`:121`（SaveSettings）、`:131`（ApplySettings）、`:140`（ExportSettingsTo）、`:146`（ImportSettingsFrom）
- `gui/material.go:71`（themeFor）、`:87`（buildTheme）、`:260`（panes()）、`:304`（groupColor）；`gui/oklch.go:14`（colorToOklch）；`gui/theme.go:63`（systemAccent）
- `gui/fileinfo.go:236`（sniffMagic）、`:392`（assignExtColors）；`gui/panes.go:24`（splitPanes）、`:106`（persistSplit）、`:120`（persistSteps）；`gui/flowchart.go:66`（flowDiagram）；`gui/help_ui.go:20`（helpDialog）
