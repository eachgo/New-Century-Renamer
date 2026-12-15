package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ncreamer/core"
)

// fadeEdge 在滚动视口的底边盖一条渐变色,让被裁掉的那半行字淡出而不是
// 硬切在一条直线上——硬切看起来像渲染坏了。
//
// 必须走 Overlay:遮罩要画在文字之上,而正常流里的 Absolute 元素永远排在
// 文字下面(实测红色遮罩只在字缝里透出来)。Overlay 是窗口级的一层,盖在
// 所有内容之上,位置用 Handle.Bounds 把滚动视口的坐标换算到窗口坐标。
// to 是遮罩要淡入的颜色:它必须和视口底下那层底色一致,否则渐变到一半
// 就换了个颜色,看起来像一块脏印子而不是"内容还在继续"。
func (a *app) fadeEdge(c *ui.Context, h ui.Handle, to ui.Color) {
	r := h.Bounds(c)
	if r.W <= 0 || r.H <= 0 {
		return
	}
	const fadeH float32 = 20
	ui.Overlay(c, func() {
		ui.Box(c).Absolute().Left(r.X).Top(r.Y+r.H-fadeH).Width(r.W).Height(fadeH).
			Gradient(to.Alpha(0), to, 180)
	})
}

// statusBar 是整个应用底部的固定状态栏(所有窗格之下,横贯全宽)。
// 左侧状态/警示:多少将更名、几个有问题、正在等模型的秒数;右侧:主操作。
func (a *app) statusBar(c *ui.Context) {
	t := c.Theme()
	// 顶部一条极细的分隔线,和上方内容区分开。用 outline 而不是 Border:
	// Border 是输入框的边框色,为了看得见必须够深;装饰线用同一个色会
	// 比它分隔的内容还显眼。
	ui.Box(c).FillWidth().Height(1).Background(a.currentTheme().panes(a.isDark()).outline)
	ui.Row(c).FillWidth().Height(46).Padding(0, 12).Gap(10).AlignItems(ui.Center).
		Background(a.currentTheme().panes(a.isDark()).left).Children(func() {
		// ---- 左:状态 / 警示文字 ----
		if a.busy {
			ui.Spinner(c)
			label := "处理中…"
			if a.busyAI {
				label = "正在联网命名，模型思考中…"
			}
			if !a.busyStart.IsZero() {
				if sec := int(time.Since(a.busyStart).Seconds()); sec >= 1 {
					label = fmt.Sprintf("%s 已等待 %d 秒", label, sec)
				}
			}
			ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
			// 批量执行时给一条真进度:一个转圈说不出"还要多久",
			// 而 500 个文件能跑十几秒。
			if a.busyTotal > 0 {
				frac := float32(a.busyDone) / float32(a.busyTotal)
				ui.Box(c).Width(120).Height(4).Radius(4 / 2).Background(neutralStroke(t)).Children(func() {
					ui.Box(c).FillWidth().Height(4).Radius(4 / 2).Background(t.Accent).Width(120 * frac)
				})
				ui.Text(c, fmt.Sprintf("%d/%d", a.busyDone, a.busyTotal)).FontSize(12).TextColor(t.TextMuted)
			} else if done, total := a.aiProgress(); total > 0 {
				// 联网预取是整次预览里唯一可能跑上几分钟的一段。没有这条
				// 进度,用户分不清"本地模型慢"和"网关已经死了"——而 3/40
				// 正是"再等等"与"直接关掉"之间的区别。
				frac := float32(done) / float32(total)
				ui.Box(c).Width(120).Height(4).Radius(4 / 2).Background(neutralStroke(t)).Children(func() {
					ui.Box(c).FillWidth().Height(4).Radius(4 / 2).Background(t.Accent).Width(120 * frac)
				})
				ui.Text(c, fmt.Sprintf("%d/%d", done, total)).FontSize(12).TextColor(t.TextMuted)
			}
		} else if a.status != "" {
			// 900px 最小窗口下这一行必然省略。Tooltip 让悬停能看到完整
			// 那句话——失败原因往往就在被截掉的后半句里。
			ui.Text(c, a.status).FontSize(12).TextColor(a.statusColor(t)).SingleLine().Ellipsis("…").
				Tooltip(a.status)
		} else if len(a.files) == 0 {
			// 空态只陈述事实,不指挥用户点某个按钮——此刻"执行更名"是禁用的,
			// 让文案指向它等于把人引到一堵墙上。
			// 也不再说"先拖文件":中栏这时正摆着四张意图卡,两条路都通,
			// 底栏再指定一条就等于和旁边那条打架。
			ui.Text(c, "还没有文件").FontSize(12).TextColor(t.TextMuted)
		} else {
			// 有文件、但没有状态可报(比如刚取消了文件选择框)。这时写
			// "还没有文件"是事实错误:清单就在上面,而且有内容。
			ui.Text(c, fmt.Sprintf("已加载 %d 个文件", len(a.files))).
				FontSize(12).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		// 联网命名可能跑上十几分钟,而这段时间窗口里没有任何出口:唯一
		// 的办法是杀进程,那会把已经算出来的结果一起丢掉。停止放在底栏
		// 右侧、紧挨主操作,是因为它此刻就是用户最想按的那一个。
		if a.busyAI && a.aiCancel != nil {
			if softButton(c, "停止", true).Radius(6).
				Tooltip("不再等剩下的请求。已经算出来的名字会保留，可以直接执行。").Clicked() {
				a.stopAI()
			}
		}
		// ---- 右:主操作(执行=主按钮,回滚=次要镂空) ----
		// "撤销上次"必须说清是"哪一次、几个文件"。只写三个字,用户不
		// 知道自己即将撤销的是刚才那批,还是上周某个目录里的一批。
		sum, canUndo := a.journalInfo()
		if a.confirmUndo && a.confirmStale() {
			a.dropConfirm()
		}
		if a.confirmUndo {
			label := fmt.Sprintf("确认撤销 %d 个?", len(sum.Names))
			confirm := ui.ButtonBase(c).Radius(6).Padding(8, 12).Background(t.Danger).TextColor(ui.RGB(255, 255, 255))
			if confirm.Hovered() {
				confirm = confirm.Background(t.Danger.Alpha(0.85))
			}
			confirm.Children(func() { ui.Text(c, label).SingleLine() })
			if confirm.Clicked() {
				a.dropConfirm()
				a.startUndo()
			}
		} else if a.confirmUndoSteps {
			// "连退 N 批"的确认:和单批确认同一套语言,只是说清退几批。
			if a.confirmStale() {
				a.dropUndoStepsConfirm()
			} else {
				label := fmt.Sprintf("确认连退 %d 批?", a.pendingUndoSteps)
				confirm := ui.ButtonBase(c).Radius(6).Padding(8, 12).Background(t.Danger).TextColor(ui.RGB(255, 255, 255))
				if confirm.Hovered() {
					confirm = confirm.Background(t.Danger.Alpha(0.85))
				}
				confirm.Children(func() { ui.Text(c, label).SingleLine() })
				if confirm.Clicked() {
					steps := a.pendingUndoSteps
					a.dropUndoStepsConfirm()
					a.startUndoSteps(steps)
				}
				if softButton(c, "取消", true).Radius(6).Clicked() {
					a.dropUndoStepsConfirm()
				}
			}
		} else {
			undoLabel := "撤销上次"
			if canUndo {
				undoLabel = fmt.Sprintf("撤销上次（%d 个）", len(sum.Names))
			}
			undoBtn := outlinedButton(c, undoLabel, !a.busy && canUndo).Tooltip(a.undoTip(sum))
			if undoBtn.Clicked() {
				// 回滚会动磁盘,和"清空列表"一样属于"再点一下才真做"
				a.armConfirm("undo")
			}
			// 多批时才给历史入口:只有一批时点开看到的是一行和按钮上
			// 一样的东西,那个入口只是噪音。
			if canUndo && sum.Batches > 1 {
				if softButton(c, fmt.Sprintf("历史（%d 批）", sum.Batches), !a.busy).Radius(6).
					Tooltip("查看最近可撤销的批次，可一次退到其中任意一批").Clicked() {
					a.openUndoHistory()
				}
			}
		}
		// 计划过期时"执行更名"必须点不了:含 AI 的步骤改动不触发实时预览,
		// a.ops 还停在改之前那份计划上,能点就等于按旧计划改磁盘。
		stale := a.planStale()
		applyEnabled := !a.busy && !stale && a.hasChanges()
		// 执行前把 AI 请求量说出来。一次 300 个文件的批量,配上 4 路并发
		// 和慢模型,是十几分钟的事;等到点下去才发现,用户能做的只有
		// 干等或者中断。这条数字在点之前就有,所以放在按钮左边。
		//
		// 只在真的有 AI 步骤且要动磁盘时才占位:没配 AI 的批量里凭空
		// 出现"0 次请求"只会让人以为哪里坏了。
		if applyEnabled {
			if n, cached := a.aiCallBreakdown(); n > 0 {
				label := fmt.Sprintf("将调用 AI %d 次", n)
				tip := fmt.Sprintf("这次执行会向 AI 接口发 %d 次请求（%d 路并发）。\n本地模型可能要等一会儿，云端按次计费。", n, core.AIConcurrency())
				if cached > 0 {
					// 命中缓存不是“不问了”:它还是一次模型调用,只是答案
					// 已经在内存里。写清“已缓存”而不是直接把数字减小,
					// 否则用户会以为计划少算了几个文件。
					label = fmt.Sprintf("将调用 AI %d 次（已缓存 %d 次）", n, cached)
					tip += fmt.Sprintf("\n其中 %d 次答案已在本次会话的缓存里，不会再发请求。", cached)
				}
				ui.Text(c, label).FontSize(12).
					TextColor(t.TextMuted).SingleLine().Tooltip(tip)
			}
		}
		// 过期时把"下一步该做什么"写在按钮左边。按钮自己是灰的,而灰按钮
		// 上的 Tooltip 在 mygo 里不弹(禁用元素不收悬停),所以提示不能只挂
		// 在按钮上,必须有一句摆在外面。
		if why := a.planStaleWhy(); why != "" && !a.busy {
			ui.Text(c, why).FontSize(12).TextColor(t.TextMuted).SingleLine().
				Tooltip("含 AI 步骤时不自动重算（会联网，一改就发请求）。点右边「预览」按当前步骤重新算一遍，再执行。")
		}
		// 执行更名:动磁盘的一次操作,和"清空列表""撤销上次"同一套语言——
		// 第一下只挂确认态,第二下才真改。确认态用实心主色而不是红:它
		// 不是危险动作,只是不可逆;红色留给"会删东西"的。
		//
		// 确认态挂着的时候步骤被改了,也要收回:否则第二下点下去,确认的
		// 是"刚才那份计划",执行的却是别的。
		if a.confirmApply && (a.confirmStale() || stale) {
			a.dropConfirm()
		}
		if a.confirmApply {
			confirm := ui.ButtonBase(c).Radius(6).Padding(8, 12).
				Background(t.Accent).TextColor(t.AccentText)
			if confirm.Hovered() {
				confirm = confirm.Background(t.AccentHover)
			}
			confirm.Label("确认执行")
			confirm.Children(func() { ui.Text(c, "确认执行?").SingleLine() })
			if confirm.Clicked() {
				a.dropConfirm()
				a.startApply()
			}
		} else {
			applyBtn := primaryButton(c, "执行更名", applyEnabled).Tooltip(shortcutTip("Ctrl+Enter"))
			if applyEnabled && applyBtn.Clicked() {
				a.armConfirm("apply")
			}
		}
	})
}

// paneHeader 是三栏标题栏的唯一写法:一个 34 DIP 的固定槽,标题在槽里垂直居中。
//
// 以前三处各写一遍,写法还不一样:左栏 MinHeight(34) + Center,中栏多一个
// Grow + SingleLine + Ellipsis,右栏 Height(34) 套 MinHeight(34) + Start。
// 三种写法里,中栏那份会按多行量文本高度、右栏那份按单行量,而 Pango(Linux)
// 对两种量法给出的高度不同——CI 的 ubuntu 上中栏标题因此比左栏低 1 DIP,
// 落不到同一条基线上;Windows 和 macOS 的度量恰好一致,所以只有 ubuntu 红。
//
// 现在高度由槽决定,文本只负责在槽里居中:不管哪种字体、哪种量法,槽都是
// 34,居中结果就都是同一个 y。
func paneHeader(c *ui.Context, title string, extra func()) {
	ui.Row(c).Gap(8).Height(34).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Bold().FontSize(14).Grow(1).SingleLine().Ellipsis("…")
		if extra != nil {
			extra()
		}
	})
}

// paneTitle 是不带右侧控件的标题,和 paneHeader 共用同一个 34 DIP 槽。
func paneTitle(c *ui.Context, title string) {
	ui.Row(c).Shrink(0).Height(34).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Bold().FontSize(14).SingleLine().Shrink(0)
	})
}

// accentInk 是"压在 12% 主色底上的主色文字"该用的颜色。
//
// 不能直接用 Accent:Accent 要够亮才承得住白字,拿它压自己的 12% 底
// 实测只有 3.50:1(默认绿)到 2.35:1(橙),低于 WCAG 4.5。亮色下改用
// 同色相、L 0.44 的墨色;暗色下 Accent 本身就有 5.4 以上,继续用它,
// 免得暗色按钮反而变闷。
func accentInk(t *ui.Theme) ui.Color {
	// 同色相的墨色/亮色,chroma 沿用 Accent 的(已被 seed 收敛过)。
	//
	// 暗色不再直接用 Accent:浅填充底是"Accent 20% 叠在栏底上",三栏统一
	// 到 0.265 之后那层底比原来亮,与 Accent(L≈0.72)的对比掉到 4.15。
	// 往上抬到 0.80 才重新过 4.5(实测最差 5.11)。
	_, ac, ah := colorToOklch(t.Accent)
	if t.Dark {
		return oklchColor(0.80, ac, ah)
	}
	return oklchColor(0.44, ac, ah)
}

// tonalButton 是"次要动作"按钮(添加文件/导出清单/导入清单)。
//
// 它就是全软件默认的那副面孔:主题色淡底、无边框、悬停加深。名字留着是
// 因为调用点说的是"这件事有多重",而"淡底"只是这个重量对应的画法。
func tonalButton(c *ui.Context, label string, enabled bool) ui.Element {
	return softButton(c, label, enabled)
}

// primaryButton 是"主操作"按钮(执行更名)。启用时是实心主色块,字色由
// 主题的 AccentText 决定——它按"白字与深墨取对比度高者"算,浅色相上
// 不会糊成一片(见 material.go 的 inkOn)。
//
// 禁用时和别的按不动的按钮长得一样:一块灰底(inertFill)、次要文字、
// 真 Disabled。这里曾经给过一块"褪色主色"的底,想让"主操作"的身份在
// 禁用态也留着;但那块底还是彩的,和"能点"的淡底分不开。灰底才是死的
// 记号,主次关系在能按的时候靠实心与淡底区分就够了。
func primaryButton(c *ui.Context, label string, enabled bool) ui.Element {
	if enabled {
		return ui.PrimaryButton(c, label).Radius(6)
	}
	return softButton(c, label, false)
}

// plainButton 是"最普通"的按钮:无框、淡底。
//
// 它和 outlinedButton 现在是同一颗——都交给 softButton。留两个名字是因为
// 调用点写的是"这件事有多重",不是"画成什么样"。
func plainButton(c *ui.Context, label string, enabled bool) ui.Element {
	return softButton(c, label, enabled)
}

// outlinedButton 是"中性次要动作"按钮(撤销上次)。
//
// 它原来是一颗镂空描边按钮,现在也归到默认面孔:描边不再表示"能点",
// 留着只会让底栏出现一颗和"按不动"同款的框。
func outlinedButton(c *ui.Context, label string, enabled bool) ui.Element {
	return softButton(c, label, enabled)
}

// dangerButton 是 outlinedButton 的悬停变体,不是第四种按钮样式。
//
// 它原来自己一档:错误色描边 + 错误色文字,平时就红着。问题是"清空列表"
// 和"删除"坐在工具栏里,一进场就是两个红框——一个还没发生的动作喊得比
// 当前要做的事还响。危险该在"手要落下去"的那一刻才显现,不是常驻。
//
// 所以平时和 outlined 一模一样(同样的字色、同样的边框),只在悬停时换成
// 错误色的底与字;真正的确认仍然走实心红(armConfirm 之后那颗),那里才是
// "这一下真的会删"。
//
// 它平时和别的按钮一样是主色淡底,只是多了那圈框——删除/清除/添加
// 文件夹是仅有的三个带框动作。
func dangerButton(c *ui.Context, label string, enabled bool) ui.Element {
	t := c.Theme()
	b := frameButton(c, label, enabled)
	if enabled && b.Hovered() {
		b = b.TextColor(t.Danger).Background(t.Danger.Alpha(0.10)).Border(1, t.Danger.Alpha(0.45))
	}
	return b
}

// shortcutTip 把快捷键写成界面上看得见的样子。
// 快捷键不写在界面上,用户找不到就等于不存在;而 Mac 的修饰键是 ⌘ 不是
// Ctrl,写死 "Ctrl+O" 会让 Mac 用户去按一个不存在的组合。
func shortcutTip(combo string) string {
	if runtime.GOOS == "darwin" {
		return strings.ReplaceAll(strings.ReplaceAll(combo, "Ctrl+", "⌘"), "Alt+", "⌥")
	}
	return combo
}

// statusColor colors feedback: failures stand out, success reads calm.
func (a *app) statusColor(t *ui.Theme) ui.Color {
	switch {
	case a.busy:
		return t.TextMuted
	// 整轮预览失败是错误,不能按普通状态灰字显示:以前它和"已添加 3 个
	// 文件"长同一个样子,用户扫底栏根本不会停在这句话上。
	case a.previewErr != "":
		return t.Danger
	case strings.Contains(a.status, "失败") || strings.Contains(a.status, "有问题"):
		return t.Danger
	case strings.Contains(a.status, "已撤销") || strings.Contains(a.status, "成功"):
		return t.Success
	}
	return t.TextMuted
}

// resultColW 是右缘"结果"那一列的固定宽度:表头与每行卡片共用同一个
// 值,两处各写一个 64 的话,改一处忘另一处,表头就不再压在结果上方。
const resultColW float32 = 64

// rowState 是一行文件卡片现在处于哪种状态。文案、颜色、状态栏计数
// 全部由它派生,所以行里写什么、底栏算什么不可能各说一套。
type rowState int

// rowOutcome 是"这一行现在是什么状态"的唯一判定。
//
// 以前这条 switch 存在三份:resultChip 的文案与颜色、apply 之后统计成功
// 失败的那一段、还有一个没人调用的 resultText。三份里前两份的顺序正好
// 相反——resultChip 先判 Err、apply 先判 Applied——于是同一个文件会在
// 行里写"失败"、在状态栏被算进"成功"。顺序只能有一份。
func (a *app) rowOutcome(op core.RenameOp) rowState {
	switch {
	// 用户自己按的停止不是失败。混进 rowFailed 会让整列变红、底栏写
	// "12 个有问题",而网络一直好好的——人会被赶去查一个没坏的东西。
	case op.Err != nil && core.IsAICanceled(op.Err):
		return rowCanceled
	case op.Err != nil:
		return rowFailed
	case op.Applied:
		return rowApplied
	case a.applied:
		// 执行过这一轮,但这一个没动(名字不变、或被跳过)。执行之后再
		// 说"不变"没有意义,用户要问的是"这次为什么没改它"。
		return rowSkipped
	case op.OldName == op.NewName:
		return rowUnchanged
	}
	return rowPending
}

// applyOutcome 数这一次执行真正改了几个、几个失败。它和行里的结果共用
// rowOutcome,所以底栏说的数字和右栏每行写的字永远一致。
//
// 只看 rowApplied / rowFailed:名字没变化、本来就不需要处理的那些不算
// 失败,否则一次干净的批量看起来像出了很多错。
func (a *app) applyOutcome() (ok, failed int) {
	for _, op := range a.ops {
		switch a.rowOutcome(op) {
		case rowApplied:
			ok++
		case rowFailed:
			failed++
		}
	}
	return ok, failed
}

// resultChip gives the outcome text and its color.
func (a *app) resultChip(op core.RenameOp) (string, ui.Color) {
	t := a.currentTheme().light
	if a.isDark() {
		t = a.currentTheme().dark
	}
	switch a.rowOutcome(op) {
	case rowFailed:
		return "失败", t.Danger
	case rowApplied:
		// 执行之后这一行的名字就是磁盘上的名字,"成功"是结果而不是状态;
		// 说"已更名"才能和上面那些还没执行的"将更名"分开。
		return "已更名", t.Success
	case rowSkipped:
		return "跳过", t.TextMuted
	case rowUnchanged:
		return "不变", t.TextMuted
	case rowCanceled:
		return "没算", t.TextMuted
	}
	return "将更名", t.Accent
}

// resultMark 是"没有文字时"结果列用的形状标记。
//
// 极窄的右栏收掉了状态词,只剩一个 7×7 的圆点。只靠颜色编码状态对
// 色觉障碍用户是读不出来的(红/绿是最常见的混淆对),而且灰度打印、
// 截图传阅这两种场景也会把颜色丢掉。形状在灰度下仍然可分,颜色退回
// 成第二层线索。
func resultMark(s rowState) (mark, label string) {
	switch s {
	case rowApplied:
		return "●", "已更名"
	case rowFailed:
		return "✕", "失败"
	case rowSkipped:
		return "–", "跳过"
	case rowUnchanged:
		return "○", "不变"
	case rowCanceled:
		// 空方块:和"不变"的圆、失败的叉都不同,灰度下也分得开。
		return "□", "没算"
	}
	return "→", "将更名"
}
