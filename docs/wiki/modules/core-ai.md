# AI 客户端（core/ai.go）

## 职责与边界

把"文件内容片段 + 用户指示"发给任意 OpenAI 兼容接口，拿回一个可当文件名的片段。**不做**：内容采样（`aisource.go`）、批量调度与熔断（`pipeline.go` 的 `prefetchAIProgressCtx`）、模板安全网（`rules.go`）。

## 配置优先级与默认值

```mermaid
flowchart LR
    G["GUI SetAIConfig 覆盖<br/>（gui/settings.go:131 ApplySettings）"] -- 空则回落 --> E["环境变量<br/>NCREAMER_AI_BASE / _KEY / _MODEL"]
    E -- 空则回落 --> D["内置默认<br/>base=api.openai.com/v1<br/>model=gpt-4o-mini<br/>core/ai.go:41-44"]
    K["key 为空 → aiConfig ok=false<br/>→ 报'未设置 NCREAMER_AI_KEY'"]
```

- `aiConfig()`（`core/ai.go:46-68`）：GUI override（`SetAIConfig`，`:31`）→ 环境变量 → 内置默认。GUI 设置里默认**留空**而不是写死 OpenAI——否则 override 一生效，环境变量就彻底失效（`gui/settings.go:96-110` 注释）。
- 超时：`DefaultAITimeoutSeconds = 300`（`core/ai.go:72`），覆盖链为 `SetAITimeout`（`:81`，GUI 设置）> `NCREAMER_AI_TIMEOUT`（秒）> 默认（`aiTimeout` `:89`）。常量导出的理由：设置面板提示必须与实际行为同源。
- 并发：`AIConcurrency()` 在 `core/pipeline.go:270-283`（GUI override > `NCREAMER_AI_CONCURRENCY` > 默认 4）。
- 默认提示词：`defaultAIPrompt`（`core/ai.go:192`，"根据文件内容起一个简短的名字"），`SetDefaultAIPrompt`（`:200`）由 GUI 设置的 `Prompt` 字段覆盖；`aiSystemPrompt`（`:217`）约束模型只返回文件名片段。
- `AIConfigured()`（`core/ai.go:229`）：key 存在与否，GUI 用来决定 AI 步骤是否可用。

## 请求生命周期

`aiGenerateCtx`（`core/ai.go:255-317`）：

```mermaid
sequenceDiagram
    participant P as prefetchAIProgressCtx（每 job 一个 goroutine）
    participant G as aiGenerateCtx
    participant S as contentSnippet
    participant LLM as OpenAI 兼容接口

    P->>G: ctx + 文件路径 + 指令
    G->>G: aiConfig() 无 key → 报错
    G->>S: 读内容片段（≤8000 字节）
    S-->>G: PDF文本层/EPUB正文/zip清单/EXIF/容器元数据…
    G->>LLM: POST {base}/chat/completions<br/>temperature=0，system+user 消息
    Note over G,LLM: NewRequestWithContext：<br/>ctx 管"用户不等了"，client 超时管"服务器不回"
    LLM-->>G: choices[0].message.content
    G->>G: 清理：去换行/引号 → sanitizeFragment → 空则报"AI 返回空内容"
    G-->>P: 片段 | 错误（describeAIError 已中文化）
```

要点：

- **空回答是错误**（`core/ai.go:305-310`）：静默返回 `""` 会让 `<AI:…><.EXT>` 塌缩成裸 `.md`，所以空片段显式报错。
- **错误中文化**：`describeAIError`（`core/ai.go:114`）把超时/连接类错误翻译成可操作中文；`isFatalAIError`（`:136`）判定"服务器确实不在"类错误，供 pipeline 熔断（批量不再对死网关发 N 个注定失败的请求）。
- **取消**：`errAICanceled`（`:237`）+ `IsAICanceled`（`:243`）——GUI 的「停止」按钮靠它把"用户自己停的"和"接口坏了"区分开，整批不标红（`gui/main.go:3590` `stopAI`、`app.aiStopped`）。

## 提示词组装

user 消息格式（`core/ai.go:264-268`）：

```
文件名：<base>
文件类型：<去点的扩展名>
<用户指示>
文件内容片段：
<snippet>
```

片段来源 `contentSnippet`（`core/ai.go:320-373`）详见 [AI 内容采样](core-aisource.md)。读不出文字（扫描件 PDF、加密压缩包）时**老实说"没有可用文本"**，只给文件名和大小——"宁可少给，也不编"。

## 结果清理

`sanitizeFragment`（`core/ai.go:407`）去掉不适合当文件名的字符；`truncate`（`:420`）限长；换行与引号直接剥掉。

## 源码锚点

- `core/ai.go:27`（override 变量）、`:31`（SetAIConfig）、`:41`（默认常量）、`:46`（aiConfig）、`:72`（DefaultAITimeoutSeconds）、`:81`（SetAITimeout）、`:107`（aiHTTPClient）、`:114`（describeAIError）、`:136`（isFatalAIError）、`:182`（SetAIConcurrency）、`:192`（defaultAIPrompt）、`:200`（SetDefaultAIPrompt）、`:217`（aiSystemPrompt）、`:229`（AIConfigured）、`:237`（errAICanceled）、`:247`（aiGenerate）、`:255`（aiGenerateCtx）、`:320`（contentSnippet）、`:375`（readPrefix）、`:389`（humanSize）、`:407`（sanitizeFragment）、`:432`（mkvSummary）
- 对应测试：`core/ai_502_test.go`（熔断）、`core/ai_timeout_test.go`、`core/ai_expand_test.go`、`core/aicount_test.go`（请求数预估）、`gui/ai_stop_test.go`、`gui/ai_budget_test.go`
