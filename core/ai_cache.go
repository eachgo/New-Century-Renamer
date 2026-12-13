package core

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // 注册 PNG 解码器:aiVisionDataURL 会解码 .png
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // 注册 webp 解码器
)

// AI 结果缓存。
//
// 为什么要它:预览一次、改个下游步骤(序号、清洗)、再预览,是最常见的
// 操作顺序。没有缓存时每改一步就把同一批文件重新问一遍模型——本地模型
// 每问一次十几秒,云端每问一次要钱。而这两次问的是完全一样的问题。
//
// 只在进程内、只在会话内:文件改了、模型换了、提示词换了,key 就不同。
// 不落盘:模型回复是"按当时的内容起的名字",隔一天拿旧答案套新内容
// 比重新问一次更糟。
const aiCacheLimit = 2048

type aiCacheEntry struct {
	key, val string
}

var (
	aiCacheMu   sync.Mutex
	aiCacheMap  = map[string]string{}
	aiCacheFIFO []aiCacheEntry // 简单 FIFO:命中不回移,但淘汰成本固定
)

// ClearAICache drops every memoized answer. The GUI's 「强制重算」and tests
// both need it: a cache that cannot be cleared turns "the model is stuck"
// into "the model is ignored".
func ClearAICache() {
	aiCacheMu.Lock()
	aiCacheMap = map[string]string{}
	aiCacheFIFO = nil
	aiCacheMu.Unlock()
}

// AICacheSize reports how many answers are memoized (for the GUI hint and tests).
func AICacheSize() int {
	aiCacheMu.Lock()
	defer aiCacheMu.Unlock()
	return len(aiCacheMap)
}

func aiCacheGet(key string) (string, bool) {
	aiCacheMu.Lock()
	defer aiCacheMu.Unlock()
	v, ok := aiCacheMap[key]
	return v, ok
}

func aiCachePut(key, val string) {
	aiCacheMu.Lock()
	defer aiCacheMu.Unlock()
	if _, exists := aiCacheMap[key]; exists {
		aiCacheMap[key] = val
		return
	}
	aiCacheMap[key] = val
	aiCacheFIFO = append(aiCacheFIFO, aiCacheEntry{key: key, val: val})
	for len(aiCacheMap) > aiCacheLimit && len(aiCacheFIFO) > 0 {
		old := aiCacheFIFO[0]
		aiCacheFIFO = aiCacheFIFO[1:]
		// 只有当它还是当初写进去的那条时才删:同一个 key 后来被覆盖过,
		// 用旧条目把新值删掉等于自己把缓存打穿。
		if cur, ok := aiCacheMap[old.key]; ok && cur == old.val {
			delete(aiCacheMap, old.key)
		}
	}
}

// aiCacheKey is the identity of one model question: the file's current size
// and mtime stand in for its content (reading a 4 GB video to hash it would
// cost more than the request), plus everything that changes the answer.
func aiCacheKey(path, instruction, base, model, system string, vision bool) string {
	st, err := os.Stat(path)
	size, mtime := int64(-1), int64(0)
	if err == nil {
		size, mtime = st.Size(), st.ModTime().UnixNano()
	}
	abs, aerr := filepath.Abs(path)
	if aerr != nil {
		abs = path
	}
	return strings.Join([]string{
		abs,
		fmt.Sprint(size),
		fmt.Sprint(mtime),
		instruction,
		base,
		model,
		system,
		fmt.Sprint(vision),
	}, "\x00")
}

// ---- 可选视觉输入 ----

var (
	aiVisionMu      sync.RWMutex
	aiVisionOn      bool
	aiVisionChecked bool
)

// SetAIVision turns on sending the image itself to the model, for endpoints
// whose model can see. Off by default: a text-only model answers 400 on an
// image part, and a vision model is slower and costs more per call.
func SetAIVision(enabled bool) {
	aiVisionMu.Lock()
	aiVisionOn = enabled
	aiVisionChecked = true
	aiVisionMu.Unlock()
}

// AIVision reports whether images should be sent along. The environment can
// turn it on without the GUI (NCREAMER_AI_VISION=1); the GUI's saved setting
// wins once it has been applied.
func AIVision() bool {
	aiVisionMu.RLock()
	on, checked := aiVisionOn, aiVisionChecked
	aiVisionMu.RUnlock()
	if checked {
		return on
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("NCREAMER_AI_VISION"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func aiVisionEnabled() bool { return AIVision() }

// 单张图的上限。OpenAI 对 data URL 有大小限制,而且一次 500 张图的批量
// 里,每张多 1 MB 就是 500 MB 的上传量。
const (
	aiVisionMaxEdge  = 1024
	aiVisionMaxBytes = 200 << 10
)

// aiVisionDataURL renders path as a JPEG data URL no larger than
// aiVisionMaxEdge on its long side. Returns ok=false for anything it cannot
// decode (HEIC, CMYK JPEG, a text file): the caller then falls back to the
// text-only request instead of failing the whole batch.
func aiVisionDataURL(path string) (string, bool) {
	if !aiVisionEnabled() {
		return "", false
	}
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case "jpg", "jpeg", "png", "webp":
	default:
		return "", false
	}
	src, err := decodeImage(path)
	if err != nil {
		return "", false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return "", false
	}
	if w > aiVisionMaxEdge || h > aiVisionMaxEdge {
		if w >= h {
			h = h * aiVisionMaxEdge / w
			w = aiVisionMaxEdge
		} else {
			w = w * aiVisionMaxEdge / h
			h = aiVisionMaxEdge
		}
		if w < 1 {
			w = 1
		}
		if h < 1 {
			h = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// 先铺白底再叠图:JPEG 没有 alpha 通道,透明像素编出来就是黑的。
	// 一张白底 logo 的 PNG 会变成"黑底白字"发给模型,那和原图不是一回事。
	// draw.Over 把半透明边缘也混到白底上,而不是留下预乘后的黑边。
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	// 质量从 80 开始降:JPEG 体积对质量很敏感,降到 40 还超标才认输。
	for _, q := range []int{80, 70, 60, 50, 40} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: q}); err != nil {
			return "", false
		}
		if buf.Len() <= aiVisionMaxBytes {
			return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), true
		}
	}
	return "", false
}

// decodeImage is a variable so a test can prove the silent-degradation path
// without shipping a corrupt image per format.
var decodeImage = func(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}
