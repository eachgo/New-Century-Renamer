package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// setWindowBorder 是给测试留的缝:生产恒为 setWindowBorderPlatform。
// 测试要断言"颜色变了才重新调",而真正的实现要跨进程进 DWM,无头环境里
// 既调不通也看不见。
var setWindowBorder = setWindowBorderPlatform

// windowHandle 取窗口的原生句柄,同样是给测试留的缝:无头环境里没有
// 真窗口,而 *mygo.Window 的 NativeHandle 会等主循环。
var windowHandle = func(w *mygo.Window) uintptr { return w.NativeHandle() }

// syncWindowBorder 把 DWM 的窗口边框色对齐到内容底色。
//
// DWM 在 Win11 上给每个窗口画一圈 1px 的边框(聚焦时强调色、失焦时灰白)。
// 我们自绘了整个界面,那圈线是唯一一块不是我们画的像素——用户把桌面设成
// 纯黑之后它变成一道白边,看上去像渲染 bug(实测窗口最外 1px 恒为
// (255,255,255),左/右/下三边都有,顶部没有)。
//
// 做法不是"让 DWM 别画"(那个属性在部分 build 上不生效,而且 mygo 每次
// 主题变化重设 USE_IMMERSIVE_DARK_MODE 时会把它打回默认),而是"让它画成
// 我们的底色":画出来和旁边一模一样,等于没有。
//
// 每帧比一次,只有颜色真的变了才调系统调用——它要跨进程进 DWM,不值得
// 每帧都做。
func (a *app) syncWindowBorder(dt *derivedTheme, dark bool) {
	if a.win == nil {
		return
	}
	want := borderColorFor(dt, dark)
	if a.borderSet && want == a.borderCol {
		return
	}
	hwnd := windowHandle(a.win)
	if hwnd == 0 {
		// 窗口还没建好(WhenReady 之前、或 Show 之前)。这里**不能**记下
		// "已经设过":颜色没变的话以后就再也不会重试了,而那圈线会一直
		// 留在系统默认色上。
		return
	}
	a.borderCol, a.borderSet = want, true
	setWindowBorder(hwnd, want)
}

// borderColorFor 是窗口边框该被画成的颜色。
//
// 取基底色(base):左、右两边贴着的是三栏之外那圈留白,正好是 base;
// 底边贴着底栏,底栏用的是 left,与 base 只差一档(实测亮色
// (226,234,229) 对 (232,239,234),对比度 1.03)——DWM 一圈只有一个颜色,
// 三边不可能各自对齐,取 base 是两条边完全吻合、第三条边看不出来的解。
//
// 抽成函数是为了让测试能直接断言"边框色跟着明暗变",而不必去碰系统调用。
func borderColorFor(dt *derivedTheme, dark bool) ui.Color { return dt.panes(dark).base }

// drainPendingDrop 把排队的外部路径(拖放、外部入口、第二个实例)加进列表。
// 必须排在帧首:这些路径都是在构建这一帧的途中发现的,当场 append 会让
// 正在逐行构建的列表长度对不上。
func (a *app) drainPendingDrop() {
	// 执行/撤销/联网命名期间不许动 a.files:a.ops 和第 i 个文件是一一
	// 对应的,中途插进来一个文件,后面每一行的计划都错位(联网命名还会
	// 让一整轮请求的结果作废)。路径留在队列里,这一轮结束后的第一帧
	// 自然会加进来。
	if a.applying || a.busyAI {
		return
	}
	paths := a.takePendingDrop()
	if len(paths) == 0 {
		return
	}
	a.addPaths(paths)
}

// bringToFront 把窗口从最小化/后台捞回前台。第二个实例被拒绝后调用它:
// 用户再点一次图标,期望的是"窗口到前面来",而不是双击之后什么也没发生。
func (a *app) bringToFront() {
	if a.win == nil {
		return
	}
	// 最小化的窗口只 Focus 是不够的:它在任务栏里闪一下又沉下去,
	// 看起来像"点了没反应"。先 Restore 再 Show 再 Focus。
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	a.win.Focus()
}

// openExternal 收下一个从程序外面送进来的文件路径:资源管理器里双击、
// "打开方式"、把文件拖到程序图标上,以及第二个实例带过来的文件。
//
// 排到 pendingDrop 而不是直接 addPaths:和拖放区走同一条路,帧首统一
// 追加,避免在构建到一半的列表上改长度。窗口还没建好时 update() 是
// 空操作,路径就留在队列里等第一帧。
func (a *app) openExternal(path string) {
	if path == "" {
		return
	}
	a.queueDrop(path)
	a.update()
}

// startupPaths 从命令行参数里挑出真实存在的路径。
//
// 支持文件夹与任意扩展名的文件:addPaths 自己会展开文件夹,也会按扩展名
// 识别类型。跳过 flag(以 "-" 开头)、不存在的东西、以及可执行文件自己
// (某些启动器会把 exe 路径也塞进参数里)。
func startupPaths(args []string) []string {
	exe, _ := os.Executable()
	absExe := ""
	if exe != "" {
		absExe, _ = filepath.Abs(exe)
	}
	var out []string
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		if arg == "" || strings.HasPrefix(arg, "-") {
			continue
		}
		if absExe != "" {
			if abs, err := filepath.Abs(arg); err == nil && strings.EqualFold(abs, absExe) {
				continue
			}
		}
		if st, err := os.Stat(arg); err == nil && (st.IsDir() || st.Mode().IsRegular()) {
			out = append(out, arg)
		}
	}
	return out
}

// syncSeedUI mirrors the settings' seed into the dialog widgets.
func (a *app) syncSeedUI() {
	s := a.liveSettings()
	a.seedFollow = s.Theme.Seed == ""
	if !a.seedFollow {
		a.seedPick = ui.Hex(s.Theme.Seed)
	} else if c, ok := systemAccent(); ok {
		a.seedPick = c
	} else {
		a.seedPick = ui.Hex(fallbackSeed)
	}
	// 等待秒数:0 表示用默认(300),输入框留空即显示默认提示
	if s.AI.Timeout > 0 {
		a.aiTimeoutText = strconv.Itoa(s.AI.Timeout)
	} else {
		a.aiTimeoutText = ""
	}
	// 并发路数:0 表示用默认(4 路),留空显示默认
	if s.AI.Concurrency > 0 {
		a.aiConcurrencyText = strconv.Itoa(s.AI.Concurrency)
	} else {
		a.aiConcurrencyText = ""
	}
	// 默认提示词:原样载入,留空表示内置默认
	a.aiPromptText = s.AI.Prompt
}

// commitAITimeout parses the "等待秒数" text buffer back into the settings.
// 空串 / 非数字 / <=0 一律视为"用默认",即清成 0。
func (a *app) commitAITimeout() {
	s := a.liveSettings()
	buf := strings.TrimSpace(a.aiTimeoutText)
	if n, err := strconv.Atoi(buf); err == nil && n > 0 {
		// 夹到字段的边界(10–3600),和 intField 的 lo/hi、界面文案同源。
		// 以前这里只判 >0:输入框写着"范围 10–3600",填 5 却能原样存进
		// 设置,下一次请求真的只等 5 秒——用户以为界面拦住了他。
		s.AI.Timeout = clampInt(n, 10, 3600)
	} else {
		s.AI.Timeout = 0
	}
}

// commitAIConcurrency parses the "并发路数" buffer. 空串 / 非数字 / <=0 视为默认。
// 云端 API 限流时用户会填 1(单路);本地模型想多路也能填更大值。
func (a *app) commitAIConcurrency() {
	dst := a.liveSettings()
	buf := strings.TrimSpace(a.aiConcurrencyText)
	if n, err := strconv.Atoi(buf); err == nil && n > 0 {
		dst.AI.Concurrency = clampInt(n, 1, 32)
	} else {
		dst.AI.Concurrency = 0
	}
}

// clampInt 把 n 夹到 [lo, hi]。
func clampInt(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

// commitAIPrompt saves the "默认提示词" buffer, trimmed. 空串即恢复内置默认。
func (a *app) commitAIPrompt() {
	a.liveSettings().AI.Prompt = strings.TrimSpace(a.aiPromptText)
}

// modalOpen reports whether any modal dialog is on screen.
func (a *app) modalOpen() bool {
	return a.settingsOpen || a.flowOpen || a.helpOpen || a.importOpen || a.undoOpen
}

// update re-renders the window after a change made off the view pass.
func (a *app) update() {
	if a.win != nil {
		a.win.Update(func() {})
	}
}

// onUI queues fn for the UI thread. The running app posts it through
// Window.Update (and gets a frame); headless tests have no window and no main
// loop, so view() drains the same queue when the test drives a frame.
//
// 这是"后台 goroutine 只交结果、不碰状态"的唯一出口:worker 里算完,
// 把"怎么落到 a.* 上"这个闭包排进来,真正改字段的永远是构建这一帧的
// 那个 goroutine。以前 apply/undo/preview 直接在 worker 里写 a.ops、
// a.files、a.status,和 view 同帧读写,是老版本上百条 DATA RACE 的主源。
func (a *app) onUI(fn func()) {
	a.uiMu.Lock()
	a.uiQueue = append(a.uiQueue, fn)
	a.uiMu.Unlock()
	a.update()
}

func (a *app) drainUI() {
	for {
		a.uiMu.Lock()
		if len(a.uiQueue) == 0 {
			a.uiMu.Unlock()
			return
		}
		fn := a.uiQueue[0]
		a.uiQueue[0] = nil
		a.uiQueue = a.uiQueue[1:]
		a.uiMu.Unlock()
		fn()
	}
}

// bumpFiles records that the file list changed in a way the current plan may
// not describe (add, remove, reorder, replacement).
func (a *app) bumpFiles() { a.filesGen++ }

// paths snapshots the ordered file paths. Workers take this instead of
// reaching into a.files, which belongs to the UI thread.
func (a *app) paths() []string {
	out := make([]string, len(a.files))
	for i := range a.files {
		out[i] = a.files[i].path
	}
	return out
}

// queueDrop appends paths that arrived from outside the UI thread
// (OnOpenFile runs on whichever goroutine mygo dispatches it).
func (a *app) queueDrop(paths ...string) {
	if len(paths) == 0 {
		return
	}
	a.dropMu.Lock()
	a.pendingDrop = append(a.pendingDrop, paths...)
	a.dropMu.Unlock()
}

func (a *app) takePendingDrop() []string {
	a.dropMu.Lock()
	defer a.dropMu.Unlock()
	if len(a.pendingDrop) == 0 {
		return nil
	}
	p := a.pendingDrop
	a.pendingDrop = nil
	return p
}
