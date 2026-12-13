# 变量展开与文本转换（core/vars.go、core/convert.go）

## 职责与边界

`vars.go` 负责 `<VAR>` 占位符的展开（内置变量 / `<META:…>` / `<AI:…>` / `<Pinyin:…>`）与汉字转拼音。`convert.go` 负责 OpenCC 繁简互转与假名→罗马音。**不做**：模板错误检查（在 `rules.go` 的 `templateRule.Apply`）、AI 请求本身（`ai.go`）。

## ExpandVars

`core/vars.go:60-131`。用正则 `<([^<>]+)>` 找占位符，逐个查表：

```mermaid
flowchart LR
    T["模板字符串"] --> RE["正则匹配 &lt;…&gt;"]
    RE --> SW{"key 分发"}
    SW --> B["内置：NAME / EXT / .EXT / DIR / PARENT / SELF<br/>SIZE / R / SEQ / CRC32"]
    SW --> T1["时间：DATE/TIME/Y/M/D/H/TM/S<br/>（文件修改时间）<br/>CDATE 系列（当前时间）"]
    SW --> M["META:k → ctx.Meta 查表<br/>未命中回退空串"]
    SW --> PY["Pinyin:x → ToPinyin"]
    SW --> AI["AI:instr → ctx.Vars(路径+\\0+instr)"]
    AI -- 未命中 --> KEEP["保留字面量 &lt;AI:…&gt;<br/>（后续由 unknownVars 报错）"]
```

关键实现细节：

- **未命中的 `<META:…>` 回退空串**而不是保留字面量（`core/vars.go:101-109`）——注释明示：保留字面量会让无元数据的文件全部变成同一个名字，批量互相冲突。
- **AI cache key 必须与预取端一致**：`路径 + "\x00" + 指令正文`（不含 `AI:` 前缀）。`core/vars.go:117-124` 注释记录了历史 bug：曾用含前缀的 key，导致 AI 变量永远回填不了、模板里留着原样 `<AI:…>`。
- `<CRC32>`（`core/vars.go:97-102`）读整个文件算 IEEE CRC32；读取失败保留字面量。
- `<SIZE>`、`<R>`、`<DATE>` 系列是 xTools 风格遗留，**README 变量表未记载**（见 [index.md 的 TODO-VERIFY](../index.md#实现与-spec-的对齐与差异)）。`<R>` 每次展开生成新的 8 位随机串（`core/vars.go:42-49` `randToken`）。

## 模板变量总表（按实现）

| 变量 | 展开 | 源码行 |
|---|---|---|
| `<NAME>` / `<SELF>` | stem（不含扩展名） | `core/vars.go:66-67`（SELF `:74`）|
| `<EXT>` / `<.EXT>` | 扩展名（不带/带点） | `core/vars.go:77-78` |
| `<DIR>` / `<PARENT>` | 所在目录的 basename | `core/vars.go:72` |
| `<SIZE>` | 文件字节数；stat 失败保留字面量 | `core/vars.go:76-79` |
| `<R>` | 8 位随机字母数字（模式 2） | `core/vars.go:81-82` |
| `<DATE>` `<TIME>` `<Y>` `<M>` `<D>` `<H>` `<TM>` `<S>` | 文件修改时间各分量（`timeFormat`，`core/vars.go:18`） | `core/vars.go:83-88` |
| `<CDATE>` `<CTIME>` `<CY>` … | 当前时间各分量 | `core/vars.go:89-91` |
| `<SEQ>` | 批内 1 基序号（`ctx.Seq`） | `core/vars.go:103-105` |
| `<CRC32>` | 文件内容 CRC32（8 位大写十六进制） | `core/vars.go:97-102` |
| `<META:key>` | `ctx.Meta[key]`，未命中空串 | `core/vars.go:106-110` |
| `<Pinyin:x>` | x 转拼音；`<Pinyin:NAME>` 转 stem | `core/vars.go:112-118` |
| `<AI:指示>` | AI cache 回填，未命中保留字面量 | `core/vars.go:119-127` |
| `<NFO:…>` / `<NFOName>` | 仅 `nfo` 规则内可用（见 [NFO 模块](core-nfo.md)） | `core/nfo.go:429-475` |

## ToPinyin

`core/vars.go:138-156`：逐 rune 处理——先 `toHalfWidth`（全角 ASCII/空格 → 半角，`core/vars.go:158-165`），汉字取拼音**首读音**直接拼接（无分隔符），非汉字原样保留。与 `pinyinRule`（只转 stem）配合，扩展名永远不转。

## convert.go

| 函数 | 位置 | 说明 |
|---|---|---|
| `ToTraditional` / `ToSimplified` | `core/convert.go:28-42` | OpenCC（`longbridgeapp/opencc`）；`ccInit()`（`:19`）惰性初始化词典；失败返回 error 由 `ccRule` 保持原名 |
| `ToRomaji` | `core/convert.go:113` | 内置假名表 `kanaTable`（`:47-111`）逐 rune 最长匹配（`kanaMatch` `:147`），处理拗音/促音/长音（`lastVowel` `:162`） |

## 源码锚点

- `core/vars.go:18`（timeFormat）、`:42`（randToken）、`:60`（ExpandVars）、`:66-124`（变量分支）、`:133`（pinyinArgs）、`:138`（ToPinyin）、`:154`（toHalfWidth）
- `core/convert.go:12`（OpenCC 变量）、`:19`（ccInit）、`:28`（ToTraditional）、`:36`（ToSimplified）、`:47`（kanaTable）、`:113`（ToRomaji）
- 对应测试：`core/punct_test.go`、`core/pipeline_test.go`（变量展开断言）
