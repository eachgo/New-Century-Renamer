package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// <AI:指示> variables: send the filename plus a content snippet to an
// OpenAI-compatible chat endpoint and get back a filename-safe fragment.
// Config via env: NCREAMER_AI_BASE / NCREAMER_AI_KEY / NCREAMER_AI_MODEL.
// Without a key, AI variables fail soft (placeholder stays, error shown).

// settings can override the environment (SetAIConfig), so the GUI's
// settings dialog works without requiring env vars.
//
// These are read by every AI worker goroutine (a batch runs several at once)
// and written by the settings dialog, so they live behind one lock.
var (
	aiCfgMu                                        sync.RWMutex
	aiOverrideBase, aiOverrideKey, aiOverrideModel string
	aiTimeoutOverride                              int
	aiConcurrencyOverride                          int
	aiPromptOverride                               string
)

// SetAIConfig overrides the NCREAMER_AI_* environment variables. Empty
// fields fall back to the environment.
func SetAIConfig(base, key, model string) {
	aiCfgMu.Lock()
	defer aiCfgMu.Unlock()
	aiOverrideBase, aiOverrideKey, aiOverrideModel = base, key, model
}

// DefaultAIBase / DefaultAIModel 是"哪儿都没配"时真正会连的地方。
//
// 导出是因为设置面板要把它们写进输入框的提示里。以前面板的占位符写着
// DeepSeek 的地址和模型名,程序兜底却是 OpenAI 与 gpt-4o-mini——用户照
// 提示理解"留空就是用 DeepSeek",点下去连的是另一家。提示必须和实际
// 行为同源,就像 DefaultAITimeoutSeconds 那样。
const (
	DefaultAIBase  = "https://api.openai.com/v1"
	DefaultAIModel = "gpt-4o-mini"
)

func aiConfig() (base, key, model string, ok bool) {
	aiCfgMu.RLock()
	base, key, model = aiOverrideBase, aiOverrideKey, aiOverrideModel
	aiCfgMu.RUnlock()
	if base == "" {
		base = os.Getenv("NCREAMER_AI_BASE")
	}
	if key == "" {
		key = os.Getenv("NCREAMER_AI_KEY")
	}
	if model == "" {
		model = os.Getenv("NCREAMER_AI_MODEL")
	}
	if base == "" {
		base = DefaultAIBase
	}
	if model == "" {
		model = DefaultAIModel
	}
	// 本地回环地址不需要 Key:Ollama / llama.cpp / vLLM 这类推理服务
	// 默认就不校验鉴权,要求用户随便编一个 key 才能用,只会把人挡在
	// 门外。远程地址仍然必须有 key。
	return base, key, model, key != "" || isLocalAIBase(base)
}

// isLocalAIBase reports whether base points at this machine. Only the
// loopback names are accepted: "local" for the user means "my own model",
// and a LAN address may well sit behind an authenticating proxy.
func isLocalAIBase(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// aiTimeout is how long to wait for one model reply. Local 7B~9B models can
// take minutes when the snippet is a long PDF, so the default is deliberately
// generous. Override with NCREAMER_AI_TIMEOUT (seconds) or SetAITimeout.
// DefaultAITimeoutSeconds 是"等待秒数"留空时真正生效的值。导出是因为
// 设置面板要把它写进输入框的提示里——面板说 300、程序跑 180 这种事,
// 比不写提示更糟。
const DefaultAITimeoutSeconds = 300

const defaultAITimeout = DefaultAITimeoutSeconds * time.Second

// SetAITimeout lets the GUI override the wait time without env vars.
// Zero or negative restores the default/env behavior.
func SetAITimeout(seconds int) {
	aiCfgMu.Lock()
	defer aiCfgMu.Unlock()
	if seconds > 0 {
		aiTimeoutOverride = seconds
	} else {
		aiTimeoutOverride = 0
	}
}

func aiTimeout() time.Duration {
	aiCfgMu.RLock()
	override := aiTimeoutOverride
	aiCfgMu.RUnlock()
	if override > 0 {
		return time.Duration(override) * time.Second
	}
	if s := os.Getenv("NCREAMER_AI_TIMEOUT"); s != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return defaultAITimeout
}

// aiHTTPClient is deliberately simple: one overall timeout, set by the user
// (等待秒数). We do not split it into dial/TLS/header stages — a local model
// can legitimately take the whole budget before it answers, and adding a
// shorter "gateway" cutoff only risks killing slow-but-alive models. Rejection
// errors (503/429/token exhausted/auth) are handled by failing fast in the
// pipeline (see isFatalAIError), not by a shorter timeout here.
func aiHTTPClient() *http.Client {
	return &http.Client{Timeout: aiTimeout()}
}

// describeAIError turns the opaque transport errors into something a user can
// act on: a header/overall timeout reads as "网关无响应/超时" rather than a
// bare "context deadline exceeded".
func describeAIError(err error) error {
	if err == nil {
		return nil
	}
	// 取消不是错误:它是用户按了「停止」。写成"接口超时"会让人以为
	// 网络坏了,下次反而不敢再点预览。
	if errors.Is(err, context.Canceled) {
		return errAICanceled
	}
	var nerr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &nerr) && nerr.Timeout()) {
		return fmt.Errorf("AI 接口超时（服务器无响应）：%w", err)
	}
	return err
}

// isFatalAIError reports whether an AI error means the request should stop the
// whole task at once — a rejection from the server (gateway 5xx, 429 rate limit,
// 401/403 auth, "token/quota exhausted", or a transport failure/timeout) — as
// opposed to a per-file problem (empty answer, bad content) that only affects
// that one file. Fatal errors trip a batch-wide circuit breaker so a dead or
// rejecting server ends the task immediately instead of once per file.
func isFatalAIError(err error) bool {
	if err == nil {
		return false
	}
	var nerr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &nerr) && nerr.Timeout()) {
		return true
	}
	var uerr *url.Error
	if errors.As(err, &uerr) {
		return true // transport-level failure: refused, reset, DNS, TLS, EOF…
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	// Timeout phrasing (covers errors not wrapping context.DeadlineExceeded).
	if strings.Contains(msg, "超时") || strings.Contains(low, "deadline exceeded") ||
		strings.Contains(low, "timed out") || strings.Contains(low, "timeout awaiting") {
		return true
	}
	// Rejection-class HTTP statuses: gateway/server errors (5xx), rate limit
	// (429), and auth (401/403). Any of these means waiting on the other files
	// is pointless — stop the task now.
	for _, code := range []string{" 500", " 502", " 503", " 504", " 429", " 401", " 403"} {
		// Both colons: the message is Chinese prose now ("AI 接口 502：…"),
		// and a full-width colon must not silently disable the breaker.
		if strings.Contains(msg, code+":") || strings.Contains(msg, code+"：") {
			return true
		}
	}
	// Quota / token-exhausted wording that some servers return as 200-with-error
	// or as a 4xx we don't otherwise recognise.
	for _, kw := range []string{"quota", "insufficient", "token", "余额", "额度", "欠费", "未授权", "unauthorized"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// SetAIConcurrency lets the GUI pick how many model requests run in parallel
// without env vars. 0 restores env/default behavior. Cloud APIs rate-limit
// aggressively, so callers often want 1; a local model may be fastest at 1~2
// because it serializes generation anyway.
func SetAIConcurrency(n int) {
	aiCfgMu.Lock()
	defer aiCfgMu.Unlock()
	if n > 0 {
		aiConcurrencyOverride = n
	} else {
		aiConcurrencyOverride = 0
	}
}

// aiConcurrencySetting is the GUI override; 0 means "not set".
func aiConcurrencySetting() int {
	aiCfgMu.RLock()
	defer aiCfgMu.RUnlock()
	return aiConcurrencyOverride
}

// defaultAIPrompt is the built-in instruction used when the user has not saved
// their own. The GUI settings dialog can persist a replacement.
const defaultAIPrompt = "根据文件内容起一个简短的名字"

// SetDefaultAIPrompt saves the user's preferred prompt for new "AI 按内容命名"
// steps. Empty restores the built-in default.
func SetDefaultAIPrompt(s string) {
	aiCfgMu.Lock()
	defer aiCfgMu.Unlock()
	aiPromptOverride = strings.TrimSpace(s)
}

// DefaultAIPrompt returns the instruction a fresh "AI 按内容命名" step should
// carry: the user's saved prompt, or the built-in default.
func DefaultAIPrompt() string {
	if p := savedAIPrompt(); p != "" {
		return p
	}
	return defaultAIPrompt
}

func savedAIPrompt() string {
	aiCfgMu.RLock()
	defer aiCfgMu.RUnlock()
	return strings.TrimSpace(aiPromptOverride)
}

// aiSystemPrompt builds the system message. The core contract (only output the
// name fragment, no quotes/explanation/extension/newlines) is always kept; when
// the user has saved a custom instruction it is appended as their preference so
// the model still gets the hard constraints it must not break.
func aiSystemPrompt() string {
	base := "你是文件更名助手。根据用户给出的文件名、类型、内容片段和指示，只输出一个适合用作文件名的简短文本片段（不要引号、不要解释、不要文件扩展名、不要换行，保留关键信息，可用中文）。"
	if p := savedAIPrompt(); p != "" {
		base += "用户另有要求，须优先遵守：" + p
	}
	return base
}

// AIConfigured reports whether an API key is available, so the UI can say
// "go configure it" before the user runs a batch that would fail on every
// file. Without this the first sign of a missing key is a whole list of red
// rows after a click that looked like it should work.
func AIConfigured() bool {
	_, _, _, ok := aiConfig()
	return ok
}

// errAICanceled 是"用户点了停止"在管道里的样子。它必须和真正的失败分开:
// 取消是用户自己的决定,不该在结果里写成"AI 接口出错",也不该触发
// 熔断(否则停一次之后整批都被标成服务器挂了)。
var errAICanceled = errors.New("已取消")

// IsAICanceled reports whether err means "the user pressed stop" rather than
// "the endpoint failed". The GUI needs the difference: a stopped batch is not
// a broken batch, and painting those rows red sends the user to check a
// network that was fine all along.
func IsAICanceled(err error) bool {
	return errors.Is(err, errAICanceled) || errors.Is(err, context.Canceled)
}

func aiGenerate(path, instruction string) (string, error) {
	return aiGenerateCtx(context.Background(), path, instruction)
}

// aiGenerateCtx 是 aiGenerate 的带 context 版本:用户点「停止」时,
// 正在等的那几个请求要立刻放手,而不是等满 等待秒数(默认 300 秒)。
//
// 客户端超时仍然保留:它管的是"服务器不回",context 管的是"用户不等了"。
func aiGenerateCtx(ctx context.Context, path, instruction string) (string, error) {
	base, key, model, ok := aiConfig()
	if !ok {
		return "", fmt.Errorf("未设置 NCREAMER_AI_KEY")
	}
	// 缓存按“文件当时的样子”索引:路径、大小、修改时间、指令、接口、
	// 模型、系统提示词、是否带图。任何一个变了就是另一个问题,不能
	// 拿旧答案充数。
	key2 := aiCacheKey(path, instruction, base, model, aiSystemPrompt(), aiVisionEnabled())
	if v, ok := aiCacheGet(key2); ok {
		return v, nil
	}
	snippet := contentSnippet(path)
	user := fmt.Sprintf("文件名：%s\n文件类型：%s\n%s\n文件内容片段：\n%s",
		filepath.Base(path), strings.TrimPrefix(filepath.Ext(path), "."), instruction, snippet)
	msgs := []map[string]any{
		{"role": "system", "content": aiSystemPrompt()},
	}
	if dataURL, ok := aiVisionDataURL(path); ok {
		// OpenAI 多模态格式:user 的 content 变成一段文本 + 一张图。
		// 服务端不支持时它自己会报 400,这里不做能力探测。
		msgs = append(msgs, map[string]any{
			"role": "user",
			"content": []map[string]any{
				{"type": "text", "text": user},
				{"type": "image_url", "image_url": map[string]string{"url": dataURL}},
			},
		})
	} else {
		msgs = append(msgs, map[string]any{"role": "user", "content": user})
	}
	body, _ := json.Marshal(map[string]any{
		"model":       model,
		"temperature": 0,
		"messages":    msgs,
	})
	url := strings.TrimRight(base, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	// 空 key 不发 Authorization:部分本地推理服务看到 "Bearer " 会直接
	// 401,而它们本来就不需要鉴权。
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := aiHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", describeAIError(err)
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("AI 接口 %d：%s", resp.StatusCode, truncate(string(rb), 200))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("AI 返回空")
	}
	s := strings.TrimSpace(out.Choices[0].Message.Content)
	s = stripAIThinking(s)
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\"", "")
	s = sanitizeFragment(s)
	if s == "" {
		// An empty answer must be an error, not an empty fragment: silently
		// returning "" would let the template collapse to just its extension
		// (e.g. "<AI:…><.EXT>" -> ".md"), renaming the file to a bare ".md".
		return "", fmt.Errorf("AI 返回空内容")
	}
	// 只缓存成功结果。错误和取消都不缓存:服务器抖一下之后同一个文件
	// 应该能重试,不能因为一次 502 就永久坏着。
	aiCachePut(key2, s)
	return s, nil
}

// aiThinkingRe matches a reasoning block emitted by thinking models
// (DeepSeek-R1, QwQ and friends): `<think>…</think>` before the actual answer.
// Left in place it becomes part of the filename — the model's deliberation,
// spaces and all, sanitized into a fragment.
var aiThinkingRe = regexp.MustCompile(`(?is)<think\b[^>]*>.*?</think\s*>`)

// aiThinkingOpenRe matches a `<think>` whose closing tag never arrived (the
// reply was cut off by max_tokens or a dropped stream). Everything after it
// is deliberation, not an answer.
var aiThinkingOpenRe = regexp.MustCompile(`(?is)<think\b[^>]*>.*$`)

// stripAIThinking removes the model's reasoning block, keeping only the answer.
func stripAIThinking(s string) string {
	s = aiThinkingRe.ReplaceAllString(s, "")
	s = aiThinkingOpenRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

// contentSnippet reads a text-ish prefix of the file for the model.
// Beyond plain text we read what the file has that is legible without OCR:
// PDF text layer, EPUB content documents, archive listings, image EXIF, and
// container metadata (title/artist/album). Reading the content instead of
// guessing from the name is the whole point of handing this to a small
// local model.
func contentSnippet(path string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	var texty = map[string]bool{
		"txt": true, "md": true, "log": true, "csv": true, "json": true,
		"srt": true, "ass": true, "vtt": true, "html": true, "htm": true, "xml": true,
	}
	var parts []string

	if texty[ext] {
		if s := readPrefix(path, 6000); s != "" {
			parts = append(parts, s)
		}
	} else {
		switch ext {
		case "pdf":
			parts = append(parts, pdfTextLayer(path))
		case "epub":
			parts = append(parts, epubText(path))
		case "zip", "cbz", "jar", "apk", "docx", "xlsx", "pptx":
			parts = append(parts, zipListing(path))
		case "mkv", "webm", "mka", "mks":
			parts = append(parts, mkvSummary(path))
		case "tar", "gz", "tgz", "bz2", "xz", "7z", "rar":
			parts = append(parts, "（压缩包，无法解出目录：仅凭文件名和大小推断）")
		case "jpg", "jpeg", "tif", "tiff", "webp", "heic", "png":
			parts = append(parts, exifSummary(path))
		}
	}

	// A folder NFO sidecar often carries the real title when the container
	// doesn't (numbered mkv rips). Add it before container metadata so the
	// model sees both.
	parts = addNFOSnippet(filepath.Dir(path), parts)

	// Container metadata is useful on its own and cheap to add.
	if m := ExtractMeta(path); len(m) > 0 {
		var kv []string
		for _, k := range []string{"title", "artist", "album", "author", "creator", "date", "publisher"} {
			if v, ok := m[k]; ok && v != "" {
				kv = append(kv, k+": "+v)
			}
		}
		if len(kv) > 0 {
			parts = append(parts, "元数据："+strings.Join(kv, "; "))
		}
	}

	joined := strings.TrimSpace(strings.Join(parts, "\n"))
	if joined == "" {
		// Nothing readable: say so, so the model leans on the name and type.
		return fmt.Sprintf("（无可用文本，文件大小 %s）", humanSize(path))
	}
	return truncate(joined, 6000)
}

func readPrefix(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, n)
	m, _ := io.ReadFull(f, b)
	if m <= 0 {
		return ""
	}
	return string(b[:m])
}

func humanSize(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return "未知"
	}
	n := float64(st.Size())
	units := []string{"B", "KB", "MB", "GB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s", n, units[i])
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}

func sanitizeFragment(s string) string {
	var b strings.Builder
	for _, r := range s {
		if fw, ok := reserved[r]; ok {
			b.WriteRune(fw)
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	return truncate(out, 80)
}

func truncate(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n])
}

// mkvSummary gives the model something to reason about for a video container
// whose actual content (pixels) it can't see. Matroska often already stores a
// descriptive title like "Blade.Runner.2049.2017.1080p.BluRay" — that plus
// whatever metadata ExtractMeta pulled is enough to name by.
func mkvSummary(path string) string {
	m := mkvMeta(path)
	var parts []string
	if v := m["title"]; v != "" {
		parts = append(parts, "Matroska 标题："+v)
	}
	if v := m["muxer"]; v != "" {
		parts = append(parts, "封装工具："+v)
	}
	if len(parts) == 0 {
		return "（视频容器，无内嵌标题：仅凭文件名推断）"
	}
	return strings.Join(parts, "; ")
}
