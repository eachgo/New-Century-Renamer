package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ncreamer/core"
)

// intentCards fills the empty middle column with four "what am I trying to
// do" cards. The catalog next door answers "which rule do I need" — 32
// entries, in pipeline vocabulary. Someone who just wants "歌手 - 歌名"
// should not have to work out that this means template=<META:artist> …
//
// Each card inserts a ready-made pipeline that stays editable, so this is a
// starting point and not a mode: there is no "wizard" to escape from.
func (a *app) intentCards(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Padding(2, 2).Children(func() {
			// 一句话说清这一屏的两个入口:左边的「功能」目录(answer "哪个规则")与
			// 下面的四张卡(answer "我想干什么")。以前这里分两句,一句在右栏又说
			// 一遍"先放文件还是先排步骤",同一件事说两遍反而像在教用户怎么做。
			ui.Text(c, "从左边挑选功能，或从下面的卡片选择预设好的").
				FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
			for _, in := range intents {
				// 卡片底与中栏底只差 0.005 的明度(0.995 vs 0.990),
				// 不加描边就看不出这里有几张卡——实测截图里它们像四行
				// 普通文字,点了才知道是按钮。
				//
				// ButtonBase 而不是 Column:空态里这四张卡是唯一的入口,
				// 用 Column 它们不进 Tab 序列(实测 0 站)、Enter 也按不动,
				// 键盘用户被挡在中栏外面。换成 ButtonBase 后能聚焦、能回车,
				// 鼠标路径的观感不变(内层 Column 照旧竖排两行)。
				// 底用带主题色的半透明叠层,不用 Border:描边是按钮的语言
				// (见 control_look.go),四张卡描上边就成了四颗大按钮。
				// 悬停把同一层加深,而不是换一条主色描边。
				// 底是"抬高一层的那个中性色",不掺主题色——掺了就会读成
				// 一颗淡底按钮(详见 control_look.go 的说明)。"能点"由
				// 悬停时亮起的主题色描边承担。
				ground := a.currentTheme().panes(a.isDark()).card
				card := ui.ButtonBase(c).FillWidth().Radius(10).Padding(8, 10).
					Background(ground).Border(1, cardBorder(t))
				if card.Hovered() {
					card = card.Border(1, cardBorderHover(t))
				}
				card.Label(in.label + "：" + in.desc)
				card.Children(func() {
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						ui.Text(c, in.label).FontSize(14).TextColor(t.Text).SingleLine()
						ui.Text(c, in.desc).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
					})
				})
				if card.Clicked() {
					a.addIntent(in)
				}
			}
		})
	})
}

// addIntent appends the intent's steps and selects the first one, so the
// detail form below is already showing something to tweak.
func (a *app) addIntent(in intent) {
	steps := in.build()
	if len(steps) == 0 {
		return
	}
	for i := range steps {
		a.stepUID++
		steps[i].opUID = a.stepUID
	}
	a.steps = append(a.steps, steps...)
	a.stepSel = len(a.steps) - len(steps)
	a.stepScrollTo = a.stepSel
	a.revealLeft = 8
	a.update()
}

// stepRangeBars returns, per step, the two fixed range-bar slots:
// [0] = left slot for the 筛选 range (seed complement), [1] = right slot for
// the 选取 range — filename and extension share the brand hue and differ in
// lightness, so a switch from 选取文件名 to 选取扩展名 shows as a value change
// (visible in grayscale too) instead of one continuous bar. A zero Color
// means the slot is off (transparent).
// Slots never move: at most two ranges can be open, each owning its place.
//
// 为什么是色条而不是文字:文字只能说明"这一行是什么范围",色条还能说明
// "范围持续到哪一行"——第 4 行设了"仅文件名"、第 12 行才"恢复整体",
// 中间每一行右边都有一条同色竖线连成一竖,一眼看出这 8 行都在范围内;
// 写成文字则每行都要读一遍,还占宽度。所以这里保留色条,另配图例。
func (a *app) stepRangeBars(dt *derivedTheme, dark bool) [][2]ui.Color {
	rp := dt.ranges(dark)
	out := make([][2]ui.Color, len(a.steps))
	filterOn := false
	scopeCol := ui.Color{} // zero = off
	for i := range a.steps {
		s := &a.steps[i]
		key, _ := kindByLabel[s.kind]
		switch key {
		case "filter":
			filterOn = true
		case "unfilter":
			filterOn = false
		case "scope":
			switch s.scopeSel {
			case "整体":
				scopeCol = ui.Color{}
			case "扩展名":
				scopeCol = rp.ext
			default: // 文件名
				scopeCol = rp.name
			}
		}
		if filterOn {
			out[i][0] = rp.filter
		}
		out[i][1] = scopeCol
	}
	return out
}

// rangeLegend 说明色条的含义——只列此刻真正生效的范围,没开的范围不占地方。
// 报告原本的批评是"色条没有图例",不是"色条错了":编码本身最省宽度,缺的
// 只是让它自解释。图例与色条同色同形(4px 竖条),看一次就能对上。
func (a *app) rangeLegend(c *ui.Context, t *ui.Theme, dt *derivedTheme) {
	bars := a.stepRangeBars(dt, t.Dark)
	rp := dt.ranges(t.Dark)
	var filt, name, ext bool
	for _, b := range bars {
		if b[0].A != 0 {
			filt = true
		}
		if b[1].A != 0 {
			if b[1] == rp.ext {
				ext = true
			} else {
				name = true
			}
		}
	}
	if !filt && !name && !ext {
		return
	}
	chip := func(col ui.Color, label string) {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(4).Height(13).Radius(4 / 2).Background(col)
			ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).SingleLine()
		})
	}
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "范围").FontSize(12).TextColor(t.TextMuted)
		if filt {
			chip(rp.filter, "筛选")
		}
		if name {
			chip(rp.name, "仅文件名")
		}
		if ext {
			chip(rp.ext, "仅扩展名")
		}
	})
}

// ---- middle pane: ordered task steps + selected step's detail ----

// undoStrips 画中栏顶部那两条"刚发生了什么、怎么退回去"的提示。
//
// 位置选在列表上方而不是底栏:动作的效果就发生在这一栏里(那一行不见了、
// 整条流水线被换掉了),退路的入口也该在同一个视线落点上。底栏已经承担
// 了"执行/撤销"这类全局动作,再塞一条局部撤销会让"哪个按钮撤销哪个
// 东西"变成要读文字才能分辨。
func (a *app) undoStrips(c *ui.Context, t *ui.Theme) {
	if last, ok := a.lastStepUndo(); ok && !a.undoDeleteExpired() {
		// 栈里多于一步时,条上要说出"还有几步",并给出"全部恢复":
		// 连删三下之后一步步点撤回,等于让用户把刚才的误操作再演一遍。
		label := fmt.Sprintf("已删除「%s」", last.step.opLabel)
		if n := len(a.stepUndo); n > 1 {
			label = fmt.Sprintf("已删除「%s」等 %d 步", last.step.opLabel, n)
		}
		ui.Row(c).FillWidth().Gap(8).Padding(8, 10).Radius(6).
			Background(t.SurfaceHover).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).
				FontSize(12).TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
			if n := len(a.stepUndo); n > 1 {
				if softButton(c, fmt.Sprintf("全部撤回（%d）", n), true).Radius(6).Clicked() {
					a.undoAllDeleted()
				}
			}
			if softButton(c, "撤回", true).Radius(6).Clicked() {
				a.undoDelete()
			}
		})
	} else if len(a.stepUndo) > 0 {
		// 过期的栈要在帧里清掉,否则它会在下一次删除之前一直占着
		// "有东西可撤回"这个状态。
		a.clearDeleted()
	}
	// 流程套用替换掉整条流水线时的撤回条。与删单步同一个位置、同一个
	// 时限:被换掉的是一整批,更该给一条明确的退路。
	if len(a.recoveredSteps) > 0 {
		if a.flowReplaceExpired() {
			a.recoveredSteps = nil
			a.recoveredAt = time.Time{}
		} else {
			ui.Row(c).FillWidth().Gap(8).Padding(8, 10).Radius(6).
				Background(t.SurfaceHover).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("已替换原来的 %d 步", len(a.recoveredSteps))).
					FontSize(12).TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
				if softButton(c, "撤回", true).Radius(6).Clicked() {
					a.undoFlowReplace()
				}
			})
		}
	}
}

func (a *app) stepsView(c *ui.Context) {
	t := c.Theme()
	if a.stepSel >= len(a.steps) {
		a.stepSel = len(a.steps) - 1
	}
	// 加到第 22 步时要把这一行滚进视野。列表本身不是滚动容器(它嵌在
	// stepsView 的 ui.Scroll 里,Grow(1) 的列表自认为全部可见),所以
	// ListState.ScrollIntoView 不起作用——得让那一行的元素自己向所有
	// 外层滚动容器申请露出来。
	// 多选开着、步骤却被删光了(或整批清掉):开关该自己退回关。
	// 否则栏头仍写着「完成」,批量条也还挂着,而一条可选的行都没有。
	if a.pickMode && len(a.steps) == 0 {
		a.pickMode = false
		a.chosen.Clear()
		a.confirmChosen = false
	}
	revealRow := -1
	if a.stepScrollTo >= 0 && a.revealLeft > 0 {
		revealRow = a.stepScrollTo
		a.revealLeft--
		if a.revealLeft == 0 {
			a.stepScrollTo = -1
		}
	}
	// 中间栏:核心工作区,浮得最高的一张白色圆角卡片(暗色下也比两侧亮一阶),
	// 压在基底之上;给它圆角 + 一层柔投影,像一张单独浮起的纸。
	pt := a.currentTheme().panes(a.isDark())
	ui.Column(c).Fill().Gap(8).Padding(10).Radius(14).Background(pt.mid).Clip().
		Shadow(0, 3, 14, 0, pt.shadow).Disabled(a.busy).DimDisabled(false).Children(func() {
		paneHeader(c, fmt.Sprintf("任务步骤（%d）", len(a.steps)), func() {
			// 流程入口放在栏头,和「多选」并列。以前它藏在左栏「高级」
			// 目录的最后一条(y≈1400,要滚到底)——而它是"整套做法"的
			// 入口,比"往管道里加一条规则"高一档,不该排在规则目录末尾。
			flowLabel := "流程"
			narrowFlow := a.splitM < 260
			if narrowFlow {
				flowLabel = "▤"
			}
			fb := softButton(c, flowLabel, true).Radius(6)
			if narrowFlow {
				fb = fb.Tooltip("流程：套用预设，或把当前步骤存成自己的流程")
			}
			if fb.Clicked() {
				a.openFlows()
			}
			// 触摸入口:点开后才显示行内勾选框(Ctrl+点击亦可)
			label := "多选"
			if a.pickMode {
				label = "完成"
			}
			narrowHead := a.splitM < 210
			if narrowHead {
				label = "⋯"
			}
			// 0 步时没有东西可勾,这颗按钮和「上移」一样按不动。开着多选
			// 再删光步骤的路径由 stepsView 开头的守卫生效。
			btn := softButton(c, label, len(a.steps) > 0)
			if narrowHead {
				btn = btn.Tooltip("多选：点开后在每步前面显示勾选框")
			}
			if btn.Clicked() {
				a.pickMode = !a.pickMode
				// 关掉开关 = 退出多选:选中集合一并清掉,勾选框与批量条
				// 随之消失。留着集合会让"开关是关的、多选却还在"。
				if !a.pickMode {
					a.chosen.Clear()
					// 多选关掉之后,"确认删除所选"这条待确认也没有归属了:
					// 再点一下工具栏的同名按钮不该删掉一批已经取消选择的步骤。
					a.confirmChosen = false
				}
			}
		})
		// 选中行自绘浅色底(Selection),不用 List 的深 Accent 绘制:
		// 选中时行内的彩色胶囊必须保持可读
		// 撤回条要在两个分支之上画:把最后一步删掉之后清单就空了,而
		// "刚删掉一步"恰恰是用户最需要退路的那一刻——把它留在 else 分支
		// 里,删光步骤的同时退路也一起消失。
		a.undoStrips(c, t)
		if len(a.steps) == 0 {
			a.intentCards(c)
		} else {
			// 不变量:选中集合只在多选开关打开时存在。开关关掉的地方
			// 已经清过一次,这里再兜一次——集合只要非空,勾选框与批量条
			// 就还有理由出现,而那时开关是关的。
			if !a.pickMode && a.chosen.Len() > 0 {
				a.chosen.Clear()
			}
			dt := a.currentTheme()
			bars := a.stepRangeBars(dt, t.Dark)
			// 单选随时可用;多选只在开关打开时接上。
			//
			// mygo 的 List 只要挂了 Selection,普通单击就会走 choose()——
			// 那是"清空整个集合、只留被点的那行"。于是开关关着的时候,
			// 随手点两行也会让 chosen 非空,而勾选框的显示条件里又有
			// "已经有选中项"这一条,屏幕上就冒出勾选框:开关看着是关的,
			// 多选却随时可用,这个开关等于没有。现在 Selection 只在
			// pickMode 为真时挂上,关掉开关 = 集合清空 + 退回单选,
			// 勾选框与批量条随之消失。
			a.stepList.Key = func(i int) any { return a.steps[i].opUID }
			a.stepList.Selected = &a.stepSel
			if a.pickMode {
				a.stepList.Selection = &a.chosen
			} else {
				a.stepList.Selection = nil
			}
			a.stepList.Reorder = func(rows []int, to int) {
				a.moveSteps(rows, to)
			}
			// 列表与详情共用同一条滚动轴:详情紧跟最后一行,不再钉在栏底。
			// 以前是"列表 Grow(1) 吃满高度 + 详情钉底",结果是 1 步时选中行
			// 与编辑器之间隔 290px 空白,12 步时第 8 行起被分隔线硬切——
			// 列表没有自己的可视边界,行被排进详情区地盘然后整行 Clip 掉。
			// 一行能放多少:中栏可以拖到只剩一百多 DIP,那时"编号 + 操作名 +
			// 参数胶囊 + 类别胶囊 + 色条 + 多选圆点"六段并排必然溢出,胶囊被
			// 切掉一半。按宽度分三档降级,先丢最不承载信息的:类别胶囊(颜色
			// 仍由行首色条表达)、参数胶囊、再是编号。
			rowW := a.splitM - 20
			showGroupChip, showSummary := rowW >= 300, rowW >= 210
			// 参数胶囊能占多宽:按行宽推算,而不是写死 150。
			// 行里还有编号(22)+间隔+操作名(最宽约 96)+类别胶囊(84)+
			// 色条与多选圆点,留给参数的大约是这些扣掉之后的余量。写死
			// 150 的后果是 README 截图里那个模板参数被截成
			// `<META:aut…`——行明明还有空位,胶囊却自己先认输了。
			chipMax := rowW - 22 - 6 - 100 - 12
			if showGroupChip {
				chipMax -= 90
			}
			// 不再用 120 当下限硬撑:下限一旦大于真实可用宽度,胶囊就会
			// 顶着类别胶囊和色条往右挤,省略号反而更早出现。宽窗口的
			// 余量来自 defaultSplitM(中栏跟着窗口变宽),不是来自这里。
			if chipMax < 60 {
				chipMax = 60
			}
			if chipMax > 320 {
				chipMax = 320
			}
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					// 图例:色条只在真有范围时出现,所以图例也只列此刻生效的那几种。
					// 报告原本说"色条没有图例、全应用找不到任何解释"——补的是这一句。
					a.rangeLegend(c, t, dt)
					ui.List(c, &a.stepList, len(a.steps), func(i int) {
						s := a.steps[i]
						cat := dt.groupColorFor(s.opGroup, a.isDark())
						// 行结构:编号 · 操作名 · 参数胶囊 · 类别胶囊 · 右缘两条范围色条。
						// 四套编码挤在 38px 里确实密,但它们各答一个不同的问题:
						// 参数=改什么,类别色=哪一类处理(靠色相分,不靠读字),
						// 范围色条=这条规则管到哪一行。报告批评的是"没有图例",
						// 所以补的是图例(stepsView 顶部),不是删掉编码。
						// 当前步骤与多选集合都高亮
						hot := i == a.stepSel || a.chosen.Has(s.opUID)
						// 横向内边距 10 而不是 6:下面参数卡片的标题与标签
						// 都在 x=258(栏内边距 10),而编号原来在 x=254,
						// 差 4 DIP——列表和它下面的编辑器看起来是两块拼的。
						row := ui.Column(c).Fill().Padding(8, 10).MinHeight(38).Radius(6)
						if hot {
							row.Background(t.Selection)
						}
						if i == revealRow {
							row.ScrollIntoView()
						}
						// 范围色条自绘:两槽固定——右槽=选取范围,左槽=筛选范围;
						// 未激活透明占位,槽位永不移动
						row.DrawOver(func(p *ui.Painter, r ui.Rect) {
							for k := 0; k < 2; k++ {
								col := bars[i][1-k] // [1] 右槽,[0] 左槽
								if col.A == 0 {
									continue
								}
								x := r.X + r.W - 4 - float32(k)*6
								p.Fill(ui.Rect{X: x, Y: r.Y, W: 4, H: r.H}, col, 0)
							}
							// 选中行左缘一条主色竖条。
							//
							// 行底色已经会变,但底色是"这一行被点亮"的整体感,
							// 在 38px 高的窄行里它和相邻行的差别很淡;而下面那张
							// 详情卡说的是"我正在改第几步",两者需要一个显式的
							// 连线。左缘竖条就是那条线:它指向的那一行,正是
							// 卡片里编辑的那一步。
							if i == a.stepSel {
								p.Fill(ui.Rect{X: r.X, Y: r.Y + 4, W: 3, H: r.H - 8}, t.Accent, 0)
							}
						})
						row.Children(func() {
							// 高亮行:mygo 会把选中行的文字染成强调色(浅),显式
							// 声明深色,不靠继承
							numCol, labCol := t.TextMuted, t.Text
							if hot {
								numCol, labCol = t.Text, t.Text
							}
							ui.Row(c).Gap(6).Children(func() {
								// 勾选框在最左、编号之前。以前它在行尾——类别胶囊、
								// 范围色条之后,读一行流程要在半路绕过它。移到前面
								// 之后,"[ ] 1. 操作名 参数 类别"读起来是一条直线。
								//
								// 槽位在"多选模式开着"或"已经有选中项"时恒占着,
								// 不管这一行选没选:否则勾选一行会让整行文字横移
								// 16 DIP,读流程时最刺眼的正是这种跳动。
								picked := a.chosen.Has(s.opUID)
								if a.pickMode {
									// 勾选框是控件:没勾时也走"能点"的主题色描边,
									// 不是中性灰(灰 = 按不动,见 control_look.go)。
									dotColor := liveBorder(t)
									if picked {
										dotColor = t.Accent
									}
									pick := ui.ButtonBase(c).Size(16, 16).Radius(6).Border(1, dotColor).Shrink(0)
									if picked {
										pick.Background(t.Accent)
									}
									pick.Label("选中第 " + strconv.Itoa(i+1) + " 步")
									pick.Children(func() {
										if picked {
											ui.Text(c, "✓").FontSize(12).TextColor(t.AccentText)
										}
									})
									if pick.Clicked() {
										if picked {
											a.chosen.Remove(s.opUID)
										} else {
											a.chosen.Add(s.opUID)
										}
									}
								}
								ui.Text(c, fmt.Sprintf("%d.", i+1)).FontSize(12).TextColor(numCol).Width(22).TextAlign(ui.End)
								// 出错的那一步在列表里就要看得出来:只在右栏顶部
								// 说"第 2 步有问题",用户还得回列表数到第二行。
								if i == a.previewErrStep && a.previewErr != "" {
									ui.Text(c, "⚠").FontSize(12).TextColor(t.Danger).Shrink(0).
										Tooltip("这一步有问题：" + a.previewErr)
								}
								// 全部步骤统一左对齐(设计书:不要在同一列表里混用对齐);
								// 流程控制靠类别胶囊 + 范围色条区分,不再靠居中
								if s.opFlow {
									ui.Row(c).Fill().Gap(6).Children(func() {
										// Shrink(0):操作名不参与压缩,要压缩就让后面的参数
										// 胶囊去省略。以前没有它,"追加序号"会被挤成"追…"、
										// "AI 按内容命名"挤成"AI…"——名字比参数重要。
										ui.Text(c, s.opLabel).FontSize(12).Bold().TextColor(labCol).SingleLine().Shrink(0)
										if v := s.summary(); v != "" && showSummary {
											// SingleLine 才能让 Ellipsis 生效,否则长参数会折成两行撑高行。
											// Shrink(1):行宽不够时让胶囊让步,而不是把操作名挤没。
											ui.Text(c, v).FontSize(12).Padding(2, 8).Radius(6).MaxWidth(chipMax).SingleLine().Shrink(1).Ellipsis("…").
												Background(cat.Alpha(0.16)).TextColor(t.Text).Tooltip(v)
										}
									})
								} else {
									ui.Row(c).Fill().Gap(6).Children(func() {
										ui.Text(c, s.opLabel).FontSize(12).Bold().TextColor(labCol).SingleLine().Shrink(0)
										if v := s.summary(); v != "" && v != s.opLabel && showSummary {
											// 同上:一行 + 可省略,长参数不撑高这一行。
											ui.Text(c, v).FontSize(12).Padding(2, 8).Radius(6).MaxWidth(chipMax).SingleLine().Shrink(1).Ellipsis("…").
												Background(cat.Alpha(0.16)).TextColor(t.Text).Tooltip(v)
										}
									})
								}
								// 胶囊区:固定宽度单独管理,行内不再被挤。
								// 窄栏下整列收起——类别颜色由行尾色条与行底色承担,
								// 挤着画只会把操作名压没。
								if showGroupChip {
									catBg, catFg := chipTones(cat, a.isDark())
									ui.Row(c).Width(84).Gap(4).Children(func() {
										ui.Spacer(c)
										// 连续同类别:胶囊退化为同色圆点,换组才显示文字
										if i > 0 && a.steps[i-1].opGroup == s.opGroup {
											ui.Box(c).Size(9, 9).Background(catFg)
										} else {
											ui.Text(c, s.opGroup).FontSize(12).Padding(2, 8).Radius(6).
												Background(catBg).TextColor(catFg)
										}
									})
								}
								// 色条保留区:两条竖线永远画在这里,不压胶囊
								ui.Box(c).Width(12)
							})
						})
					}).Gap(0) // 行相接,范围竖线连续;行距由行内 Padding 提供
				})
			})
			// 选中步骤的参数悬浮在中栏下方,是一张压在列表上的小卡片。
			// 以前它接在列表最后一行之后、跟着整块一起滚:列表长的时候要
			// 滚到底才看得见,短的时候又和选中行隔着大半个空屏。它编辑的
			// 永远是"当前选中的那一步",所以位置也该固定,不跟着列表跑。
			if a.stepSel >= 0 && a.stepSel < len(a.steps) {
				r := &a.steps[a.stepSel]
				// 矮窗口(900×480)下中栏只有 260 高,详情不限高就会把底部的
				// 上移/删除/复制顶出可视区。做法是参数区自己滚、按钮钉在
				// 卡片底部:参数可以滚,按钮必须一直在。
				_, paneH := c.Size()
				ui.Column(c).FillWidth().Gap(6).Padding(8, 10).Radius(10).
					MaxHeight(paneH * 0.45).
					Background(dt.panes(a.isDark()).card).Children(func() {
					// 首行先报位置:「第 3 步 / 共 7 步」。
					//
					// 卡片浮在列表下方,它编辑的永远是"当前选中的那一步",
					// 但卡片自己不说这件事——列表滚到中段时,读者得回头
					// 数一遍才能确认自己改的是第几步。参数改错一项的代价
					// 是整批文件名,这一步不该靠数。
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf("第 %d 步 / 共 %d 步", a.stepSel+1, len(a.steps))).
							FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
						ui.Text(c, r.opLabel).Bold().SingleLine().Shrink(1).Ellipsis("…")
						if a.previewErrStep == a.stepSel && a.previewErr != "" {
							ui.Text(c, "有问题").FontSize(12).Padding(1, 8).Radius(6).
								Background(t.Danger.Alpha(0.15)).TextColor(t.Danger).Shrink(0)
						}
					})
					if r.opDesc != "" {
						ui.Text(c, r.opDesc).FontSize(12).TextColor(t.TextMuted)
					}
					// AI 步骤没配 Key 时,先在这里说清楚。
					//
					// 「AI 按内容命名」本质是一条 template 规则,参数面板里
					// 只有模板文本——第一次用的人看到的是「<AI:根据文件内容
					// 起一个简短的名字><.EXT>」,既看不出这是要联网的,也看
					// 不出缺什么。等到点「执行更名」才发现整列变红,那时他
					// 已经对着这段模板猜了半天。
					//
					// 所以:模板里出现 <AI: 且没有可用 Key,就在卡片顶部
					// 直接给一条提示 + 一个「去配置」入口。配好之后这条
					// 自然消失,不需要用户再去别处确认状态。
					if strings.Contains(r.tpl, "<AI:") && !core.AIConfigured() {
						ui.Row(c).FillWidth().Gap(8).Padding(8, 8).Radius(6).
							Background(t.Danger.Alpha(0.10)).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "这一步要调用 AI 接口，但还没填 API Key。").
								FontSize(12).TextColor(t.Danger).Grow(1).SingleLine().Ellipsis("…")
							if softButton(c, "去配置", true).Radius(6).Clicked() {
								a.openSettings()
							}
						})
					}
					// 参数表单要知道自己实际有多宽:中栏的分隔缝可以一路拖到
					// 几乎关闭,固定 96 的标签加上控件在那种宽度下会顶出栏外。
					// 减去卡片左右各 10 的内边距,再留出滚动条的余量。
					formW := a.splitM - 20 - 12
					bad := a.previewErrStep == a.stepSel && a.previewErr != ""
					if bad {
						// 就地报错:把 core 的完整原因摆在参数正上方,而不是
						// 让用户去右栏顶部那行小字里找。previewErr 已经翻成
						// "第 N 步「名称」：…"的人话(见 specErrText)。
						ui.Text(c, a.previewErr).FontSize(12).TextColor(t.Danger).MaxLines(2)
					}
					ui.Scroll(c).Grow(1).Children(func() { r.paramsEditor(c, t, formW, bad, a.previewErr) })
					// Wrap:中栏拖窄时四个按钮横排必然出界,"复制"会被卡片
					// 右缘裁掉一半。宁可换行,也不能让按钮消失。
					ui.Row(c).Gap(8).Wrap().Children(func() {
						if plainButton(c, "上移", a.stepSel > 0).Tooltip(shortcutTip("Alt+↑")).Clicked() {
							a.swapSteps(a.stepSel-1, a.stepSel)
						}
						if plainButton(c, "下移", a.stepSel < len(a.steps)-1).Tooltip(shortcutTip("Alt+↓")).Clicked() {
							a.swapSteps(a.stepSel, a.stepSel+1)
						}
						// 删除单步不需要二次确认:它删的是"管道里的一条",
						// 不是磁盘上的文件,而且删完立刻在列表上方给出
						// 「已删除「X」 撤回」。以前它和"清空列表"共用
						// 同一套红按钮 + 两次点击,把两种不同量级的动作
						// 说成一样重——用久了人会形成"看到红就点第二下"
						// 的肌肉记忆,那时确认框已经不再拦任何东西。
						// 真正不可逆的两个(撤销、清空列表)仍然保留确认。
						if dangerButton(c, "删除", true).Tooltip(shortcutTip("Delete")).Clicked() {
							a.deleteStep(a.stepSel)
						}
						if softButton(c, "复制", true).Tooltip(shortcutTip("Ctrl+D")).Clicked() {
							a.duplicateStep(a.stepSel)
						}
					})
				})
			}
		}
		// 多选时的批量操作,跟着开关走。
		//
		// 条件里原来还有"或已有选中项"这一条兜底,但那条兜底本身就是
		// bug 的一半:选中项只可能在开关开着时产生,关掉开关又不清空,
		// 屏幕就留下一条没有归属的批量条。现在关开关必清集合,兜底
		// 不再需要——留着它只会掩盖"关不干净"。
		if a.pickMode {
			n := a.chosen.Len()
			ui.Box(c).FillWidth().Height(1).Background(a.currentTheme().panes(a.isDark()).outline)
			// 标签独占一行、按钮成组:挤在一行里时"删除所选"会被
			// Wrap 甩到第二行单独一个,看着像排版出错而不是分组。
			ui.Text(c, fmt.Sprintf("已选 %d 步", n)).Bold().SingleLine()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				// 全选/反选:步骤多起来之后,一个个点比拖一次还慢,而"删掉
				// 中间那几步"通常等于"留下两头"——先全选再点掉不要的,比
				// 逐个勾更接近人想做的事。
				if plainButton(c, "全选", n < len(a.steps)).Clicked() {
					for _, st := range a.steps {
						a.chosen.Add(st.opUID)
					}
				}
				if plainButton(c, "反选", len(a.steps) > 0).Clicked() {
					for _, st := range a.steps {
						if a.chosen.Has(st.opUID) {
							a.chosen.Remove(st.opUID)
						} else {
							a.chosen.Add(st.opUID)
						}
					}
				}
				if plainButton(c, "全不选", n > 0).Clicked() {
					a.chosen.Clear()
				}
				// 批量删除同样是"丢东西",和单步删除、清空列表共用一套语言
				if a.confirmChosen && a.confirmStale() {
					a.dropConfirm()
				}
				if a.confirmChosen {
					confirm := ui.ButtonBase(c).Radius(6).Padding(8, 12).Background(t.Danger).TextColor(ui.RGB(255, 255, 255))
					confirm.Children(func() { ui.Text(c, "确认删除所选?").SingleLine() })
					if confirm.Clicked() {
						a.deleteChosen()
						a.dropConfirm()
					}
				} else if dangerButton(c, "删除所选", n > 0).Clicked() {
					a.armConfirm("chosen")
				}
			})
		}
	})
}

// moveSteps is the List's Reorder callback: the user dragged rows (the
// multi-selection, or a single row) to before index to.
func (a *app) moveSteps(rows []int, to int) {
	sort.Ints(rows)
	moved := make([]guiRule, 0, len(rows))
	kept := make([]guiRule, 0, len(a.steps))
	shift := 0
	isDragged := map[int]bool{}
	for _, r := range rows {
		isDragged[r] = true
	}
	for i, s := range a.steps {
		if isDragged[i] {
			moved = append(moved, s)
			if i < to {
				shift++
			}
			continue
		}
		kept = append(kept, s)
	}
	at := to - shift
	if at < 0 {
		at = 0
	}
	if at > len(kept) {
		at = len(kept)
	}
	out := append(kept[:at:at], moved...)
	out = append(out, kept[at:]...)
	a.steps = out
}

// swapSteps 交换第 i 步与第 j 步。
// 选中必须跟着"那一步"走,而不是跟着"那个位置":把第 2 步上移之后
// 还停在第 2 行,用户再点一次"上移"动的就是原来第 1 步了。
func (a *app) swapSteps(i, j int) {
	if i < 0 || j < 0 || i >= len(a.steps) || j >= len(a.steps) {
		return
	}
	a.steps[i], a.steps[j] = a.steps[j], a.steps[i]
	switch a.stepSel {
	case i:
		a.stepSel = j
	case j:
		a.stepSel = i
	}
	// Alt+↑↓ 动的是管道顺序,不是"选中上一个/下一个"——这两个语义在别的
	// 软件里常落在同一组键上,误按一次就会静默改掉执行顺序(预览会跟着变,
	// 但预览变了不等于用户知道是自己按出来的)。所以每次交换都在底栏
	// 说一句,让"我按错了"当场可见,而不是等到执行完才发现顺序不对。
	if a.stepSel >= 0 && a.stepSel < len(a.steps) {
		a.status = fmt.Sprintf("「%s」移到第 %d 位", a.steps[a.stepSel].opLabel, a.stepSel+1)
	}
}

// stepUndo 是撤回栈里的一项:被拿掉的那一步、它原来的位置、以及删除时刻。
//
// 位置必须跟着一起存:撤回的意义是"放回原处",不是"接到末尾"。删掉
// 管道中间那一步之后,末尾已经不是它该待的地方了。
type stepUndo struct {
	step guiRule
	idx  int
	at   time.Time
}

// pushStepUndo 把一步压进撤回栈。
func (a *app) pushStepUndo(st guiRule, idx int) {
	a.stepUndo = append(a.stepUndo, stepUndo{step: st, idx: idx, at: time.Now()})
}

// lastStepUndo 取栈顶(最近一次删除)。ok=false 表示栈空。
func (a *app) lastStepUndo() (stepUndo, bool) {
	if len(a.stepUndo) == 0 {
		return stepUndo{}, false
	}
	return a.stepUndo[len(a.stepUndo)-1], true
}

// deleteStep 删掉第 i 步,并把它压进撤回栈。
//
// 鼠标的「删除」和键盘的 Delete 走同一条路——两条路径各写一遍,迟早
// 会长歪。删除本身不再需要二次确认(见 stepUndo 的注释),所以这里
// 必须留下足够的信息把它原样放回去:内容、位置、以及选中哪一行。
func (a *app) deleteStep(i int) {
	if i < 0 || i >= len(a.steps) {
		return
	}
	st := a.steps[i]
	a.pushStepUndo(st, i)
	a.steps = append(a.steps[:i], a.steps[i+1:]...)
	// 多选集合里如果正好有这一步,它现在指向一个不存在的 uid:
	// 批量条的计数会多算一个,「删除所选」按下去也少删一条。
	a.chosen.Remove(st.opUID)
	if a.stepSel >= len(a.steps) {
		a.stepSel = len(a.steps) - 1
	}
	if n := len(a.stepUndo); n > 1 {
		a.status = fmt.Sprintf("已删除「%s」，连这次共 %d 步可以撤回", st.opLabel, n)
	} else {
		a.status = fmt.Sprintf("已删除「%s」，可以撤回", st.opLabel)
	}
	// 界面只在有事件时重画。撤回条要在几秒后自己消失,而用户删完
	// 通常就撒手了——没有事件,那条就会一直挂在屏幕上。
	a.scheduleUndoExpiry()
}

// deleteChosen 删掉多选的每一步,并把它们全部压进撤回栈。
//
// 批量删除原来是一条死路:31 步里点错两个勾,删完没有任何退路。既然
// 单步删除可以撤回,批量删除更该可以——被一次拿掉的东西更多。
func (a *app) deleteChosen() {
	if a.chosen.Len() == 0 {
		return
	}
	drop := map[int]bool{}
	for uid := range a.chosen.All() {
		drop[uid] = true
	}
	// 先记下每个被删项的原下标,压栈时按下标**降序**:撤回是从栈顶往回
	// 放的(后删的先归位),降序压进去正好让下标小的先归位。删 [B,C] 时
	// 先插回 B 再插回 C 才得到 [A,B,C,D];反过来的话 C 先落位,插入 B
	// 又把它顶到后面去,恢复出来是 [A,B,D,C]。
	var dropped []stepUndo
	kept := make([]guiRule, 0, len(a.steps))
	for i, s := range a.steps {
		if drop[s.opUID] {
			dropped = append(dropped, stepUndo{step: s, idx: i, at: time.Now()})
			continue
		}
		kept = append(kept, s)
	}
	for i := len(dropped) - 1; i >= 0; i-- {
		a.stepUndo = append(a.stepUndo, dropped[i])
	}
	n := len(a.steps) - len(kept)
	a.steps = kept
	a.chosen.Clear()
	if a.stepSel >= len(a.steps) {
		a.stepSel = len(a.steps) - 1
	}
	if n == 0 {
		a.status = "没有选中任何步骤"
		return
	}
	a.status = fmt.Sprintf("已删除 %d 个步骤，可以撤回", n)
	a.scheduleUndoExpiry()
}

// undoDelete 把栈顶那一步放回原位并选中它。
func (a *app) undoDelete() {
	last, ok := a.lastStepUndo()
	if !ok {
		return
	}
	a.stepUndo = a.stepUndo[:len(a.stepUndo)-1]
	a.restoreStep(last)
	a.status = fmt.Sprintf("已恢复「%s」", last.step.opLabel)
	if n := len(a.stepUndo); n > 0 {
		a.status += fmt.Sprintf("，还有 %d 步可以撤回", n)
	}
}

// undoAllDeleted 把撤回栈里的每一步都放回去。
//
// 从栈顶往回放:栈顶是最后删的、下标最大,先归位它,前面那些的下标
// 才仍然指向它们原来的位置。
func (a *app) undoAllDeleted() {
	if len(a.stepUndo) == 0 {
		return
	}
	n := len(a.stepUndo)
	for len(a.stepUndo) > 0 {
		last := a.stepUndo[len(a.stepUndo)-1]
		a.stepUndo = a.stepUndo[:len(a.stepUndo)-1]
		a.restoreStep(last)
	}
	a.status = fmt.Sprintf("已恢复 %d 步", n)
}

// restoreStep 把一项撤回内容插回它原来的位置并选中它。
func (a *app) restoreStep(u stepUndo) {
	i := u.idx
	if i < 0 {
		i = 0
	}
	if i > len(a.steps) {
		i = len(a.steps)
	}
	a.steps = append(a.steps, guiRule{})
	copy(a.steps[i+1:], a.steps[i:])
	a.steps[i] = u.step
	a.stepSel = i
	a.stepScrollTo = i
	a.revealLeft = 8
}

// focusStep 把某一步选中并滚进视野,让右侧编辑器直接对着它。
//
// 「去修这一步」要的是"人已经站在那个编辑器前面",不是"列表里多亮了一
// 行":中栏可能滚到别处去了,选中却看不见。
func (a *app) focusStep(i int) {
	if i < 0 || i >= len(a.steps) {
		return
	}
	a.stepSel = i
	a.stepScrollTo = i
	a.revealLeft = 8
	a.status = fmt.Sprintf("已选中第 %d 步，右边可以改参数", i+1)
}

// clearDeleted 清空撤回栈。
func (a *app) clearDeleted() { a.stepUndo = nil }

// duplicateStep 复制第 i 步到列表末尾并选中它。
// 鼠标的「复制」和 Ctrl+D 走同一条路——两条路径各写一遍,迟早会长歪。
func (a *app) duplicateStep(i int) {
	if i < 0 || i >= len(a.steps) {
		return
	}
	cp := a.steps[i]
	a.stepUID++
	cp.opUID = a.stepUID
	a.steps = append(a.steps, cp)
	a.stepSel = len(a.steps) - 1
	a.stepScrollTo = a.stepSel
	a.revealLeft = 8
}
