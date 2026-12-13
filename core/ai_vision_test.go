package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// countingAI 起一个 OpenAI 兼容接口，记录请求数与最后一次请求体。
func countingAI(t *testing.T) (*httptest.Server, *int32, *[]byte) {
	t.Helper()
	var hits int32
	var last []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		buf, _ := io.ReadAll(r.Body)
		last = buf
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": "模型给的名字"}}},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, &hits, &last
}

func setupAICacheTest(t *testing.T, srv *httptest.Server) {
	t.Helper()
	ClearAICache()
	SetAIConfig("", "", "")
	SetAIVision(false)
	t.Cleanup(func() {
		ClearAICache()
		SetAIConfig("", "", "")
		SetAIVision(false)
	})
	t.Setenv("NCREAMER_AI_BASE", srv.URL+"/v1")
	t.Setenv("NCREAMER_AI_KEY", "k")
	t.Setenv("NCREAMER_AI_MODEL", "m")
	t.Setenv("NCREAMER_AI_TIMEOUT", "10")
}

// 同一批文件、同样的上游问题，第二次预览（只改下游步骤）不该再问一遍模型。
func TestAICacheSkipsSecondPreview(t *testing.T) {
	srv, hits, _ := countingAI(t)
	setupAICacheTest(t, srv)

	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.mp3", "b.mp3", "c.mp3"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("内容 "+n), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}

	aiOnly := []Rule{templateRule("<AI:起名><.EXT>")}
	if _, errs := RunPipelineProgressCtx(context.Background(), aiOnly, files, nil); len(errs) > 0 {
		t.Fatalf("第一次跑就出错了: %v", errs)
	}
	if got := atomic.LoadInt32(hits); got != int32(len(files)) {
		t.Fatalf("第一次应发 %d 次请求,实际 %d", len(files), got)
	}

	// 第二次：AI 那一步完全一样，只在后面追加一个不碰模型的步骤。
	withSeq := []Rule{templateRule("<AI:起名>"), seqRule{id: nextSeqRuleID(), start: 1, width: 2, step: 1, upper: true, group: "none"}, sanitizeRule{}}
	plan, errs := RunPipelineProgressCtx(context.Background(), withSeq, files, nil)
	if len(errs) > 0 {
		t.Fatalf("第二次出错: %v", errs)
	}
	if got := atomic.LoadInt32(hits); got != int32(len(files)) {
		t.Fatalf("缓存命中时不该再发请求,累计 %d 次(应为 %d)", got, len(files))
	}
	for _, op := range plan {
		if !strings.HasPrefix(op.NewName, "模型给的名字") {
			t.Fatalf("缓存回填的名字不对: %q", op.NewName)
		}
	}
	if n := AICallCountUncached(withSeq, files); n != 0 {
		t.Fatalf("全部命中时应估 0 次未缓存请求,实际 %d", n)
	}
	if n := AICallCount(withSeq, files); n != len(files) {
		t.Fatalf("总请求数仍是 %d,实际 %d", len(files), n)
	}
}

// 文件内容变了（mtime 变）或调用 ClearAICache 之后必须重新问。
func TestAICacheInvalidatesOnFileChangeAndClear(t *testing.T) {
	srv, hits, _ := countingAI(t)
	setupAICacheTest(t, srv)

	p := filepath.Join(t.TempDir(), "a.mp3")
	if err := os.WriteFile(p, []byte("旧内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules := []Rule{templateRule("<AI:起名><.EXT>")}
	RunPipelineProgressCtx(context.Background(), rules, []string{p}, nil)
	if got := atomic.LoadInt32(hits); got != 1 {
		t.Fatalf("第一次应 1 次,实际 %d", got)
	}

	// 内容 + mtime 变了。
	if err := os.WriteFile(p, []byte("新内容，比原来长一些"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := mustStat(t, p)
	os.Chtimes(p, future.AddDate(0, 0, 1), future.AddDate(0, 0, 1))
	RunPipelineProgressCtx(context.Background(), rules, []string{p}, nil)
	if got := atomic.LoadInt32(hits); got != 2 {
		t.Fatalf("文件变了应重新请求,累计 %d 次", got)
	}

	// 文件没变，但用户点了「强制重算」。
	ClearAICache()
	RunPipelineProgressCtx(context.Background(), rules, []string{p}, nil)
	if got := atomic.LoadInt32(hits); got != 3 {
		t.Fatalf("清空缓存后应重新请求,累计 %d 次", got)
	}
}

// 失败不能被缓存:服务器抖一下之后同一个文件应该能重试。
func TestAICacheDoesNotStoreErrors(t *testing.T) {
	var hits int32
	var fail int32 = 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if atomic.LoadInt32(&fail) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": "好的"}}},
		})
	}))
	t.Cleanup(srv.Close)
	setupAICacheTest(t, srv)

	p := filepath.Join(t.TempDir(), "a.mp3")
	os.WriteFile(p, []byte("内容"), 0o644)
	rules := []Rule{templateRule("<AI:起名><.EXT>")}
	RunPipelineProgressCtx(context.Background(), rules, []string{p}, nil)
	atomic.StoreInt32(&fail, 0)
	plan, errs := RunPipelineProgressCtx(context.Background(), rules, []string{p}, nil)
	if len(errs) > 0 {
		t.Fatalf("第二次应该成功: %v", errs)
	}
	if plan[0].NewName != "好的.mp3" {
		t.Fatalf("got %q", plan[0].NewName)
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("失败不应被缓存,实际请求 %d 次", got)
	}
}

func TestAICacheEvictsOldest(t *testing.T) {
	ClearAICache()
	t.Cleanup(ClearAICache)
	for i := 0; i < aiCacheLimit+10; i++ {
		aiCachePut("k"+string(rune('a'+i%26))+string(rune(i)), "v")
	}
	if n := AICacheSize(); n > aiCacheLimit {
		t.Fatalf("缓存应被截到 %d 条,实际 %d", aiCacheLimit, n)
	}
}

func mustStat(t *testing.T, p string) time.Time {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime()
}

// ---- 视觉输入 ----

func writeTestImage(t *testing.T, name string, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 128, 255})
		}
	}
	p := filepath.Join(t.TempDir(), name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if strings.HasSuffix(name, ".png") {
		err = png.Encode(f, img)
	} else {
		err = jpeg.Encode(f, img, &jpeg.Options{Quality: 95})
	}
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAIVisionSendsImageAndDownscales(t *testing.T) {
	srv, _, last := countingAI(t)
	setupAICacheTest(t, srv)
	SetAIVision(true)

	p := writeTestImage(t, "big.jpg", 4000, 2000)
	if _, err := aiGenerateCtx(context.Background(), p, "起名"); err != nil {
		t.Fatal(err)
	}
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(*last, &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Messages) != 2 {
		t.Fatalf("应有 system + user 两条消息,实际 %d", len(req.Messages))
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if err := json.Unmarshal(req.Messages[1].Content, &parts); err != nil {
		t.Fatalf("开启视觉时 user.content 应是分段数组: %v", err)
	}
	var found bool
	for _, part := range parts {
		if part.Type == "image_url" {
			found = true
			if !strings.HasPrefix(part.ImageURL.URL, "data:image/jpeg;base64,") {
				t.Fatalf("image_url 应是 JPEG data URL, got %.40s", part.ImageURL.URL)
			}
			raw := strings.TrimPrefix(part.ImageURL.URL, "data:image/jpeg;base64,")
			if len(raw)*3/4 > aiVisionMaxBytes {
				t.Fatalf("单图体积超过上限: %d 字节", len(raw)*3/4)
			}
		}
	}
	if !found {
		t.Fatal("开启视觉时请求体里应有 image_url 分段")
	}
}

// 长边超过 1024 的图必须等比缩到 1024，短边按比例保留。
func TestAIVisionScalesToMaxEdge(t *testing.T) {
	ClearAICache()
	SetAIVision(true)
	t.Cleanup(func() { SetAIVision(false) })

	for _, tc := range []struct{ w, h int }{{3000, 1000}, {1000, 3000}, {2048, 2048}} {
		p := writeTestImage(t, fmt.Sprintf("wide-%dx%d.png", tc.w, tc.h), tc.w, tc.h)
		url, ok := aiVisionDataURL(p)
		if !ok {
			t.Fatalf("%dx%d: 应能编码出 data URL", tc.w, tc.h)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/jpeg;base64,"))
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > aiVisionMaxBytes {
			t.Fatalf("%dx%d: 编码后 %d 字节,超过上限 %d", tc.w, tc.h, len(raw), aiVisionMaxBytes)
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		b := img.Bounds()
		if b.Dx() > aiVisionMaxEdge || b.Dy() > aiVisionMaxEdge {
			t.Fatalf("%dx%d: 缩放后 %dx%d,长边超过 %d", tc.w, tc.h, b.Dx(), b.Dy(), aiVisionMaxEdge)
		}
		if b.Dx() != b.Dy() && (tc.w == tc.h) {
			t.Fatalf("%dx%d: 等比缩放破坏了长宽比", tc.w, tc.h)
		}
	}
}

func TestAIVisionOffKeepsPlainTextContent(t *testing.T) {
	srv, _, last := countingAI(t)
	setupAICacheTest(t, srv)
	SetAIVision(false)

	p := writeTestImage(t, "small.jpg", 64, 64)
	if _, err := aiGenerateCtx(context.Background(), p, "起名"); err != nil {
		t.Fatal(err)
	}
	var req struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(*last, &req); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := json.Unmarshal(req.Messages[1].Content, &s); err != nil {
		t.Fatalf("关闭视觉时 user.content 应是纯字符串: %v", err)
	}
	if !strings.Contains(s, "文件名：") {
		t.Fatalf("纯文本内容应包含文件名, got %q", s)
	}
}

// 解不开的图片静默降级成纯文本，不能让整批失败。
func TestAIVisionDecodeFailureFallsBack(t *testing.T) {
	srv, _, last := countingAI(t)
	setupAICacheTest(t, srv)
	SetAIVision(true)

	p := filepath.Join(t.TempDir(), "broken.jpg")
	os.WriteFile(p, []byte("not an image"), 0o644)
	if _, err := aiGenerateCtx(context.Background(), p, "起名"); err != nil {
		t.Fatalf("解码失败应降级而不是报错: %v", err)
	}
	var req struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(*last, &req); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := json.Unmarshal(req.Messages[1].Content, &s); err != nil {
		t.Fatalf("降级后 user.content 应是纯字符串: %v", err)
	}
}

// 透明 PNG 编成 JPEG 之后不能变成黑底。
//
// JPEG 没有 alpha 通道。直接 draw.Src 缩放到 RGBA 再编码时,透明像素
// 的 RGB 是 0(全透明黑),编出来就是"黑底白字"——一张白底 logo 会
// 以完全不同的样子发给模型,而模型看的是像素,不是文件名。
func TestAIVisionTransparentPNGStaysWhite(t *testing.T) {
	ClearAICache()
	SetAIVision(true)
	t.Cleanup(func() { SetAIVision(false) })

	// 左上 3/4 透明,右下 1/4 不透明红:既验透明区变白,也验实体区还在。
	const w, h = 64, 64
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 && y < h/2 {
				img.Set(x, y, color.RGBA{0, 0, 0, 0}) // 全透明
				continue
			}
			img.Set(x, y, color.RGBA{220, 30, 30, 255})
		}
	}
	p := filepath.Join(t.TempDir(), "logo.png")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	url, ok := aiVisionDataURL(p)
	if !ok {
		t.Fatal("透明 PNG 应当能编出 data URL")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/jpeg;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	// 透明区中心应当接近纯白。留一点余量给 JPEG 压缩与缩放采样。
	r, g, b, _ := out.At(4, 4).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("透明区域编成了 (R,G,B)=(%d,%d,%d),应接近纯白", r>>8, g>>8, b>>8)
	}
	// 实体区必须还是红的:铺白底不能把整张图洗白。
	r, g, b, _ = out.At(w-8, h-8).RGBA()
	if r>>8 < 150 || g>>8 > 120 || b>>8 > 120 {
		t.Fatalf("不透明区域变成了 (%d,%d,%d),应仍是红色", r>>8, g>>8, b>>8)
	}
}
