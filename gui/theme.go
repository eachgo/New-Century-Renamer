package main

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The theme is derived from one seed color (matugen-style): the user picks
// it in settings, or it follows the desktop's accent color. See
// material.go for the palette derivation.
const fallbackSeed = "#2F7A52" // Mono deep green

// liveSettings is the settings the UI currently reflects. While the settings
// dialog is open that is the *draft*, so theme changes preview immediately
// and「取消」just throws the draft away — no separate revert bookkeeping.
func (a *app) liveSettings() *Settings {
	if a.settingsOpen {
		return &a.settingsDraft
	}
	return &a.settings
}

// currentTheme resolves seed + mode into the frame's theme.
func (a *app) currentTheme() *derivedTheme { return themeFor(a.currentSeed()) }

func (a *app) isDark() bool {
	// 一帧只读一次系统外观。isDark 在 view() 里被调用 30 多次,而
	// systemIsDark() 在 Windows 上是一次注册表查询:每帧三十几次跨进程
	// 读同一个值,纯属浪费。frameDarkSet 只在构建这一帧期间为真,测试在
	// 帧外调用仍然走真实查询,不会拿到过期的缓存。
	if a.frameDarkSet {
		return a.frameDark
	}
	return a.computeIsDark()
}

func (a *app) computeIsDark() bool {
	switch a.liveSettings().Theme.Mode {
	case "浅色":
		return false
	case "深色":
		return true
	}
	return systemIsDark()
}

// themeSource 把设置里的外观模式映射成 MyGo 的 ThemeSource。
//
// 这只是"内容"的明暗:窗口右上角那三个按钮(- □ ×)由系统/框架画,
// 不读我们的主题。深色内容配黑色按钮 = 1.25:1,实机几乎看不见。
// Theme.SetSource 会把外观一起告诉后端,Windows 的标题栏按钮、macOS 的
// NSAppearance、Linux 的 GTK 标题按钮才跟着变。
func themeSource(mode string) mygo.ThemeSource {
	switch mode {
	case "浅色":
		return mygo.ThemeLight
	case "深色":
		return mygo.ThemeDark
	}
	return mygo.ThemeSystem
}

// syncWindowTheme 把当前外观同步给框架(只在真有窗口时)。
//
// headless 的 ui.Tester 没有主循环:根包 Theme.SetSource 走 onMain,
// 在非主线程的测试 goroutine 上会 post 到一个永远不会跑的队列然后
// 永久阻塞。a.win == nil 就是"没有真实窗口"的判据,测试里恒成立。
//
// 同一个值不重复调:SetSource 会重画所有窗口的标题栏、重设 WebView
// 配色,每帧调一次等于每帧做一遍全窗口重绘。
func (a *app) syncWindowTheme() {
	if a.win == nil {
		return
	}
	src := themeSource(a.liveSettings().Theme.Mode)
	if a.themeApplied && a.themeSrc == src {
		return
	}
	a.themeSrc, a.themeApplied = src, true
	mygo.Theme.SetSource(src)
	a.win.SetWindowButtonsTheme(src)
}

func (a *app) currentSeed() ui.Color {
	if s := a.liveSettings().Theme.Seed; s != "" {
		return ui.Hex(s)
	}
	if c, ok := systemAccent(); ok {
		return c
	}
	return ui.Hex(fallbackSeed)
}

// selColors gives the catalog/steps selection colors for the current theme.
func (a *app) selColors() (bg, fg ui.Color) {
	dt := a.currentTheme()
	if a.isDark() {
		return dt.selBgDark, dt.selFg
	}
	return dt.selBg, dt.selFg
}

// inTests short-circuits mygo calls that block until the app runs, which
// would hang unit tests; TestMain sets it.
var inTests bool

// systemAccent reads the desktop's accent color; ok=false where the
// desktop has none (some Linux setups) or in tests.
func systemAccent() (c ui.Color, ok bool) {
	if inTests {
		return ui.Color{}, false
	}
	defer func() { recover() }()
	p := mygo.Theme.Preferences()
	if p.Accent.A == 0 {
		return ui.Color{}, false
	}
	return ui.RGB(p.Accent.R, p.Accent.G, p.Accent.B), true
}

func systemIsDark() (dark bool) {
	if inTests {
		return false
	}
	defer func() { recover() }()
	return mygo.Theme.IsDark()
}

func hexc(r, g, b uint8) ui.Color { return ui.Color{R: r, G: g, B: b, A: 255} }

// colorHex renders a ui.Color as #RRGGBB.
func colorHex(c ui.Color) string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }
