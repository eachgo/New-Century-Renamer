package main

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 含 AI 步骤时,所有隐式预览入口都绝对不能联网。
//
// 排序、拖动重排、删一行、加文件都会触发 preview()。只要这些路径里
// 有一条走了同步预览(主线程),排序一下就会卡住几十秒;更糟的是用户
// 以为自己在整理列表,模型已经在后台按内容改名了。
func TestImplicitPreviewPathsNeverHitTheModel(t *testing.T) {
	a, hits := aiBudgetApp(t, "a.mp3", "b.mp3")
	atomic.StoreInt32(hits, 0)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()

	check := func(what string) {
		t.Helper()
		if got := atomic.LoadInt32(hits); got != 0 {
			t.Fatalf("%s 触发了 %d 次远端请求:隐式预览绝不能联网", what, got)
		}
	}
	wantsPreviewHint := func(what string) {
		t.Helper()
		if !strings.Contains(a.status, "点「预览」") {
			t.Fatalf("%s 之后底栏没说清要手动预览,status=%q", what, a.status)
		}
	}

	a.pendingSort = true
	tt.Frame()
	check("排序")
	wantsPreviewHint("排序")

	a.pendingMove = &[2]int{0, 1}
	tt.Frame()
	check("拖动重排")
	wantsPreviewHint("拖动重排")

	a.removeFile(0)
	tt.Frame()
	check("删掉一行")
	wantsPreviewHint("删掉一行")

	dir := t.TempDir()
	added := filepath.Join(dir, "c.mp3")
	writeTestFile(t, added, "x")
	a.addPaths([]string{added})
	tt.Frame()
	check("拖入新文件")
	// 加文件这条路本来就不会自动预览(AI 步骤除外,连本地都不算)。
	// 它必须留下的信号是"计划过期",并在窗口里说清下一步还是「预览」。
	if !a.planStale() {
		t.Fatal("加了文件之后旧计划没有被判成过期:执行按钮可能带着旧下标亮着")
	}
	if !tt.HasText("文件变了，计划还是旧的") {
		t.Fatalf("窗口里没有提示计划已过期,文本: %v", tt.Texts())
	}

	// 只有显式点「预览」才允许真的发请求。
	before := atomic.LoadInt32(hits)
	a.previewNetwork(false)
	if got := atomic.LoadInt32(hits); got <= before {
		t.Fatalf("显式预览没有联网:请求数仍是 %d", got)
	}
}
