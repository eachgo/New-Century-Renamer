# 规则系统（core/rules.go）

## 职责与边界

负责三件事：① 定义管道的单步抽象 `Rule` 与每文件上下文 `Ctx`；② 把 spec 字符串（CLI `-r` 参数 / GUI 步骤序列化产物）解析成 `[]Rule`；③ 实现 15 种规则本身。**不做**：文件 I/O（除 sanitize/pinyin 等纯文本变换）、执行改名、AI 网络请求——那些在 `pipeline.go` / `ai.go`。

## 核心抽象

| 元素 | 位置 | 说明 |
|---|---|---|
| `Rule` 接口 | `core/rules.go:14-18` | `Apply(ctx *Ctx, dir, name string) (string, error)`：变换当前名，返回新名 |
| `Ctx` | `core/rules.go:20-29` | `Seq`（1 基序号）、`Meta`（元数据表）、`Vars`（AI cache 回调）、`Counters`（seq 分组计数，跨文件共享）、`Active`（filter 状态）、`Scope`（"name"/"ext"） |
| `stateRuleMarker` | `core/rules.go:32-33` | 实现 `isStateRule()` 的规则是**状态步**：对不活跃文件也执行（filter/unfilter/scope） |
| `filteredRule` 包装 | `core/rules.go:114-126` | `if:模式>>规则` 语法糖：名字大小写不敏感通配匹配才套内层规则（`matchFilter` `:128`） |

## 规则解析

`ParseRules(specs []string)`（`core/rules.go:38-127`）：

1. 先剥 `if:模式>>` 前缀（缺失 `>>` 直接报错，`core/rules.go:42-48`）；
2. `strings.Cut(spec, "=")` 分出规则名与参数串，`splitArgs` 按 `,` 分参并支持 `\,` `\` 转义（`core/rules.go:170-190`）——正则参数里的 `{1,3}` 因此能活着到达 `regexp.Compile`；
3. switch 分发到各构造器；未知名报 `规则 %d：未知规则 %q`；
4. 有 `if:` 前缀则包一层 `filteredRule`。

## 规则清单（实现与 README 对齐情况）

| 规则名 | 类型 | 关键行为 | 源码 |
|---|---|---|---|
| `template=T` | `templateRule` | 先查 `<META:>` 空键（是笔错不是"无元数据"）、META 全空则跳过、展开后残留未知 `<…>` 报错、结果空白保持原名 | `core/rules.go:203-237`（`badMetaRefs` `:239`、`unknownVars` `:253`） |
| `replace=OLD,NEW[,regex]` | `replaceRule` | **空查找串报错**（会匹配每个字符之间）；NEW 先过 `ExpandVars` 所以能用 `<SEQ>`；regex 编译错误经 `regexErrText` 中文化 | `core/rules.go:309-354`（构造 `:314`、空串报错 `:323`、正则 `:332`） |
| `pinyin` | `pinyinRule{}` | stem 转拼音（`core/vars.go:138`），扩展名保留 | `core/rules.go:575-580` |
| `sanitize` | `sanitizeRule{}` | 9 个保留字符→全角映射表 `reserved`（`core/rules.go:684`）、去控制符、去首尾空格/结尾点 | `core/rules.go:685-704` |
| `case=upper\|lower\|title` | `caseRule` | title 按空格分词首字母大写 | `core/rules.go:356-381` |
| `insert=POS,TEXT` | `insertRule` | `end`=扩展名前插入；POS 按 rune 计，负数从尾数（`normPos` `:443` 截断到边界） | `core/rules.go:384-412` |
| `delete=POS,LEN` | `deleteRule` | 同上，LEN 超长截到末尾 | `core/rules.go:414-456` |
| `truncate=MAXLEN` | `truncateRule` | 只截 stem，rune 计 | `core/rules.go:458-477` |
| `ext=NEWEXT` | `extRule` | 空串=去扩展名；`scope=ext` 下直接设裸扩展名 | `core/rules.go:479-491` |
| `seq`/`num` | `seqRule` | 两种语法：位置式 `START,WIDTH,STEP` 与键值式 `start:…,width:…,step:…,base:digit\|letter,case:…,group:none\|ext\|dir,tpl:…`（tpl 吃到串尾，`<N>`/`<NAME>`/`<.EXT>` 可用） | `core/rules.go:514-645`（构造 `:522`、Apply `:594`） |
| `filter=P[,invert]` | `filterStep` | **状态步**：置 `ctx.Active`，后续步骤跳过不匹配文件 | `core/rules.go:137-147` |
| `unfilter` | `unfilterStep` | **状态步**：恢复 `Active=true` | `core/rules.go:149-156` |
| `scope=name\|ext` | `scopeStep` | **状态步**：后续规则只作用于 stem 或裸扩展名（调度在 `pipeline.go` 的 `applyRule`，`core/pipeline.go:297-324`） | `core/rules.go:159-166` |
| `cc=s2t\|t2s` | `ccRule` | OpenCC 词典（`core/convert.go:28`/`:36`），出错保持原名 | `core/rules.go:657-672` |
| `romaji` | `romajiRule` | 假名→罗马音（`core/convert.go:113`） | `core/rules.go:674-680` |
| `nfo[=T][,file=P]` | `nfoRule` | 见 [NFO 模块](core-nfo.md) | `core/nfo.go:317` |

## 数据流（一次 `ParseRules` + 逐文件应用）

```mermaid
flowchart LR
    S["spec 字符串<br/>if:*.mp3>>replace=a,b"] --> CUT["剥 if: 前缀"]
    CUT --> ARGS["splitArgs（\\, 转义）"]
    ARGS --> SW{"switch 规则名"}
    SW --> R["Rule 值（可能带构造错误）"]
    R --> WRAP["有 if: 则包 filteredRule"]
    WRAP --> LIST["[]Rule"]
    LIST --> LOOP{"逐文件"}
    LOOP -- 状态步 --> ST["改 Ctx.Active / Scope，名字不变"]
    LOOP -- 普通步 + Active=false --> PASS["原样通过"]
    LOOP -- 普通步 + scope=name --> NAME["只变换 stem"]
    LOOP -- 普通步 + scope=ext --> EXT["只变换裸扩展名"]
    LOOP -- 默认 --> WHOLE["变换整个名字"]
```

## 状态流转（filter/scope 对单个文件）

```mermaid
stateDiagram-v2
    [*] --> Active_true
    Active_true --> Active_false: filter=P（不匹配/invert 匹配）
    Active_false --> Active_true: unfilter / filter 反向命中
    note right of Active_false
        状态步照常执行；
        普通规则原样通过
    end note
    Active_true --> Scope_name: scope=name
    Active_true --> Scope_ext: scope=ext
    Scope_name --> Active_true: 后续每步只动 stem
    Scope_ext --> Active_true: 后续每步只动裸扩展名
```

## 易错点（源码注释明示）

1. **`SplitExt` / `splitExt` 切分规则**（`core/rules.go`）：按最后一个 `.` 切分（与 OS 及 GUI 扩展名胶囊同源），允许扩展名含空格（如 `.jpge bak`）；仅 `i <= 0`（点在开头，如 `.gitignore`）或 `i == len(name)-1`（点在末尾，如 `foo.`）时不拆扩展名。
2. **`replaceRule.Apply` 有第二道空串闸**（`core/rules.go:339-343`）：规则可能来自导入 JSON 或调用方直接构造、绕过 `newReplaceRule`，此时空查找串必须"什么都不做"。
3. **`unknownVars` 放行纯数字**（`core/rules.go:253-269`）：`track<3>` 这种合法文件名不报"不认识的变量"。
4. **seq 计数器 key**（`core/rules.go:604`）：`"seq|" + 组键`；组键为扩展名或目录。注意 `Counters` 由 pipeline 创建并在整批共享，单文件单独调用 `Apply` 时若 `Counters` 为 nil 会就地建一个（每次从 start 重新计）。

## 源码锚点

- `core/rules.go:14`（Rule）、`:20`（Ctx）、`:38`（ParseRules）、`:114`（filteredRule）、`:137`（filterStep）、`:149`（unfilterStep）、`:159`（scopeStep）、`:170`（splitArgs）、`:201`（templateRule）、`:203`（templateRule.Apply）、`:253`（unknownVars）、`:309`（replaceRule）、`:314`（newReplaceRule）、`:356`（caseRule）、`:384`（insertRule）、`:414`（deleteRule）、`:443`（normPos）、`:458`（truncateRule）、`:479`（extRule）、`:493`（splitExt）、`:514`（seqRule）、`:522`（newSeqRule）、`:594`（seqRule.Apply）、`:629`（letterNumber）、`:648`（pinyinRule）、`:657`（ccRule）、`:674`（romajiRule）、`:684`（reserved 表）、`:691`（sanitizeRule.Apply）
- 对应测试：`core/punct_test.go`、`core/namecheck_test.go`、`core/pipeline_test.go`（行为断言）
