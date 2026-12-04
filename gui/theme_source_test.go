package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 外观模式到 mygo.ThemeSource 的映射:深色必须真的告诉后端,否则
// Windows 的 - □ × 还是黑的,压在深色标题栏上就是 1.25:1。
func TestThemeSourceMapsEveryMode(t *testing.T) {
	cases := []struct {
		mode string
		want mygo.ThemeSource
	}{
		{"浅色", mygo.ThemeLight},
		{"深色", mygo.ThemeDark},
		{"跟随系统", mygo.ThemeSystem},
		{"", mygo.ThemeSystem},
	}
	for _, tc := range cases {
		if got := themeSource(tc.mode); got != tc.want {
			t.Errorf("themeSource(%q) = %v,想要 %v", tc.mode, got, tc.want)
		}
	}
}

// headless 的 ui.Tester 没有主循环:根包 Theme.SetSource 会把调用 post
// 到一个永远不会跑的队列上,然后永久阻塞。a.win == nil 时必须直接跳过,
// 三种模式下建帧都要能返回。
func TestHeadlessFrameNeverSyncsWindowTheme(t *testing.T) {
	for _, mode := range []string{"跟随系统", "浅色", "深色"} {
		mode := mode
		done := make(chan struct{})
		go func() {
			defer close(done)
			a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
			a.settings.Theme.Mode = mode
			tt := ui.NewTester(a.view, 900, 700)
			tt.Frame()
			tt.Frame()
			if a.themeApplied {
				t.Errorf("%s: headless 帧居然调用了 Theme.SetSource(会阻塞)", mode)
			}
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: headless 建帧卡住了", mode)
		}
	}
}
