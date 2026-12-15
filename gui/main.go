package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"ncreamer/core"
)

// app is the state the window shows: three panes — catalog, task steps,
// file preview.
type app struct {
	win       *mygo.Window
	files     []fileInfo
	ops       []core.RenameOp // preview or apply result, aligned with files
	status    string
	busy      bool
	busyAI    bool      // busy because an AI (network) call is in flight — show spinner
	busyStart time.Time // when the current busy op began (for the elapsed timer)
	// applying 是"这一批已经在改磁盘了"。busy 会在收尾时先落下,而那时
	// 结果还没合并回 a.ops;两道闸分开,连按执行不会挤进这个窗口。
	applying bool
	applied  bool // true after 执行/撤销, until steps or files change
	// appliedAt/appliedCount 是"刚才这一批"的时间与成功数,执行完的横幅用它。
	// 一个 applied 布尔量说明不了"什么时候改了哪一批"。
	appliedAt    time.Time
	appliedCount int
	// busyDone/busyTotal 是批量执行走到第几个:500 个文件时一个转圈
	// 说明不了还要多久。
	busyDone, busyTotal int
	// aiDone/aiTotal 是联网预取走到第几个。单独一组而不复用 busyDone:
	// 预取的回调来自多个 goroutine,写的时候要加锁;而执行那组只在主线程
	// 里写,混在一起会让加锁范围变得难以判断。
	aiMu    sync.Mutex
	aiDone  int
	aiTotal int
	// uiMu 保护 uiQueue:后台工作只把"结果怎么落到界面上"这个闭包排队,
	// 真正改 a.* 的是 UI 线程。mygo 的 Window.Update 就是干这个的,但
	// headless 测试里没有窗口(a.win == nil),由 view() 每帧开头自己排空。
	uiMu    sync.Mutex
	uiQueue []func()
	// dropMu 保护 pendingDrop:OnOpenFile 可能从别的 goroutine 送来路径。
	dropMu sync.Mutex
	// flashUntil 是"刚改名的那几行"高亮结束的时刻。执行成功是当天最重要
	// 的事,却只有一个静态的结果词——让改过的行亮一下再淡出,是唯一一处
	// 值得动的动效。
	flashUntil time.Time
	lastSpec   string
	// planSpec 是"算出现在这份 a.ops 时,步骤长什么样"。
	//
	// 含 <AI:> 的步骤不能实时重算(会联网),所以改了模板之后 a.ops 会停在
	// 旧计划上;而"执行更名"只看 a.ops 有没有变更,于是它照样能点——按下
	// 去执行的是改之前的计划。把 spec 记下来,和当前 spec 一比就知道这份
	// 计划是不是已经过期;过期时主按钮置灰并说清"先点预览"。
	planSpec string
	// borderCol 是上次写给 DWM 的窗口边框色。DWM 那圈 1px 边框是唯一一块
	// 不是我们画的像素,只能让它和内容底色同色;而底色随明暗/主题变,所以
	// 每帧对一次,只有真的变了才再调一次系统调用。
	borderCol ui.Color
	borderSet bool
	// aiCancel 是"这一轮联网命名"的取消句柄。有它才能给「停止」:
	// 一次 300 个文件的批量配上慢模型是十几分钟,而窗口只能干等——
	// 用户唯一的出路是杀进程,那会把已经算出来的结果一起丢掉。
	aiCancel context.CancelFunc
	// planGen/planKey 是"算出现在这份 a.ops 时,文件清单是什么样":
	// filesGen 在清单任何变化(增删、重排、等量替换)时自增,planKey 是
	// 有序路径的摘要。只比"步骤 + 文件数"会漏掉重排和等量替换——那两种
	// 情况下旧计划会按新顺序落到别的文件上。
	filesGen int
	planGen  int
	planKey  string

	settings      Settings
	settingsOpen  bool
	helpOpen      bool
	helpShowFlows bool // 帮助页里流程图默认收起,点按钮才展开
	helpScroll    ui.ScrollState
	setScroll     ui.ScrollState      // 设置对话框表单的滚动位置
	setBody       ui.Handle           // 设置表单滚动区,用来判断要不要淡出底边
	setBodyRect   ui.Rect             // 上一帧的滚动视口位置,测试用来量淡出
	settingsDraft Settings            // 设置对话框里正在编辑的副本;取消即丢弃
	extColors     map[string]ui.Color // per-extension chip colors (main-thread)
	seedFollow    bool                // theme seed follows the desktop accent
	seedPick      ui.Color            // theme seed when not following
	confirmClear  bool                // 清空列表 needs a second click
	confirmAt     time.Time           // 二次确认的截止时间:挂太久自动收回
	// stepUndo 是"从流水线里拿掉的步骤"的栈,最近一批在末尾。
	//
	// 删除单个步骤原来和"清空列表"一样要点两下,但两者差着数量级:
	// 清空是"一整批文件从列表里消失",删一步是"从管道里拿掉一条,想
	// 加回来点一下就行"。同样的红色二次确认套在两件事上,用久了会变成
	// "看到红按钮就点第二下"——防错反而失效。所以低危的这个改成可撤销:
	// 删完在步骤区顶部留一条「已删除「X」 撤回」,几秒后自己消失。
	// 高危的两个(撤销、清空列表)仍然保留二次确认。
	//
	// 槽改成栈:原来只有一个槽,连着删两步第一步就永远回不来——而
	// "删错了"从来不是一次性的,人多半是连删几下之后才发现删过头。
	stepUndo []stepUndo
	// clearedFiles 是"刚被清空的那一整个文件清单"。
	//
	// 清空列表原来只有"再点一下"的确认,点完就没了:31 个文件得重新
	// 拖一遍,连添加顺序和当时的排序也回不来。删一步能撤回,清空一整
	// 表更该能——保存的是整份快照,不是"再猜一遍刚才有什么"。
	clearedFiles []fileInfo
	clearedOps   []core.RenameOp
	// clearedPlanSpec 是"被清空时那份计划是按什么步骤算出来的"。
	// 恢复清单时若直接拿当前 specKey() 当快照,用户清空后改了步骤再点
	// 「撤销清空」,planStale() 会认为计划是新鲜的——而 a.ops 还是按
	// 清空前的旧规则算出来的结果,执行下去就是"用旧规则改新清单"。
	clearedPlanSpec string
	// statusBeforeDialog 是"打开系统对话框之前底栏写着什么"。取消时放回
	// 它——取消不是一次状态变更,不该把已有状态抹掉。
	statusBeforeDialog string
	// filesSig / filesSigGen / filesSigValid 缓存 filesSignature() 的结果。
	// filesGen 是"清单变过没有"的唯一真相:所有改 a.files 的地方都必须
	// 走 bumpFiles(),缓存才成立。
	filesSig      string
	filesSigGen   int
	filesSigFp    string
	filesSigValid bool
	clearedOrder  int
	clearedSort   string
	clearedDesc   bool
	clearedAt     time.Time
	confirmChosen bool // 删除所选 needs a second click
	confirmUndo   bool // 撤销上次 needs a second click
	// confirmApply 是"执行更名"的二次确认。它是全产品唯一不可逆的
	// 写盘动作,却原来反而是唯一没有确认的——清空列表和撤销都要点两下。
	// 守卫装错了地方:越是改磁盘的越该拦。
	confirmApply      bool
	saveErr           string // settings dialog save error, shown in-dialog
	aiTimeoutText     string // 设置里"等待秒数"输入框的文本缓冲
	aiConcurrencyText string // 设置里"并发路数"输入框的文本缓冲
	aiPromptText      string // 设置里"默认提示词"多行输入框的缓冲
	keyShown          bool   // 设置里 API Key 是否明文显示(默认掩码)

	steps   []guiRule // ordered task steps
	stepSel int       // selected step, -1 = none
	// stepScrollTo 是"下一帧要把这一行滚进视野",-1 = 不用滚。
	//
	// 加一步之后总要能看见它:21 步时再加第 22 步,stepSel 指到 21,
	// 但列表已经滚不动了的话那一行就落在视口外(实测 bounds 高度 0)。
	// ScrollIntoView 只能在 view 里调(它在布局完成后才生效),所以把
	// 目标行排到下一帧的 stepsView 里执行。
	stepScrollTo int
	// revealLeft 让"把这一行滚进视野"多求几帧。ScrollIntoView 用的是
	// 上一帧的布局,只求一次常常只露出一半(实测第一次后行仍被 Clip
	// 在下边缘,h=0)。连续求几帧直到布局跟上。
	revealLeft int
	stepList   ui.ListState
	stepUID    int               // 自增步骤身份
	chosen     ui.Selection[int] // multi-selected step uids
	pickMode   bool              // 显示行内多选圆点(触摸入口)
	pickOpen   bool              // 设置里的主色选择器是否展开
	dialogs    dialogHooks       // 可注入的对话框(测试用; nil=真实对话框)
	palQuery   string            // 目录过滤框的内容;空=不过滤
	// 目录里被折起来的分组。只记"用户手动改过的那几组";没记过的按
	// defaultOpenGroups 算,这样默认状态和用户改过的状态互不覆盖。
	folded map[string]bool
	// pinned 是左栏顶部"常用"组的条目 id,与 settings.Pinned 同步。
	// 单独存一份是因为目录每帧重建,而设置只在对话框里改;两处各读
	// 各的会有一帧延迟,拖动排序时会看到条目跳一下。
	pinned    []string
	palScroll ui.ScrollState
	catScroll ui.Handle // 目录滚动位置;用来判断"下面还有没有"
	catRect   ui.Rect   // 上一帧的目录视口位置,测试用来量底缘渐隐

	splitL, splitM float32 // pane divider positions
	// splitDragging 记着"这一帧之前缝还被抓着"。松手那一刻才落盘,
	// 拖动途中每帧写文件没有意义。
	splitDragging bool
	table         ui.ListState
	fileSel       int // 文件列表里选中的行(rows 下标,不是 a.files 下标),-1 = 没选
	// nextOrder 是下一个 fileInfo.order 的值,单调递增;清空列表时归零。
	nextOrder int
	// sortBy 是当前的排序依据:"" = 添加顺序,"name"/"date"/"size"。
	// sortDesc 只对后三者有意义。
	sortBy   string
	sortDesc bool
	// pendingSort 表示"排序依据变了,下一帧开头重排"。和 pendingMove
	// 同理:菜单点击发生在构建途中,当场 sort 会让正在逐行构建的列表
	// 与数据错位。
	pendingSort bool
	// pendingMove 是拖动重排的结果 {from, before},nil 表示没有。
	// 排到下一帧开头再动 a.files:重排是在构建这一帧的途中发生的,
	// 当场挪动会让正在逐行构建的列表与数据错位——同一帧里后面的行
	// 会指向刚被换走的那个文件。
	pendingMove *[2]int
	// pendingRemove 是"下一帧要移除的文件下标 + 1",0 表示没有。
	// 不能在构建这一帧的途中直接删 a.files:列表正按旧长度逐行构建,
	// 删掉一个会让后面每一行的下标越界(实测直接 panic)。
	pendingRemove int
	// pendingDrop 是拖放区收到的路径,排到下一帧开头再加——理由同上:
	// 拖放是在构建这一帧的途中发现的,当场 append 会让正在逐行构建的
	// 列表长度对不上。
	pendingDrop []string
	// fileFocus 记着"上一帧结束时文件列表是否拿着焦点",见 handleShortcuts
	fileFocus bool
	// dragOver 是"此刻有文件正被拖在这个窗口上方"。整窗的根节点是拖放
	// 落点(见 view),它每帧把 FileDragOver 记在这里;空态的虚线框只在
	// 它为真时画出来——平时摆一个虚线框在空列表里,等于把"可以往这儿拖"
	// 说成"你正在往这儿拖"。
	dragOver bool
	// previewErr 是"这一轮预览整体算不出来"的原因(规则本身有问题,
	// 比如模板括号不配对)。它和 op.Err 不是一回事:op.Err 是"某个文件
	// 改不成",previewErr 是"一个都算不出来"。
	//
	// 以前这条分支只把 a.ops 置空,于是文件行还在、新名列和结果列整片
	// 消失,看起来像"预览全没了"却又不说是为什么。现在留着原因,
	// 右栏顶部明说,每行也标一句"等修好步骤"。
	previewErr string
	// previewErrStep 是 previewErr 指向的那一步(下标),-1 表示认不出
	// 是哪一步。有它才能给一个「去修这一步」的按钮:只说"第 3 步有
	// 问题",用户还得自己在列表里数到第三行。
	previewErrStep int
	// importPending 是"已经读进内存、还没落盘"的导入设置。
	// 导入是整份替换:文件里没写的字段会回到默认值,API Key 会被清空,
	// 日志路径会被改掉——这些都不该在点下"导入设置…"的那一下发生。
	// 先拿在手里,让用户看清要换掉什么,再决定要不要写盘。
	importPending *Settings
	importPath    string
	importOpen    bool
	// flowOpen 是"流程"弹窗。它替代了原来只在空态出现的四张意图卡:
	// 排到一半想换做法时,那四张卡已经不在屏幕上了。
	flowOpen   bool
	flowName   string
	flowScroll ui.ScrollState
	// undoOpen / undoBatches 是"撤销历史"弹窗与它打开那一刻的批次快照。
	// 快照不跟着日志变:边看边变会让"退到第 3 批"变成"退到第 4 批"。
	undoOpen    bool
	undoBatches []core.JournalBatchSummary
	undoScroll  ui.ScrollState
	// confirmUndoSteps / pendingUndoSteps 是"连续回退 N 批"的确认态。
	// 与 confirmUndo 分开:一个是"退一批",一个是"退到某批",确认框上
	// 写的话不一样,混用一个布尔量会让按钮写着 A 做的事是 B。
	confirmUndoSteps bool
	pendingUndoSteps int
	// confirmFlow / pendingFlow 是"套用会替换现有步骤"的二次确认。
	pendingFlow flow
	confirmFlow bool
	// recoveredSteps 是刚被流程套用替换掉的旧步骤,供「撤回」整批放回。
	// 与 stepUndo(单步可撤回)同一条思路:删一步能撤回,换掉一整条
	// 流水线凭什么不能。
	recoveredSteps []guiRule
	recoveredAt    time.Time
	// confirmDeleteFlow 是"用户流程删除"的两步确认:值是被点名的那条
	// 流程名。删除没有撤回栈(流程存在设置文件里,删掉就是删掉),所以
	// 它和清空列表一样必须先挂一次确认。
	confirmDeleteFlow string
	// frameDark / frameDarkSet 让 view() 这一帧只查一次系统外观。
	// themeSrc / themeApplied 记着上次交给框架的 ThemeSource,同一个值
	// 不重复调(见 syncWindowTheme)。
	frameDark    bool
	frameDarkSet bool
	themeSrc     mygo.ThemeSource
	themeApplied bool
	// journalCache 按 (路径, 大小, mtime) 缓存"上次那批"的摘要。
	// 底栏每帧都要读它来决定「撤销上次（N 个）」和 Tooltip,而那是一整个
	// JSON 文件的解析 + 每行重新校验;执行/撤销之后才需要重读。
	journalCache    core.JournalSummary
	journalCacheKey string
	journalCacheOK  bool
	// aiCalls 是 aiCallCount 的缓存:同一份计划 + 同一串步骤,请求数不会变。
	aiCalls    int
	aiCallsKey string
	aiCallsOK  bool
	// aiCallsCached 是其中“已经缓存、不会再发请求”的那部分。两者
	// 分开存:缓存命中的个数不改变“这次会问模型几个问题”,但它是
	// “为什么第二次预览这么快”的唯一解释。
	aiCallsCached int
}

// dragOverProbe 让测试造出"文件正被拖在窗口上方"这一帧。Tester 没有只发
// FileDragOver 而不松手的入口(DropFiles 两件事一起发,而 fileDrop 会先把
// dropOver 清零),所以真实悬停状态在无头测试里造不出来。生产路径永远是 nil。
var dragOverProbe func() bool

func (a *app) view(c *ui.Context) {
	// 后台工作把结果排在这里:谁构建这一帧,谁就在 UI 线程上执行它们。
	a.drainUI()
	dt := a.currentTheme()
	a.frameDark = a.computeIsDark()
	a.frameDarkSet = true
	defer func() { a.frameDarkSet = false }()
	dark := a.frameDark
	if dark {
		c.SetTheme(dt.dark)
	} else {
		c.SetTheme(dt.light)
	}
	// 外观(不只内容)也要同步:窗口按钮由系统画,不读 c.SetTheme。
	a.syncWindowTheme()
	a.syncWindowBorder(dt, dark)
	// 逃生键:模式类状态必须能被一键解除,用户不会被困在里面。
	// 导入确认排在最前:它盖在设置面板上面,按 Esc 该先关最上面那层,
	// 而不是连下面那个一起关掉。
	if a.importOpen && c.Shortcut(0, ui.KeyEscape) {
		a.importPending, a.importPath, a.importOpen = nil, "", false
		a.status = "已取消导入，设置没有变化"
	} else if a.pickOpen && c.Shortcut(0, ui.KeyEscape) {
		a.pickOpen = false
	} else if a.pickMode && c.Shortcut(0, ui.KeyEscape) {
		a.pickMode = false
		a.chosen.Clear()
	} else if a.flowOpen && c.Shortcut(0, ui.KeyEscape) {
		a.flowOpen = false
	} else if a.helpOpen && c.Shortcut(0, ui.KeyEscape) {
		a.helpOpen = false
	} else if a.settingsOpen && c.Shortcut(0, ui.KeyEscape) {
		a.closeSettings(false)
	} else if strings.TrimSpace(a.palQuery) != "" && c.Shortcut(0, ui.KeyEscape) {
		// 搜索框的 Esc:清空并复位折叠状态。放在整条逃生链最后——有弹窗
		// 开着时,Esc 先关那个弹窗,不该顺手把搜索也清了。
		a.palQuery = ""
		a.folded = nil
	}
	a.handleShortcuts(c)
	// 上一帧排下的移除,等这一帧开头再动 a.files
	if a.pendingRemove > 0 {
		i := a.pendingRemove - 1
		a.pendingRemove = 0
		a.removeFile(i)
	}
	a.drainPendingDrop()
	// 排序与拖动重排也排到帧首:两者都在构建这一帧的途中被触发,
	// 当场重排 a.files 会让已经建好的行指向错位的文件。
	if a.pendingSort {
		a.pendingSort = false
		sortFiles(a.files, a.sortBy, a.sortDesc)
		a.bumpFiles()
		a.preview()
	}
	if mv := a.pendingMove; mv != nil {
		a.pendingMove = nil
		a.files = moveFile(a.files, mv[0], mv[1])
		a.bumpFiles()
		a.preview()
	}
	// live preview on any change (AI steps need the explicit button)
	if spec := a.specKey(); spec != a.lastSpec {
		if !strings.Contains(spec, "<AI:") {
			a.preview()
		}
		a.lastSpec = spec
	}
	winW, _ := c.Size()
	if a.splitL == 0 {
		a.splitL, a.splitM = 220, defaultSplitM(winW)
		// 上一次运行拖过的位置优先于默认值:分栏宽度是"调过一次就不想
		// 再调"的东西,而它原来只活在内存里。
		if a.settings.SplitL > 0 {
			a.splitL = a.settings.SplitL
		}
		if a.settings.SplitM > 0 {
			a.splitM = a.settings.SplitM
		}
	}
	// 顶部自绘标题栏:与窗口背景一体,整条可拖动;右侧留窗口按钮的位置。
	// 窗口用 TitleBarHidden 保留按钮/阴影/圆角,系统标题栏则不再出现
	bar := c.TitleBar()
	titleH := float32(38)
	if bar.Height > titleH {
		titleH = bar.Height
	}
	t := c.Theme()
	pt := a.currentTheme().panes(a.isDark())
	// 基底:整个窗口先铺 base 色;顶栏、底栏、左栏、四周留白都在这个底色上。
	//
	// 根节点同时是整窗的拖放落点。mygo 的窗口级 OnFileDrop 只在真正松手时
	// 触发,没有"文件正悬在窗口上方"的窗口级事件——要画"拖进来才出现的
	// 虚线框",就得有个每帧都被问到的元素。根节点正好:它覆盖整窗,任何
	// 位置的拖拽都会沿 hitChain 走到它(见 ui/input.go 的 appendHitChain)。
	// 注意不能用 PassThrough:那样它根本不进 rt.hits,也就永远不是落点。
	root := ui.Column(c).Fill().Background(pt.base)
	if paths := root.DroppedFiles(); len(paths) > 0 {
		a.queueDrop(paths...)
	}
	a.dragOver = root.FileDragOver()
	if dragOverProbe != nil && dragOverProbe() {
		a.dragOver = true
	}
	root.Children(func() {
		ui.Row(c).Height(titleH).Padding(0, float32(bar.Right), 0, float32(bar.Left)).DragWindow().
			AlignItems(ui.Center).Children(func() {
			brand := ui.Text(c, "New Century Renamer").Bold().FontSize(14).Padding(0, 8)
			if bar.Left == 0 {
				brand.PaddingStart(float32(bar.Left) + 8)
			}
			ui.Spacer(c)
			// 帮助入口:一整个目录的功能、模板变量表、NFO 编号、清单回填,
			// 全靠试是学不会的。放标题栏而不是目录里——它不属于管道。
			// (不写具体条数:目录会增删,注释里的数字迟早对不上。)
			// 只有一个 "?" 字形,不挂 Label 时 UIA 树里的可读名是空串:
			// 读屏念到一个没有名字的按钮。设置那颗齿轮已经这么修过。
			help := ui.ButtonBase(c).Size(26, 26).Radius(26 / 2).Padding(0).
				Label("帮助").Tooltip("帮助 F1")
			if help.Hovered() {
				help = help.Background(t.SurfaceHover)
			}
			help.Children(func() {
				ui.Text(c, "?").FontSize(14).TextColor(t.TextMuted)
			})
			if help.Clicked() {
				a.openHelp()
			}
			// 设置是应用级入口,不该藏在"往管道里加东西"的目录末尾——
			// 那里它排在 y≈1385,任何窗口高度都要先滚到底才能看见。
			// 桌面应用的约定是设置不进内容列表,所以放标题栏右侧。
			// 齿轮只有图标,没有文字:不显式给 Label 的话它的可读名是空串
			// (实测 Name="" Desc="Ctrl+,"),读屏念到它只会念出快捷键。
			gear := ui.ButtonBase(c).Size(26, 26).Radius(26 / 2).Padding(0).
				Label("设置").Tooltip(shortcutTip("Ctrl+,"))
			if gear.Hovered() {
				gear = gear.Background(t.SurfaceHover)
			}
			gear.Children(func() {
				if ic := opIcon("act.settings"); ic != nil {
					ui.Icon(c, ic).FontSize(14).TextColor(t.TextMuted)
				}
			})
			if gear.Clicked() {
				a.openSettings()
			}
			// 右上角是用户扫视时第一个落脚点,放"这批有多少文件、几个会改名"
			// 比放一个和窗口标题重复的名字有用。
			// 右侧让位只由这一行的 Padding(0, bar.Right, ...) 负责。
			// 以前这里又加了一次 bar.Right,让位被算两遍,于是齿轮和
			// 问号被推到窗口中间,和最小化/关闭之间空出一大段。
			ui.Text(c, a.batchSummary()).FontSize(12).TextColor(t.TextMuted).PaddingEnd(8)
		})
		// 只 Grow 不 Fill:Fill 会让 Split 想占满整列(含标题栏那几十像素),
		// 于是内容画到标题栏底下。Grow(1) 只吃标题栏之外的剩余空间。
		// Split 外面留一点内边距,让中/右两张圆角卡片浮在 base 底色上、
		// 四周露出基底(和左栏同色),读起来就是"卡片浮在底板上"。
		// 三栏之间留空缝,不画分隔线:见 panes.go 里 splitPanes 的注释——
		// mygo 的 Split 把线色写死成 Theme.Border,而 Border 要留给输入框
		// 的边框,深了以后那两条线比它们分隔的内容还显眼。
		// 中/右栏那一层要知道自己实际有多宽:外层减掉两侧内边距与缝、
		// 再减掉左栏,剩下的才是它能分的。用窗口宽度做夹紧会把右栏
		// 压到几十 DIP。
		secondW := winW - 2*8 - 10 - a.splitL
		a.splitPanes(c, &a.splitL,
			func() { a.catalogView(c) },
			func() {
				// pad=0:内边距已经由外层加过,这一层再缩进就会让中/右
				// 两栏的卡片顶边比左栏低 8px,三栏不在同一条水平线上。
				a.splitPanesInset(c, &a.splitM, 0, secondW,
					func() { a.stepsView(c) },
					func() { a.filesView(c) })
			})
		// ③ 应用级底部状态栏:这里是"对整个软件"的操作与反馈,与右栏
		// "对文件列表"的操作分开。左边是警示/状态文字(多少将更名、报错),
		// 右边是主操作"执行更名"和"撤销上次"——执行是主按钮实心,撤销镂空。
		a.statusBar(c)
	})
	a.settingsDialog(c)
	a.importDialog(c)
	a.helpDialog(c)
	a.flowDialog(c)
	a.undoHistoryDialog(c)
	// 焦点要等这一帧构建完才有值:列表在构建时才把行标成可聚焦,
	// 所以记在帧尾,给下一帧的 handleShortcuts 用。
	a.fileFocus = a.table.FocusWithin(c)
	// 目录被裁掉的那半行字,要淡出而不是硬切在一条直线上。
	//
	// 弹窗打开时不能画:这层渐隐是 Overlay(窗口级、盖在所有内容之上),
	// 而模态的遮罩也在同一层。渐隐渐变到的是"目录底下的栏底色",它在
	// 遮罩之上就把那一条刷成了亮色——实机截图里就是一条刺眼的白横条。
	// 弹窗期间目录本来就不可交互,这条提示没有意义。
	if a.catalogHasMore() && !a.modalOpen() {
		a.fadeEdge(c, a.catScroll, a.currentTheme().panes(a.isDark()).base)
	}
}

// handleShortcuts 是窗口级快捷键:不管焦点落在哪都响应,除非焦点所在的
// 输入框先把它吃掉了(比如在参数框里按 Ctrl+Z 是撤销输入,不是回滚文件)。
//
// 为什么必须每帧都问一遍:mygo 的快捷键注册表每帧交换一次
// (runtime.go 的 `rt.regs, rt.nextRegs = rt.nextRegs, rt.regs`),
// 只在某一帧问过的键,下一帧就不认了。所以这里在 view() 开头无条件调用。
//
// 用 ui.Cmd 而不是 ui.Ctrl:macOS 上 Cmd 就是 Super,其它平台是 Ctrl,
// 硬写 Ctrl 会让 Mac 用户按不出来。
func (a *app) handleShortcuts(c *ui.Context) {
	// F1 是帮助,不是编辑动作:多选开着的时候它也该能按。
	// 以前整段快捷键在 pickMode 时直接 return,于是"点开多选之后按 F1
	// 没反应"——一个只读入口被一个编辑模式关掉了。
	if !a.settingsOpen && !a.importOpen && c.Shortcut(0, ui.KeyF1) {
		a.openHelp()
	}
	// 对话框/面板开着时不接管:它们有自己的 Esc 与默认按钮,
	// 底下这层要是还响应 Ctrl+O,就成了"看不见的窗口在后台动作"。
	if a.settingsOpen || a.pickOpen || a.pickMode || a.importOpen || a.flowOpen {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyO) && !a.busy {
		a.startAddFilesDialog()
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		a.openSettings()
	}
	if c.Shortcut(ui.Cmd, ui.KeyEnter) && !a.busy && !a.planStale() && a.hasChanges() {
		// 与点按钮同一套语言:第一次按只挂确认态,再按一次才执行。
		if a.confirmApply && !a.confirmStale() {
			a.dropConfirm()
			a.startApply()
		} else {
			a.armConfirm("apply")
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyZ) && !a.busy && a.journalExists() {
		// 与点按钮同一套语言:先挂确认态,再按一次才真回滚
		if a.confirmUndo && !a.confirmStale() {
			a.dropConfirm()
			a.startUndo()
		} else {
			a.armConfirm("undo")
		}
	}
	// 文件列表拿着焦点时,Delete 删的是文件而不是步骤——同一个键在两处
	// 各管各的,靠焦点区分,不靠用户记"现在删的是什么"。
	// fileFocus 是上一帧结束时记下的"文件列表拿着焦点"。
	// 不能用 a.table.FocusWithin(c):焦点在这一帧的构建过程中才被设上,
	// 而 handleShortcuts 跑在构建之前,当场问永远是 false。
	if a.fileFocus {
		if c.Shortcut(0, ui.KeyDelete) {
			a.removeChosenFiles()
		}
		return
	}
	if a.stepSel < 0 || a.stepSel >= len(a.steps) {
		return
	}
	if c.Shortcut(0, ui.KeyDelete) {
		// 与鼠标点「删除」走同一条路:直接删,删完可以撤回。
		// 键盘不该比鼠标更容易,也不该更难——两条路径必须一样。
		a.deleteStep(a.stepSel)
	}
	if c.Shortcut(ui.Cmd, ui.KeyD) {
		a.duplicateStep(a.stepSel)
	}
	if c.Shortcut(ui.Alt, ui.KeyUp) {
		a.swapSteps(a.stepSel-1, a.stepSel)
	}
	if c.Shortcut(ui.Alt, ui.KeyDown) {
		a.swapSteps(a.stepSel, a.stepSel+1)
	}
}

func main() {
	// 单实例:两个 ncreamer 同时跑会互相覆盖 journal、各自执行更名
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	a := &app{stepSel: -1, fileSel: -1, settings: LoadSettings(), stepScrollTo: -1, previewErrStep: -1}
	// 钉选从设置读进内存一份:目录每帧重建,逐帧读 settings 会在
	// 设置对话框改动后出现一帧延迟(拖动时看得见条目跳一下)。
	a.pinned = append([]string(nil), a.settings.Pinned...)
	// 折叠状态同样从设置带回来,并留一份在内存里(目录每帧重建)。
	if len(a.settings.Folded) > 0 {
		a.folded = make(map[string]bool, len(a.settings.Folded))
		for k, v := range a.settings.Folded {
			a.folded[k] = v
		}
	}
	a.restoreSteps()
	a.syncSeedUI()
	a.ApplySettings()
	// 按已保存的外观启动。内容颜色由每帧的 c.SetTheme 决定,但窗口按钮/
	// 标题栏由系统按"应用外观"画——不告诉它,深色界面右上角就是三个
	// 黑色字形压在近黑底上(实测 1.25:1)。SetSource 允许在 App.Run 之前
	// 调用,Run 会把它应用到后端。
	mygo.Theme.SetSource(themeSource(a.settings.Theme.Mode))
	// 从命令行带进来的路径(文件夹或任意扩展名文件)直接进第一批。
	// 两个真实场景:资源管理器里"发送到/打开方式"、以及
	// `ncreamer-gui.exe D:\TV`。以前 os.Args 完全没读,第二种直接空窗口。
	if paths := startupPaths(os.Args[1:]); len(paths) > 0 {
		a.queueDrop(paths...)
	}
	// 第二个实例不再静默退出:用户再点一次图标、或者从"打开方式"里选了
	// 本程序,期望的是"窗口到前面来",而不是双击之后什么也没发生。
	// 那个实例自己的命令行参数(可能带着文件)由 mygo 经 socket 转给这里,
	// 走的是下面的 OnOpenFile,所以这里只管把窗口捞出来。
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		a.bringToFront()
		// 第二个实例带过来的路径也要进来:用户把文件拖到 exe 图标上时,
		// 真正启动的是第二个进程,它自己的 os.Args 才是文件列表。
		if workingDir != "" {
			for i, p := range args {
				if p != "" && !filepath.IsAbs(p) && !strings.HasPrefix(p, "-") {
					args[i] = filepath.Join(workingDir, p)
				}
			}
		}
		if paths := startupPaths(args); len(paths) > 0 {
			a.queueDrop(paths...)
			a.update()
		}
	})
	// 外部文件入口:资源管理器里双击、"打开方式"、把文件拖到图标上,
	// 以及第二个实例带过来的文件,都从这里进来。
	mygo.App.OnOpenFile(func(path string) {
		a.openExternal(path)
	})
	// 退出前把中栏排着的步骤写回设置文件。
	//
	// 放在 OnBeforeQuit 而不是每帧:步骤每帧都可能被改(打字、拖参数),
	// 逐帧写盘会把磁盘打满。这个钩子在窗口关闭之前跑,而且系统注销/关机
	// 时也会被调用(此时必须同步完成,不能开 goroutine)。
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		a.persistSteps()
	})
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:          "New Century Renamer",
			Width:          1280,
			Height:         720,
			MinWidth:       900,
			MinHeight:      480,
			StateKey:       "main",
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: 38,
			Content:        ui.View(a.view),
		})
		// 把系统画的那圈窗口边框调成我们的底色:我们自绘了包括标题栏在内
		// 的整个界面,只剩这一圈不是我们画的。具体做法和理由见
		// syncWindowBorder。这里先设一次(第一帧还没跑),之后每帧对一次。
		a.syncWindowBorder(a.currentTheme(), a.isDark())
		// 窗口建好之后立刻把按钮主题落到这个窗口上:SetSource 在 Run 之前
		// 只是记下来源,标题栏按钮的第一次绘制可能早于第一帧内容。
		a.win.SetWindowButtonsTheme(themeSource(a.settings.Theme.Mode))
		// 窗口重新显示/获得焦点时 DWM 会重画那圈边框,补一次。
		a.win.OnShow(func() { a.syncWindowBorder(a.currentTheme(), a.isDark()) })
		a.win.OnFocus(func() { a.syncWindowBorder(a.currentTheme(), a.isDark()) })
		// the whole window accepts file drops, not just one element
		a.win.OnFileDrop(func(e *mygo.FileDropEvent) {
			a.addPaths(e.Paths)
		})
		// follow the desktop's light/dark switches live
		mygo.Theme.OnUpdated(func() { a.update() })
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
