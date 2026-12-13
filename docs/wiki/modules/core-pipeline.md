# 执行流水线（core/pipeline.go）

## 职责与边界

负责把 `[]Rule × []文件` 变成 `[]RenameOp` 计划，并负责真正的执行与撤销对接。**不做**：规则解析（`rules.go`）、AI HTTP 细节（`ai.go`，本文件只做预取调度）、NFO 解析（`nfo.go`）。

## 核心数据结构

| 结构 | 位置 | 字段 |
|---|---|---|
| `RenameOp` | `core/pipeline.go:16-24` | `Dir`、`OldName`、`NewName`、`Err`（不序列化）、`ErrText`、`Applied`（仅本轮真改才 true）——即 journal/CSV 的行格式 |
| `ApplyReport` | `core/pipeline.go:480-486` | `Renamed`/`Failed`/`Skipped`/`Unchanged`——**在 `os.Rename` 成功那一刻统计**，不回读可变的 `op.Applied`（注释解释了重入/残留状态导致"既成功又失败"的历史 bug） |

## 主流程 RunPipelineProgressCtx

`core/pipeline.go:50-127`，三个入口层层包装：`RunPipeline`（`:27`）→ `RunPipelineProgress`（`:38`）→ 本函数。

```mermaid
flowchart TB
    IN["runCtx + rules + files + aiProgress"] --> AIC["prefetchAIProgressCtx<br/>并发预取所有 (file, instruction) 对"]
    AIC --> CACHE["aiCache（key=路径+\\0+指令）<br/>aiErrs（按文件路径）"]
    CACHE --> LOOP{"逐文件 i"}
    LOOP --> SPLIT["filepath.Split → op{Dir,OldName}"]
    SPLIT --> ANL["analyze(rules): needsMeta/needsAI"]
    ANL -- needsMeta --> META["ExtractMeta（带 metaCache）"]
    ANL -- needsAI 且 aiErrs[f] --> FAIL["op.Err = aiErr<br/>原样保留名字，绝不改成占位符"]
    META --> RULES
    FAIL --> PLAN
    ANL -- 其余 --> RULES["顺序 applyRule<br/>出错即 break，报'规则 %d（%T）'"]
    RULES --> EMPTY["结果为空名 → 报错"]
    EMPTY --> PLAN["plan += op；errs 汇总"]
    PLAN --> PRE["preflight(plan)"]
    PRE --> OUT["return plan, errs"]
```

要点：

- **共享计数器**：`counters := map[string]int{}`（`core/pipeline.go:52`）跨文件共享，seq 的 `group:ext|dir` 分组编号依赖它。
- **AI 失败的文件**被标错后 `continue`，不进规则循环（`core/pipeline.go:87-95`）——预览显示为问题行，执行时被跳过。
- **context 只管网络阶段**（`core/pipeline.go:41-48` 注释）：规则求值是纯 CPU 工作，"半应用一条规则链比跑完更糟"，没有取消。

## AI 预取（prefetchAIProgressCtx）

`core/pipeline.go:181-268`：

1. 扫描所有文件 × `aiInstructions(rules)`（`core/pipeline.go:398-421`，只从 `templateRule` 和 `replaceRule.new` 收集 `<AI:…>`），构建去重 job 列表；cache 先占位（`cache[key] = ""`）防重复排队；
2. 并发度 = `AIConcurrency()`（`core/pipeline.go:270-283`：GUI override > `NCREAMER_AI_CONCURRENCY` 环境变量 > 默认 4）；
3. **熔断**：`isFatalAIError`（服务器无响应类）置 `aborted`，后续 job 不再发新请求，报"AI 已跳过（服务器无响应，批量已中止）"（`core/pipeline.go:233-247`）；
4. **用户取消**：`runCtx.Err() != nil` 时排队中的 job 直接以 `errAICanceled` 结束；已发出的由 HTTP client 的 ctx 中断；
5. **进度**：`done` 对跳过和失败的请求也 +1——"进度条卡在一个失败请求上比没有进度条更糟"（`core/pipeline.go:217-224`）。

预估接口 `AICallCount(rules, files)`（`core/pipeline.go:148-165`）与 job 构建循环**逐行镜像**（含重复 key 保留），保证"将调用 AI N 次"的数字与实际一致。

## preflight 预检

`core/pipeline.go:326-377`，三趟扫描，只处理"会改名且无错"的行：

1. **目标撞车**：同 `(Dir, NewName)` 被多个文件命中 → "新名字与其他 N 个文件相同，批量执行会互相覆盖"；
2. **目标已存在**：`os.Lstat` 命中且不与源文件同体（`samePathAsSource`，`core/pipeline.go:569-580`，用 `os.SameFile` 放行大小写改名）→ "目标已存在同名文件"；
3. **名字合法性**：`CheckName(NewName)`（`core/namecheck.go:35`）——Windows 保留字符/保留设备名/控制符/分隔符，在**所有平台**统一按 Windows 规则查（是超集）。注释明示：以前一条都不查，预览绿油油、执行时被系统静默改名，日志就对不上盘，撤销也退不回去。

## 执行 ApplyPlanReport

`core/pipeline.go:499-552`：

```mermaid
flowchart TB
    P["plan"] --> L{"逐文件（带 progress 回调）"}
    L -- Err!=nil --> SK["Skipped++（Applied 先清 false）"]
    L -- Old==New --> UN["Unchanged++"]
    L --> CK["CheckName 二次校验<br/>（防手搓 plan 绕过 preflight）"]
    CK -- 失败 --> FA["Failed++"]
    CK --> EX["目标已存在检查（自身除外）"]
    EX -- 失败 --> FA
    EX --> RN["rename(old,new,self)"]
    RN -- 成功 --> OK["Applied=true；Renamed++；ops+=op"]
    OK --> W{"len(ops)>0?"}
    W -- 是 --> J["WriteJournal(journal, ops)"]
    W -- 否 --> N["不写日志：全失败时照写会<br/>覆盖上一批唯一的撤销记录"]
```

大小写改名走临时名中转（`core/pipeline.go:584-599`）：`new + ".ncreamer-tmp"` 两跳，第二跳失败尽力还原——不区分大小写的卷上 `os.Rename(A, a)` 会因同名碰撞失败。

## 与 GUI 的契约

| core 接口 | GUI 用法 |
|---|---|
| `RunPipelineProgressCtx` | `gui/main.go:3707`（`previewRun`，goroutine 中跑，ctx 可被「停止」取消） |
| `AICallCount` | `gui/main.go:3626`，执行按钮旁"将调用 AI N 次" |
| `aiProgress` 回调 | `gui/main.go:3560`（`aiPrefetchHook`），多 goroutine 回调由 `app.aiMu` 保护 |
| `ApplyPlanReport` | `gui/main.go:4006`（`apply`），用 `ApplyReport` 直接渲染底部统计 |
| `UndoJournalReport` | `gui/main.go:4059`（`undo`），逐行恢复行内状态 |

## 源码锚点

- `core/pipeline.go:16`（RenameOp）、`:27`（RunPipeline）、`:50`（RunPipelineProgressCtx）、`:120`（DefaultAIConcurrency）、`:148`（AICallCount）、`:181`（prefetchAIProgressCtx）、`:270`（AIConcurrency）、`:297`（applyRule）、`:326`（preflight）、`:379`（analyze）、`:398`（aiInstructions）、`:424`（ApplyPlan）、`:480`（ApplyReport）、`:499`（ApplyPlanReport）、`:569`（samePathAsSource）、`:584`（rename）
- 对应测试：`core/pipeline_test.go`、`core/pipeline_ai_test.go`、`gui/ai_stop_test.go`、`gui/applied_test.go`
