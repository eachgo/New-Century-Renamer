package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 弹窗打开时,左栏底部的淡出渐变不能画在模态遮罩之上。
//
// fadeEdge 走的是窗口级 Overlay,和模态遮罩同一层、排在后面:它渐变到
// 的是"栏底色"(浅色模式下接近白),于是遮罩上被刷出一条刺眼的亮白
// 横条。目录在弹窗期间本来就不能交互,这条提示没有意义——直接不画。
func TestCatalogFadeIsNotPaintedOverModalScrim(t *testing.T) {
	const W, H = 900, 620
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	a.settings.Journal = filepath.Join(t.TempDir(), "j.json")
	a.settings.Theme.Mode = "浅色"
	tt := ui.NewTester(a.view, W, H)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !a.catalogHasMore() {
		t.Fatal("前提不成立:这个尺寸下目录没有溢出,看不到淡出条")
	}

	closed := tt.Image()
	a.helpOpen = true
	tt.Frame()
	tt.Frame()
	open := tt.Image()

	// 遮罩不是一块实色,而是把底下的内容整体压暗(实测约 ×0.60)。
	// 所以判据是"打开后应当比关着时暗到同一比例",而不是"颜色相同":
	// 底下是栏底(232)还是搜索框(255),压暗后的绝对值本来就不同。
	// 唯一会破坏这个比例的就是那条画在遮罩之上的渐变——它把栏底色
	// 又刷回 200+,实机看就是一条刺眼的白横条。
	const maxRatio = 0.68
	darkened := false
	for y := 40; y < H-40; y++ {
		c, o := int(pix(closed, 30, y).R), int(pix(open, 30, y).R)
		if c >= 225 && o <= int(float64(c)*maxRatio) {
			darkened = true
		}
		if o > int(float64(c)*maxRatio)+4 {
			t.Fatalf("弹窗打开时 y=%d 的像素 R=%d,关着弹窗时是 %d:左栏淡出渐变画到了遮罩之上",
				y, o, c)
		}
	}
	if !darkened {
		t.Fatal("前提不成立:遮罩根本没有压暗左栏")
	}
}
