package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// catalogHasMore reports whether the catalog still has rows below the
// visible part, as the last frame laid it out: the fade at the bottom only
// shows then, so it means something instead of being decoration.
func (a *app) catalogHasMore() bool {
	return a.palScroll.MaxY > 0 && a.palScroll.Y < a.palScroll.MaxY-1
}

// ---- left pane: grouped catalog of named operations ----

// catalogSel 返回左栏目录里该高亮的那一条:当前选中步骤对应的功能。
//
// 派生而不是另存一份:两套高亮迟早会各说各话(见 catalogView 里的注释)。
// 选中项不存在、或者那一步不是从目录里加的(opID 为空)时返回空串,
// 目录里就一条都不亮——那正是实情:此刻没有哪条规则"正在被改"。
func (a *app) catalogSel() string {
	if a.stepSel < 0 || a.stepSel >= len(a.steps) {
		return ""
	}
	return a.steps[a.stepSel].opID
}

// groupHead 是左栏组标题的文本:箭头 + 组名 + 条数。
//
// 十来个组折起来时一屏只看得到十来个词:「编号」「日期」「高级」——用户没法
// 判断哪一组里有他要的东西,只能挨个展开。带上条数之后,「元数据(3)」和
// 「日期(1)」的重量一眼分得出来,想找"那条只有一个的"也有据可依。
//
// 箭头与组名之间用空格、组名与括号之间不留空格:中文括号紧跟名词是惯例,
// 而「▾ 替换(3)」比「▾ 替换 (3)」少一处要扫的空隙。
func groupHead(arrow, group string, n int) string {
	return fmt.Sprintf("%s %s(%d)", arrow, group, n)
}

// groupCount 数某个组在当前(可能被搜索过滤过的)结果里有几条。
//
// 数的是 shown 而不是 catalog:搜索时括号里的数字要跟着结果变,否则
// 「元数据(3)」在搜「标题」时仍然写 3,而下面只挂着一条——那比不带条数
// 更让人困惑。钉选组数的是钉了几个,不是 catalog 里有几条。
func (a *app) groupCount(shown []opDef, group string) int {
	if group == pinGroup {
		return len(a.pinnedEntries())
	}
	n := 0
	for _, d := range shown {
		if d.group == group {
			n++
		}
	}
	return n
}

func (a *app) catalogView(c *ui.Context) {
	t := c.Theme()
	// 过滤:几十项、十来个组正落在"需要搜索"的量级(Colborne 第 5 章专讲
	// 搜索)。输入框收 label / desc / 组名三处,任一命中即留下。
	shown := append([]opDef(nil), catalog...)
	if q := strings.ToLower(strings.TrimSpace(a.palQuery)); q != "" {
		shown = nil
		for _, d := range catalog {
			if catalogMatch(d, q) {
				shown = append(shown, d)
			}
		}
	} else {
		// 不搜索时按 stepGroups 的顺序排(用户找东西的频率),而不是
		// catalog 那个历史书写顺序——默认展开的正好是前两组,那两组
		// 必须是最高频的。
		rank := make(map[string]int, len(stepGroups))
		for i, g := range stepGroups {
			rank[g] = i
		}
		sort.SliceStable(shown, func(i, j int) bool {
			if ri, rj := rank[shown[i].group], rank[shown[j].group]; ri != rj {
				return ri < rj
			}
			return false
		})
	}
	var groups []string
	for _, d := range shown {
		if len(groups) == 0 || groups[len(groups)-1] != d.group {
			groups = append(groups, d.group)
		}
	}
	// 目录高亮跟着"当前选中的那一步"走,不再自己记一份"刚点了哪条"。
	//
	// 原来 palSel 与 stepSel 是两套状态:点步骤行换的是 stepSel,左栏
	// 却还停在很久以前加进来的那条上——两处高亮说着两件不同的事,用户
	// 没法从左边读出"我正在改的是哪条规则"。而"刚加进来的那条"本来就
	// 是选中项(加完 a.stepSel 指向新行),派生出来的结果一样,少一份
	// 要同步的状态。
	sel := a.catalogSel()
	// 钉住的条目另起一组放在最前,名字叫「常用」。
	//
	// 不把它们从原分组里搬走:一个条目可以同时在「常用」和「转换」里
	// 出现——用户钉它是因为常用,不是因为它改了归属。搬走会让原来那
	// 组少一条,熟悉位置的人反而找不到。
	// 搜索时不显示「常用」组:搜索的结果是一份"匹配了什么"的清单,
	// 钉住的条目已经在下面的分组里出现过,再置顶一份就成了同一个结果
	// 出现两次,看起来像两条不同的规则。
	filtering := strings.TrimSpace(a.palQuery) != ""
	if !filtering && len(a.pinnedEntries()) > 0 && len(groups) > 0 {
		groups = append([]string{pinGroup}, groups...)
	}
	// a hand-built list rather than ui.Sidebar: its internal scroll
	// container never received wheel events here, hiding the lower groups
	//
	// 左栏以前是"文档语法":内容直接铺在窗口底色上,没有容器;而中/右两栏
	// 是"卡片语法":圆角 + 投影 + 一阶更亮的底。同一屏里两套容器语言,读者
	// 要重新学一遍"这块区域的边界在哪"。视觉报告的讽刺点就在这——它建议
	// 靠"颜色层级"区分区块,不是再加竖线去对齐(那只会多一条要眼睛解析的线)。
	// 所以左栏也套一层同样的卡片:两侧同色(0.955)、中间最亮(0.990),
	// 一眼看出"中间是工作区、两侧是辅助"。
	pt := a.currentTheme().panes(a.isDark())
	ui.Column(c).Fill().Gap(8).Padding(10).Radius(14).Background(pt.right).Clip().
		Shadow(0, 2, 10, 0, pt.shadow).Disabled(a.busy).DimDisabled(false).Children(func() {
		// 栏头与中/右栏同构:一行 Row,标题靠左,不再用 Padding 去凑基线。
		// 栏头统一 MinHeight(34) + 垂直居中:三栏的标题就落在同一条基线上。
		// 不固定高度是因为右栏的工具栏在窄窗口下会折行,折了就该长高。
		paneHeader(c, "功能 · 点击加入步骤", nil)
		// 搜索框包一层 Row:有内容时右侧挂一颗 ×,点一下清空。Esc 也清,
		// 但鼠标用户得有个看得见的出口——"0 命中"是个死路,没有出口就
		// 只剩"猜是哪个字错了"。
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.palQuery).Placeholder("筛选功能…").Grow(1).Label("筛选功能")
			if strings.TrimSpace(a.palQuery) != "" {
				if softButton(c, "×", true).Radius(6).Label("清空搜索").Tooltip("清空搜索").Clicked() {
					a.palQuery = ""
					a.folded = nil
				}
			}
		})
		// TrackScroll 记住滚动位置:底缘渐隐只在真还有内容时出现,
		// 而这个判断要读它,不能靠猜。
		a.catRect = a.catScroll.Bounds(c)
		// FocusGroup:左栏这一整块只算一个 Tab 停留点,方向键在条目之间移动。
		// 以前每条规则 + 每个组标题各占一个停留点,三十多个条目下来 Tab
		// 要走四十多次才出得了左栏——文件列表排在那之后,键盘用户基本
		// 到不了。Tab 遍历本身是 mygo 内建的(ui/input.go 的 moveFocus),
		// 这里只是告诉它"这一堆是一个整体"。搜索框留在组外,自己是一个
		// 停留点。
		//
		// 数字不写死:catalog 条目数会变,写死的数字过一阵就又对不上了。
		ui.Scroll(c).Fill().TrackScroll(&a.palScroll).Bind(&a.catScroll).FocusGroup(ui.Vertical).Children(func() {
			if len(shown) == 0 {
				ui.Column(c).FillWidth().Gap(6).Padding(8, 10).Children(func() {
					ui.Text(c, "没有匹配「"+strings.TrimSpace(a.palQuery)+"」的功能").FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, "试试更短的关键词，或换个说法（如「改名」「后缀」）。").FontSize(12).TextColor(t.TextMuted)
					if softButton(c, "清空搜索", true).Radius(6).Clicked() {
						a.palQuery = ""
						a.folded = nil
					}
				})
			}
			for _, g := range groups {
				// 组标题本身就是折叠开关:全收起后一屏放得下,而且
				// 分组名("编号""元数据")比一长串规则名更好认。
				open := a.groupOpen(g, groups)
				arrow := "▾"
				if !open {
					arrow = "▸"
				}
				// 搜索期分组不可折叠:groupOpen 在搜索时一律返回 true(结果
				// 本来就少),但组标题仍是个可点按钮,点下去会往 a.folded 写
				// 一个"折叠"标记——界面因为 groupOpen 恒真毫无反应,状态却被
				// 写坏了。实测点「▾ 编号」后 folded=map[编号:true] 而界面不变。
				// 搜索期把它降成静态行,箭头也换成点,不再假装能点。
				if filtering {
					arrow = "·"
				}
				var head ui.Element
				if filtering {
					head = ui.Row(c).Fill().Padding(8, 0)
				} else {
					head = ui.ButtonBase(c).Fill().Radius(6).Padding(8, 0)
					if head.Hovered() {
						head.Background(t.SurfaceHover)
					}
				}
				label := groupHead(arrow, g, a.groupCount(shown, g))
				head.Children(func() {
					// FillWidth + Start:ButtonBase 默认把内容居中,而下面的条目
					// 全是左对齐。组标题居中、条目左对齐,两者左缘差了 50 多 DIP
					// (实测组标题文本 x=84.85,条目 x=32.00),扫下来像两组不相干
					// 的列表。组标题是条目的上级,它该和条目共用同一条左轴。
					ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).
						FillWidth().TextAlign(ui.Start).SingleLine()
				})
				if !filtering && head.Clicked() {
					if a.folded == nil {
						a.folded = map[string]bool{}
					}
					a.folded[g] = open
					a.persistFolded()
				}
				if !open {
					continue
				}
				items := shown
				if g == pinGroup {
					items = a.pinnedEntries()
				}
				for _, d := range items {
					if g != pinGroup && d.group != g {
						continue
					}
					selBg, selFg := a.selColors()
					// 上下各 2 的留白:条目之间要有缝,否则几十条挤成一片,
					// 眼睛没法判断一行到哪结束。悬停底色跟着长高,这也是
					// "可点区域比文字大"的一层。
					// Tooltip 挂在外层按钮上,不是里面那行文字。挂子元素时
					// 气泡只跟着鼠标走,键盘 Tab 到这一条、焦点环亮了,说明
					// 却永远不出现——整份目录的说明对键盘和读屏用户等于不存在
					// (实测条目 Description 为空)。
					// PaddingEnd 是给滚动条让位:目录一屏放不下,右端会浮一条竖滚动条,
					// 而滚动条压在所有内容之上——星标画到 x=206 就正好落在它的轨道里,
					// 点下去命中的是滚动条,星标根本按不动(实测 tt.Click 报
					// "covered by a scroll bar")。留出 10 让星标整颗都在轨道左边。
					// 这里不要加 .Label():条目的可访问名已经从里面的文字自动
					// 取到了,再挂一个同名 Label 会多出一个覆盖整行的标签节点,
					// tt.Find 就匹配到那一层(x 等于按钮左缘),而条目里的文字
					// 本来才是它的位置。
					// Gap(6):图标和中文名之间必须有缝。没有 gap 时「Y筛选文件」
					// 是贴在一起的,图标像文字的第一个笔画。
					item := ui.ButtonBase(c).Fill().Gap(6).Radius(6).Padding(2, 0).PaddingEnd(10).Tooltip(d.desc)
					pinned := a.isPinned(d.id)
					switch {
					case sel == d.id:
						item.Background(selBg)
					case item.Hovered():
						item.Background(t.SurfaceHover)
					}
					// 全部条目统一左对齐。原来"居中即流程控制"那套编码
					// 没有图例,而且中栏早就放弃了它(见 stepsView 的注释),
					// 同一条视觉规则出了左栏就失效——这类暗示比不暗示更糟。
					align := ui.Start
					item.Children(func() {
						// 图标走色彩管线:按分组类别色(与步骤行类别胶囊同源),
						// 选中时白——图标即类别指示,扫色即知
						if ic := opIcon(d.icon); ic != nil {
							ie := ui.Icon(c, ic).FontSize(14)
							if sel == d.id {
								ie.TextColor(selFg)
							} else {
								ie.TextColor(a.currentTheme().groupColorFor(d.group, a.isDark()))
							}
						}
						labelCol := ui.Color{}
						if sel == d.id {
							labelCol = selFg
						}
						// 说明走 Tooltip:目录要在一屏里放下几十条,每条占两行
						// 就只剩一半可见;悬停即得,和系统里其它按钮一致。
						txt := ui.Text(c, d.palName()).SingleLine().FillWidth().TextAlign(align)
						if labelCol.A != 0 {
							txt.TextColor(labelCol)
						}
						// 钉住的星标:平时不占地方,悬停这一行或已经钉住时才出现。
						// 曾经只有右键菜单能钉,而"常用"这个组只有钉过东西之后
						// 才存在——没钉过的人根本看不到这个功能,也就不会去右键
						// 试。星标只在需要时出现,扫视时目录仍是干净的一列。
						if pinned || item.Hovered() {
							a.pinStar(c, t, d.id, sel == d.id, selFg)
						}
					})
					// 右键菜单保留:星标要悬停才出现,右键是它的备份入口,
					// 也是唯一能解释"钉住是什么意思"的地方(菜单项文字)。
					item.ContextMenu(func(m *ui.Menu) {
						label := "钉到常用"
						if a.isPinned(d.id) {
							label = "取消钉住"
						}
						if m.Item(label).Chosen() {
							a.togglePin(d.id)
							a.settings.Pinned = a.pinned
							if err := SaveSettings(a.settings); err != nil {
								a.status = "钉住没能存下来：" + err.Error()
							}
						}
					})
					if item.Clicked() {
						// opens 是选择器入口(目前只有"自定义流程"),不直接
						// 加步骤:它把流程弹窗摊开,用户在那里挑完才落地。
						if d.opens != "" {
							a.openFlows()
							return
						}
						r := d.make()
						r.opID, r.opLabel, r.opDesc, r.opFlow, r.opGroup = d.id, d.label, d.desc, d.flow, d.group
						a.stepUID++
						r.opUID = a.stepUID
						a.steps = append(a.steps, r)
						a.stepSel = len(a.steps) - 1
						a.stepScrollTo = a.stepSel
						a.revealLeft = 8
					}
				}
			}
		})
	})
}

// pinGroup 是左栏顶部那个"常用"分组的名字。用一个不可能与真实分组
// 撞名的字符串:真实分组名都来自 catalog 的 group 字段(筛选/范围、
// 转换、编号……),不会有人取这个名字。
const pinGroup = "常用"

// pinnedEntries 按用户钉的顺序返回目录条目。id 在 catalog 里找不到时
// 跳过——设置是磁盘上的 JSON,可能来自删掉了某条规则的旧版本。
func (a *app) pinnedEntries() []opDef {
	out := make([]opDef, 0, len(a.pinned))
	for _, id := range a.pinned {
		if d, ok := opByID(id); ok {
			out = append(out, d)
		}
	}
	return out
}

// pinEntry 把一条目录条目钉到「常用」组末尾,已钉过就取消。
// 返回新的钉选列表,调用方负责存盘——设置写盘只在对话框与这里发生,
// 两处都要留痕。
// persistFolded 把当前的折叠状态写回设置文件。用户手一松就落盘,
// 与钉选一致——这一天里再打开软件,折起来的那几组还折着。
func (a *app) persistFolded() {
	a.settings.Folded = make(map[string]bool, len(a.folded))
	for k, v := range a.folded {
		a.settings.Folded[k] = v
	}
	a.noteSaveError("折叠状态", SaveSettings(a.settings))
}

func (a *app) togglePin(id string) {
	for i, v := range a.pinned {
		if v == id {
			a.pinned = append(a.pinned[:i], a.pinned[i+1:]...)
			return
		}
	}
	a.pinned = append(a.pinned, id)
}

// pinStar 画条目右端那颗钉选星标。
//
// 平时不出现,只有悬停这一行或它已经钉住时才画——目录要在一屏里放下
// 几十条,每行多一颗常驻的星等于给每一行都加一个可点区域,而钉住是
// 低频动作。已经钉住的必须一直看得见,否则用户找不到"取消钉住"。
//
// 星标是条目内部的一个按钮:mygo 的点击不会冒泡到外层,所以点星星不会
// 顺手把这条规则加进步骤(实测 outer=0 inner=1)。
func (a *app) pinStar(c *ui.Context, t *ui.Theme, id string, selected bool, selFg ui.Color) {
	glyph := "☆"
	label := "钉住"
	tip := "钉到「常用」组，以后不用每次翻目录"
	if a.isPinned(id) {
		glyph = "★"
		label = "取消钉住"
		tip = "已钉在「常用」组，点一下取消"
	}
	// Label 是给读屏的:星标画的是一个字形,没有名字时读屏只会念出 "☆"。
	// 它会被拼进外层条目的可访问名(读出来是"筛选文件 钉住"),所以这里
	// 只写动作,不再重复条目名。
	st := ui.ButtonBase(c).Shrink(0).Radius(6).Padding(0, 2).Label(label).Tooltip(tip)
	col := t.TextMuted
	if selected {
		col = selFg
	} else if a.isPinned(id) {
		col = t.Accent
	}
	if st.Hovered() && !selected {
		st.Background(t.SurfacePressed)
	}
	st.Children(func() {
		ui.Text(c, glyph).FontSize(12).TextColor(col)
	})
	if st.Clicked() {
		a.togglePin(id)
		a.settings.Pinned = a.pinned
		if err := SaveSettings(a.settings); err != nil {
			a.status = "钉住没能存下来：" + err.Error()
			return
		}
		if a.isPinned(id) {
			a.status = "已钉到「常用」组，左栏顶部就能找到"
		} else {
			a.status = "已取消钉住"
		}
	}
}

// isPinned reports whether the catalog entry id is in the 常用 group.
func (a *app) isPinned(id string) bool {
	for _, v := range a.pinned {
		if v == id {
			return true
		}
	}
	return false
}
