package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ncreamer/core"
)

// dropZoneDash 是虚线拖放区的边框色。t.Border 直接压在卡片底上只有 2.4:1,
// 低于 WCAG 对非文本界面元素要求的 3:1——而这个框是空态里唯一的落点提示,
// 淡到看不见就等于没画。往文字色方向混一点,让它一眼能看出来,又不抢标题的黑。
func dropZoneDash(t *ui.Theme) ui.Color {
	return t.Border.Mix(t.Text, 0.35)
}

// dropZone 是右栏的空态:一个落点提示 + 一个真正的"添加文件…"大按钮。
//
// 以前这里是两行居中灰字,写着"把文件拖进窗口"。两个问题:
//  1. 整窗都能接文件(Window.OnFileDrop),于是"拖到哪儿"没有视觉答案——
//     用户拖到半路不知道松手会发生什么,也不会为了试而真去松手。
//  2. 空态里最该点的"添加文件…"只是工具栏上一个 14px 的次要按钮,而正文
//     区那两行字反而更像装饰。
//
// 现在把落点画出来,但只在真的拖着文件时才画:平时就摆一个虚线框,等于把
// "可以往这儿拖"说成"你正在往这儿拖"——虚线框在桌面软件里的含义是"松手
// 落在这里",一个常驻的虚线框没有落点可言,只是装饰。
//
// over 有两个来源:框自己的 FileDragOver(指针就在框上),和窗口根节点的
// (指针在窗口的任何地方)。后者见 view() 里根节点的注释:mygo 没有窗口级
// 的"文件悬停"事件,只能靠一个覆盖整窗的元素每帧被问一次。
func (a *app) dropZone(c *ui.Context, availW float32) {
	t := c.Theme()
	pt := a.currentTheme().panes(a.isDark())
	// 右栏能拖到只剩一百多 DIP:那时两行说明会把框撑得比内容还高,大号
	// 按钮也放不下并排的第二个。窄了就只留标题和主按钮,其余收进 Tooltip。
	narrow := availW < 240
	dash := dropZoneDash(t)
	// 顺序有讲究:DroppedFiles 只在"收到文件的那一帧"返回路径,所以必须
	// 每帧无条件调用(它同时把这一帧的落点登记成接文件的元素)。
	zone := ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(20).Radius(14)
	if paths := zone.DroppedFiles(); len(paths) > 0 {
		// 拖放是在构建这一帧的途中发现的,当场 append 会让正在逐行构建的
		// 列表长度对不上,所以排到下一帧开头再加。
		a.queueDrop(paths...)
	}
	over := zone.FileDragOver() || a.dragOver
	// 平时留一圈透明边框:尺寸按 border box 算,边框一直占着那 1px,
	// 拖拽时换成虚线就不会让框里的内容跳一下。
	if over {
		zone = zone.Background(t.Accent.Alpha(0.08)).Border(1, dash).BorderStyle(ui.BorderDashed)
	} else {
		zone = zone.Background(pt.card).Border(1, ui.Color{})
	}
	zone.Children(func() {
		// 空态给一张插图:纯文字的空白区读起来像"这里什么都没有",
		// 而一张说明"能放什么"的图在同一个位置回答"我该干什么"。
		// 图标用 currentColor 描边,跟着弱化文字色走,不抢标题。
		if !narrow {
			ui.Icon(c, dropIllus()).FontSize(48).TextColor(t.TextMuted.Alpha(0.75))
		}
		title := "把文件或文件夹拖到这里"
		if over {
			title = "松开就加进来"
		}
		ui.Text(c, title).FontSize(18).Bold().TextColor(t.Text).SingleLine()
		if !narrow {
			// 标题和两个按钮之间只留一个"或":按钮本身已经写清是什么,
			// 再补一句"也可以点下面的按钮挑"等于替用户读按钮。
			ui.Text(c, "或").FontSize(12).TextColor(t.TextMuted)
		}
		ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Padding(4, 0).Children(func() {
			// 大号:空态里这是唯一的主动作,不该和工具栏里那些次要按钮同尺寸。
			//
			// 实心主色而不是 14% 淡底:空态是"还没开始"的屏幕,唯一的主
			// 动作必须是这一屏最重的东西。淡底按钮和工具栏里的次要按钮
			// 长得几乎一样,用户扫一眼分不出该点哪个。字色用 AccentText
			// (随主色深浅自动取黑或白),不用 accentInk——后者是给淡底用的。
			add := ui.ButtonBase(c).Radius(10).Padding(10, 20).TextColor(t.AccentText).
				Background(t.Accent)
			if add.Hovered() {
				add = add.Background(t.AccentHover)
			}
			add.Children(func() { ui.Text(c, "添加文件…").FontSize(14).SingleLine() })
			if add.Clicked() {
				a.startAddFilesDialog()
			}
			if !narrow {
				// 拖文件夹能成,挑文件夹却只能挑文件,那条路等于没走通。
				folder := frameButton(c, "添加文件夹…", true)
				if folder.Clicked() {
					a.startAddFolderDialog()
				}
			}
		})
		if !narrow {
			ui.Text(c, "以文件夹拖入的会自动分为一组").
				FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// previewErrBanner 是"一个名字都算不出来"的那条红条。
//
// 有文件时它在列表上方;没有文件时它也得在——空清单 + 非法正则时,
// 用户正在搭管道,还没有结果可看,错误提示不能只落在最左下角那行
// 灰字上(实测那里的颜色是 (113,113,122),和普通状态一模一样)。
func (a *app) previewErrBanner(c *ui.Context, t *ui.Theme) {
	if a.previewErr == "" {
		return
	}
	ui.Row(c).FillWidth().Gap(6).Padding(4, 8).Radius(6).
		Background(t.Danger.Alpha(0.14)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "预览算不出来").FontSize(12).TextColor(t.Danger).Shrink(0)
		ui.Spacer(c)
		ui.Text(c, a.previewErr).FontSize(12).TextColor(t.Danger).MaxWidth(280).
			SingleLine().Ellipsis("…").Tooltip(a.previewErr)
		// 知道是哪一步写坏了,就直接把人送到那一步的编辑器:
		// 光说"第 3 步有问题",用户还得回列表里数到第三行。
		if a.previewErrStep >= 0 && a.previewErrStep < len(a.steps) {
			if softButton(c, "去修这一步", true).Radius(6).
				Tooltip("选中出问题的那一步，右边就是它的参数").Clicked() {
				a.focusStep(a.previewErrStep)
			}
		}
	})
}

// startFlash 让刚改名的行亮一下再淡出。界面只在有事件时重画,所以
// 这里自己排几次重画——不排的话高亮会停在第一帧上永远不淡出。
func (a *app) startFlash() {
	until := time.Now().Add(flashDuration)
	a.flashUntil = until
	// 结束时刻按值带进后台:worker 读 a.flashUntil 会与 UI 线程改它撞车,
	// 而它需要的只是"什么时候停"。
	go func(until time.Time) {
		for time.Now().Before(until) {
			time.Sleep(flashStep)
			a.update()
		}
		a.update()
	}(until)
}

// flashAlpha 是这一帧高亮的强度:从 1 线性淡到 0,过了时间就是 0。
func (a *app) flashAlpha() float32 {
	if a.flashUntil.IsZero() {
		return 0
	}
	left := time.Until(a.flashUntil)
	if left <= 0 {
		return 0
	}
	return float32(left) / float32(flashDuration)
}

const (
	rowPending   rowState = iota // 还没执行,等着改名
	rowApplied                   // 这一轮真的改了
	rowFailed                    // 这一轮失败了,原因在 op.Err
	rowSkipped                   // 执行过了,但这一行没动
	rowUnchanged                 // 名字本来就没变,不需要处理
	rowCanceled                  // 用户按了「停止」,这个名字还没算出来
)

func (a *app) filesView(c *ui.Context) {
	t := c.Theme()
	// 右栏自己有多宽:分隔缝能一路拖到几乎关闭,那时元数据行的三颗
	// 胶囊并排必然折行。外层 splitPanes 减两侧 8 的内边距与 10 的缝,
	// 内层 splitPanesInset 再减中栏与另一条 10 的缝。
	winW, _ := c.Size()
	rightW := winW - 2*8 - 10 - a.splitL - 10 - a.splitM
	innerW := rightW - 20 // 卡片左右各 10 的内边距
	// 结果列要 64 DIP 加 8 的间隔,再留给名字组至少一百:低于这条线
	// 就把结果词换成 Tooltip,只留状态点(实测 194 DIP 时"将更名"被
	// 挤到视口外,只剩 9.9 DIP 宽的一截)。
	showResultText := innerW >= 200
	// 只剩状态点时那一列不需要 64:还占 64 的话,极窄的右栏里名字组
	// 只剩几个像素,连「…」都画不出来。收窄到"一个形状标记的宽度"。
	//
	// 圆点只要 7 DIP,字形标记(→ ✕ ● ○ □ –)却要 10 以上:写死圆点
	// 的宽度,窄栏下唯一的状态线索就被压没了。
	resultW := resultColW
	if !showResultText {
		// 窄栏里这一列只放一个字形标记。宽度按字形实际量出来的走,不写
		// 常数:同一串「→」在 Windows 上是 12.08 DIP、Linux 的字体度量
		// 更宽,macOS 又不同。写死 14 时箭头被压到 0.89 DIP(Linux 上
		// 直接是 0)——窄栏下唯一的状态线索就这么没了。量最宽的那个
		// 标记(✕ 与 □ 通常比 → 宽),再加 4 DIP 余量给 Gap。
		resultW = 20
		for _, m := range []string{"→", "✕", "●", "○", "□", "–"} {
			w, _ := c.MeasureText(0, ui.Span{Text: m, Size: 12})
			if w+4 > resultW {
				resultW = w + 4
			}
		}
	}
	// 结果列在右缘,离名字有几百像素:扫"这个名字对不对"的时候,眼睛
	// 不会往那儿走。宽到一定程度就在名字后面补一颗同色的点——它是结果
	// 列的色彩回声,不是第二套状态,颜色永远和右边那一颗一样。
	//
	// 窄的时候不要:右栏一窄,结果列本来就贴在名字右边十几像素,再补
	// 一颗就成了同一个圆点画两遍。
	showEcho := innerW >= 320
	// 右边栏:结果空间,浮在基底之上的一张浅卡片(比中栏低一阶),也是圆角。
	pt := a.currentTheme().panes(a.isDark())
	ui.Column(c).Fill().Gap(8).Padding(10).Radius(14).Background(pt.right).Clip().
		Shadow(0, 2, 10, 0, pt.shadow).Disabled(a.busy).DimDisabled(false).Children(func() {
		// ① 工具栏(吸顶,固定在右栏顶部):这里的动作都是"对文件列表本身"的操作——
		// 添加、导出、清空。用次要的 Tonal / 危险样式,不跟右下角的主操作抢。
		// 外层只负责"至少 34 高、垂直居中",内层负责换行。
		// 两个都挂在同一个 Row 上是不行的:Wrap 一旦生效,MinHeight 就不再
		// 撑高度(实测右栏标题 y=63.00,另两栏 63.67),三栏标题就差半像素
		// 落不到同一条基线上。
		// Gap(8):标题的 Row 是 Shrink(0) 的,工具栏紧跟着它,不写 Gap
		// 就是零间距——实测「文件」右缘 686.0 与排序按钮左缘 686.0 正好
		// 贴上(报告量到的 686 vs 685.9 就是这个,不是重叠,是贴死)。
		ui.Row(c).Gap(8).MinHeight(34).AlignItems(ui.Start).Children(func() {
			paneTitle(c, "文件")
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				// 排序菜单紧挨着"文件":它改的是这一整列的次序,和"添加/导出"
				// 那种"对清单做一件事"不同,所以放在标题与动作之间。
				// 拖动重排会打乱排序结果,所以两条路都留着:排序是"按某个键
				// 重新排一遍",拖动是"就这一次,按我的手排"。
				//
				// PopoverMenuButton 而不是 MenuButton:后者弹的是系统菜单,在
				// 自绘的圆角卡片旁边是另一套字体、另一套阴影、另一套高亮色,
				// 看起来像从别的程序里借来的。这个菜单画在窗口里,用同一套主题。
				ui.PopoverMenuButton(c, sortLabel(a.sortBy, a.sortDesc), func(m *ui.Menu) {
					for _, opt := range []struct{ by, label string }{
						{"", "添加顺序"},
						{"name", "按名称"},
						{"date", "按修改时间"},
						{"size", "按大小"},
					} {
						if m.Item(opt.label).Radio(a.sortBy == opt.by).Chosen() {
							a.sortBy = opt.by
							a.sortDesc = false
							a.pendingSort = true
						}
					}
					m.Separator()
					if m.Item("倒序").Checked(a.sortDesc).Disabled(a.sortBy == "").Chosen() {
						a.sortDesc = !a.sortDesc
						a.pendingSort = true
					}
				})
				// 目录模式里"添加文件…"必须点不动:点下去只会得到一句
				// "不能混排"的错误,而灰掉的按钮本身就在说这件事。
				addBtn := tonalButton(c, "添加文件…", !a.dirMode()).Tooltip(shortcutTip("Ctrl+O"))
				if addBtn.Clicked() {
					a.startAddFilesDialog()
				}
				// 空态里有「添加文件夹…」,一有文件就消失:想再加一个目录
				// 只能清空重来,或者把文件夹拖进来。文件夹和文件是同一件
				// 事(往清单里加东西),入口不该只在空屏上存在。
				// 「添加文件夹」有两种意思,用一颗分裂按钮区分:主半是
				// "把里面的文件加进来"(最常用),菜单里是"把子文件夹本身
				// 当改名对象"。并排两颗按钮会让工具栏在窄右栏折成三行,
				// 把文件列表挤到看不见——这一栏的宽度本来就是稀缺资源。
				folderBtn := tonalButton(c, "添加文件夹…", !a.dirMode()).Tooltip("把一个文件夹直接里面的文件加进来，按文件夹分组")
				if folderBtn.Clicked() {
					a.startAddFolderDialog()
				}
				if softButton(c, "▾", !a.fileMode()).Radius(6).
					Tooltip("另一个意思：把所选文件夹里的子文件夹本身加进来改名（不展开里面的文件）").Clicked() {
					a.startAddDirsDialog()
				}
				// 按钮只说"清单",不说"CSV":用户不知道 CSV 里存了什么,
				// 更不知道它为什么能救回被改乱的名字。解释放进 Tooltip,
				// 那里有位置把"四列 + sha256 指纹"说完整。
				expBtn := tonalButton(c, "导出清单…", len(a.files) > 0).Tooltip(
					"把这一批文件导出成一张表：每行有文件指纹（sha256）、所在文件夹、现在的名字、想改成的新名字。\n" +
						"在 Excel 里改 new_name 列，再点「导入清单」——因为带指纹，文件就算已经被改过名，也能对回自己那一行。")
				if expBtn.Clicked() {
					a.startExportCSV()
				}
				// 导入CSV 原来在左栏"高级"组里,可它作用于文件清单——和导出
				// 是同一件事的两头,被拆到两个栏里谁也找不到另一半。
				impBtn := tonalButton(c, "导入清单…", !a.busy).Tooltip(
					"读回改好的清单，按每行的 sha256 找文件：文件被改过名也找得到；内容被改过会标成「有问题」，不会硬改。")
				if impBtn.Clicked() {
					a.startImportCSV()
				}
				if a.confirmClear && a.confirmStale() {
					a.dropConfirm() // 挂太久:当用户改主意,收回确认态
				}
				if a.confirmClear {
					// 二次确认态:换成红色实心,明确告诉用户"再点就真删了"
					confirm := ui.ButtonBase(c).Radius(6).Padding(8, 12).Background(t.Danger).TextColor(ui.RGB(255, 255, 255))
					if confirm.Hovered() {
						confirm = confirm.Background(t.Danger.Alpha(0.85))
					}
					confirm.Children(func() { ui.Text(c, "确认清空?").SingleLine() })
					if confirm.Clicked() {
						// 清空之前先把整份清单存起来:31 个文件、当时的
						// 添加顺序、当时的排序,重新拖一遍都找不回来。
						a.clearedFiles = a.files
						a.clearedOps = a.ops
						a.clearedPlanSpec = a.planSpec
						a.clearedOrder = a.nextOrder
						a.clearedSort, a.clearedDesc = a.sortBy, a.sortDesc
						a.clearedAt = time.Now()
						a.files, a.ops, a.applied = nil, nil, false
						a.appliedAt, a.appliedCount = time.Time{}, 0
						a.bumpFiles()
						a.storePlan(nil, a.snapshotPlan())
						// 序号从 #1 重新开始,排序回到"添加顺序":清空之后
						// 还留着"按大小"的话,下一批文件一进来就莫名其妙
						// 不是用户添加的顺序了。
						a.nextOrder = 0
						a.sortBy, a.sortDesc = "", false
						a.dropConfirm()
						a.status = fmt.Sprintf("已清空 %d 个文件，可以撤回", len(a.clearedFiles))
						a.scheduleClearExpiry()
					}
				} else {
					clrBtn := dangerButton(c, "清空列表", len(a.files) > 0)
					if clrBtn.Clicked() {
						a.armConfirm("clear") // 防错:两次点击才清空
					}
				}
			})
		})
		// ② AI 预览:也是"文件列表"上的操作(对清单里的文件联网起名),留在顶部
		if a.hasAIStep() {
			ui.Row(c).Gap(8).Wrap().Children(func() {
				previewLabel := "预览（AI 联网命名）"
				if a.busyAI {
					previewLabel = "联网命名中…"
				}
				// 停止只在底栏放一个:预览按钮在忙时是灰的(禁用元素不弹
				// Tooltip,也按不动),而底栏那一颗在所有情况下都看得见。
				if primaryButton(c, previewLabel, !a.busy && len(a.files) > 0).Clicked() {
					// 不在这里开 goroutine:previewAsync 会先把 busyAI 等状态立起来
					// 再自己把真正耗时的部分丢到后台。否则点击返回到断言之间还
					// 没进 busy 态,mac 上调度偏慢时测试就会偶发看到"点完还是空闲"。
					a.previewAsync()
				}
				// 「重新生成」:清掉本次会话的 AI 缓存再跑一遍。
				//
				// 没有这颗按钮时,改完提示词/换了模型却发现界面给出的是上一次的
				// 答案,用户唯一的办法是重启程序——而缓存本来就是为了让他
				// 不必重复等,不是为了不让他重试。
				if softButton(c, "重新生成", !a.busy && core.AICacheSize() > 0).Radius(6).
					Tooltip(fmt.Sprintf("清掉本次会话缓存的 %d 个 AI 结果，重新问一遍模型", core.AICacheSize())).Clicked() {
					core.ClearAICache()
					a.aiCallsOK = false
					a.previewAsync()
				}
			})
		}
		// 刚清空列表的撤回条:清空之后清单是空的,所以这条必须画在空态
		// 之上——否则"已清空 31 个文件"和退路一起消失,用户只剩重拖一遍。
		//
		// 和删步骤的撤回条同一个时限、同一个位置逻辑:动作发生在这一栏,
		// 退路也在这一栏。
		if len(a.files) == 0 && len(a.clearedFiles) > 0 && !a.clearUndoExpired() {
			ui.Row(c).FillWidth().Gap(8).Padding(8, 10).Radius(6).
				Background(t.SurfaceHover).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("已清空 %d 个文件", len(a.clearedFiles))).
					FontSize(12).TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
				if softButton(c, "撤回", true).Radius(6).Clicked() {
					a.undoClear()
				}
			})
		} else if len(a.clearedFiles) > 0 && a.clearUndoExpired() {
			// 过期就丢掉快照:留着它只会在下次清空时被覆盖,而中间这段时间
			// 它一直占着内存(31 个文件的 fileInfo)。
			a.dropClearUndo()
		}
		// 整轮预览算不出来:这条必须在空清单分支之前画。以前它只在
		// "有文件"那一支里,于是刚打开程序、还没加文件,把正则写坏
		// (`[unclosed`)之后整屏没有任何错误标记——输入框不红、步骤行
		// 不标、右栏一片空白,只有最左下角一行 12px 灰字。空清单恰恰是
		// 最需要就地报错的时候:用户正在一步步搭管道,还没有结果可看。
		a.previewErrBanner(c, t)
		if len(a.files) == 0 {
			a.dropZone(c, innerW)
		} else {
			dt := a.currentTheme()
			// 分组:文件夹拖入的文件按文件夹分组,用 List 内置的吸顶分组头
			// (ListState.Header):滚动时当前分组的文件夹名固定在顶部,滚到下一个
			// 分组时新的文件夹名把它顶上去——文件再多也知道"现在是哪个文件夹"。
			//
			// 关键:分组头必须**独立成行**,不能兼任该组第一个文件那一行。
			// mygo 的吸顶不是裁剪内容,而是把整行元素的 y 直接设成列表顶部
			// (ui/list.go pinHeader);头和卡同行时,钉住这一行 = 钉住第一张卡,
			// 它会永远浮在顶部压住后面滚上来的卡。所以行数 = 文件数 + 分组数。
			rows := buildRows(a.files)
			a.table.Key = func(ri int) any {
				if ri < 0 || ri >= len(rows) {
					return ri
				}
				if rows[ri].header {
					return "h:" + rows[ri].group
				}
				return "f:" + a.files[rows[ri].file].path
			}
			a.table.Header = func(ri int) bool {
				return ri >= 0 && ri < len(rows) && rows[ri].header
			}
			// 选中一行文件:以前文件列表完全不可点,想删掉一个文件只能
			// 清空整表重来。Selected 让点击/方向键选中,Delete 与右键菜单
			// 都作用在选中的那一行上。
			a.table.Selected = &a.fileSel
			// 拖动重排:rows/to 都是**列表行下标**(含分组头),要先换回
			// a.files 的下标。而且只在同一分组内允许移动——分组头是"组名
			// 与上一行不同"时才出现的,跨组拖会把两个文件夹的文件交错,
			// 于是凭空长出一堆组头,每组只剩一个文件。
			a.table.Reorder = func(moved []int, to int) {
				if from, dest, ok := reorderTarget(a.files, rows, moved, to); ok {
					a.pendingMove = &[2]int{from, dest}
				}
			}
			// 执行完之后,右栏顶部要说清"刚才发生了什么、还能不能退":
			// 以前只有左下角一行 12px 灰字,而改名是当天最重要的事。
			if a.applied && a.appliedCount > 0 && !a.appliedAt.IsZero() {
				ui.Row(c).FillWidth().Gap(8).Padding(4, 10).Radius(6).
					Background(t.Success.Alpha(0.12)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf("已执行 · %s · %d 个文件",
						a.appliedAt.Format("01-02 15:04"), a.appliedCount)).
						FontSize(12).TextColor(t.Text)
					ui.Spacer(c)
					// 和底栏的「撤销上次」同一套防错:撤销会动磁盘,不能
					// 因为按钮画在横幅里就变成一点就退——同一个动作有两套
					// 强度,用户迟早会在弱的那一侧误触。
					if a.confirmUndo && a.confirmStale() {
						a.dropConfirm()
					}
					if a.confirmUndo {
						label := fmt.Sprintf("确认撤销 %d 个?", len(a.journalInfoNames()))
						confirm := ui.ButtonBase(c).Radius(6).Padding(8, 12).
							Background(t.Danger).TextColor(ui.RGB(255, 255, 255))
						if confirm.Hovered() {
							confirm = confirm.Background(t.Danger.Alpha(0.85))
						}
						confirm.Children(func() { ui.Text(c, label).SingleLine() })
						if confirm.Clicked() {
							a.dropConfirm()
							a.startUndo()
						}
					} else if outlinedButton(c, "撤销上次", !a.busy && a.journalExists()).Clicked() {
						a.armConfirm("undo")
					}
				})
			}
			// 失败的聚合条:60 个文件里 5 个失败时,逐行扫描找红字
			// 是不可能完成的任务。顶部说一句"有几个没法改",比让用户
			// 自己数快得多。
			if nFail := countErrs(a.ops); nFail > 0 {
				ui.Row(c).FillWidth().Gap(6).Padding(4, 8).Radius(6).
					Background(t.Danger.Alpha(0.10)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf("%d 个文件无法更名", nFail)).FontSize(12).TextColor(t.Danger)
					ui.Spacer(c)
					msg := firstErrText(a.ops)
					if msg != "" {
						ui.Text(c, msg).FontSize(12).TextColor(t.Danger).MaxWidth(240).
							SingleLine().Ellipsis("…").Tooltip(msg)
					}
				})
			}
			// 序号列要够宽才画:三位数序号 + 右侧 8 的呼吸位。
			const seqW float32 = 30
			showSeq := innerW >= 260
			// 列头:结果列离名字有几百像素,没有表头的话右边那列只是
			// "一个小圆点加两个字",用户得自己猜那是结果。表头只在有文件时
			// 出现——空列表时它只是一行噪音。
			// Wrap + SingleLine:右栏能被拖到只剩一百多 DIP,那时"原名 → 新名"
			// 会被压成一列竖排单字("原"/"名"/"→"...),比截断更难看。
			// 宁可把"结果"表头换到第二行。
			ui.Row(c).FillWidth().Gap(8).PaddingStart(10).Wrap().Children(func() {
				// 序号列在行里占 seqW + gap,列头必须让出同样的宽度,
				// 否则"原名 → 新名"从 x=598 起、名字胶囊从 x=636 起,
				// 表头说的那一列和它下面那一列差了 38 DIP,看着像没对齐。
				if showSeq {
					ui.Box(c).Width(seqW).Height(1).Shrink(0)
				}
				ui.Text(c, "原名 → 新名").FontSize(12).TextColor(t.TextMuted).SingleLine()
				ui.Spacer(c)
				// 与行内同一套降级:结果词收起来时表头也跟着收,否则
				// 表头说"结果"而下面只剩一个圆点,反而更费解。
				if showResultText {
					ui.Text(c, "结果").FontSize(12).TextColor(t.TextMuted).Width(resultW).TextAlign(ui.End).SingleLine()
				}
			})
			// 名字胶囊的最小宽度:110 是"能认出这是哪个文件"的下限
			// (放得下 "01-…-01.mkv" 这种最常见的形态),但右栏能拖到
			// 只剩一百多 DIP,那时硬撑 110 会把整组顶出窗口。
			// 按可用宽度分档,而不是写死:保住"名字还在、还能认"这件事,
			// 比保住那个具体数字重要。
			// 名字这一行实际能用的宽度:卡片内边距(左右各 10)、结果列、
			// 两者之间的 8、以及行尾那颗 18 宽的 × 按钮都要先扣掉。
			// 110 是"能认出这是哪个文件"的下限(放得下 "01-…-01.mkv"),
			// 但右栏能拖到只剩一百多 DIP——那时硬撑 110 会把结果列顶出
			// 窗口(实测 splitL=240 时"将更名"跑到 909 > 900)。
			// 所以按实际可用宽度夹紧:宁可名字缩成 "…",也不能让
			// 扩展名或结果词掉出去。
			nameAvail := innerW - 20 - resultW - 8 - 18
			nameMinW := float32(110)
			if nameAvail < 150 {
				nameMinW = 30
			} else if nameAvail < 200 {
				nameMinW = 70
			}
			// 扩展名胶囊只在"最小宽度真的排得下"时才画。
			//
			// 以前这条线是 innerW >= 124,按"名字行自己的宽度"量的,
			// 没把结果列算进去:innerW=124 时名字组只剩 62 DIP,而
			// 「名字(30) + 点(3) + 扩展名(41)」加间距要 82——行内最小
			// 宽度超过可用宽度,溢出的部分正好把右缘的结果列压成 5 DIP,
			// 窄栏下唯一的状态标记就这么没了。按 nameAvail 判,判据和
			// 实际可用宽度同源。
			showExt := nameAvail >= 84
			// 元数据行的两档降级:先丢日期(信息量最小),再丢大小。
			showDate, showSize := innerW >= 200, innerW >= 120
			ui.List(c, &a.table, len(rows), func(ri int) {
				r := rows[ri]
				// 分组头独立一行:吸顶的文件夹名 + 组内文件数
				if r.header {
					// 吸顶头:实底(和右栏同色)盖住从下面滚过的文件卡,
					// 读起来像"钉住"的标签条。
					ui.Row(c).Fill().Gap(8).Padding(8).
						Background(dt.panes(a.isDark()).right).Children(func() {
						ui.Text(c, r.group).FontSize(14).Bold().TextColor(t.Text).SingleLine().Ellipsis("…")
						// 组头必须带数量:只有一个分组时,标题栏右侧那句
						// 「N 个文件」说的是整个清单,而组头说的是"这个
						// 文件夹里有多少"——两者不是同一句话。何况折叠、
						// 排序之后,用户最常问的正是"这一组里到底几个"。
						ui.Text(c, fmt.Sprintf("%d 个", r.count)).FontSize(12).
							TextColor(t.TextMuted).SingleLine().Shrink(0)
						ui.Spacer(c)
					})
					return
				}
				i := r.file
				f := a.files[i]
				// 属于分组时缩进一点,视觉上从属于上面的文件夹头
				var indent float32 = 0
				if f.group != "" {
					indent = 14
				}
				// 行底先铺一层不透明的栏底色。mygo 的列表会给"选中行"刷一层
				// 主色底(它不知道我们用卡片浮在行上的结构),那层主色只会在
				// 卡片与结果列之间的 8px 缝里露出来,像一块贴错位置的绿条。
				// 铺掉它,选中态改由卡片自己表达——卡片是这一行真正的内容。
				selected := a.fileSel == ri
				row := ui.Row(c).Fill().Gap(8).PaddingStart(indent).Background(pt.right)
				// 右键菜单:mygo 的 ContextMenu 会在菜单打开时跑一次 build,
				// 再在"某一项被选中"的那一帧跑第二次,用 Chosen() 判断。
				// 所以每个 Item 都要先建、再问 Chosen——顺序不能反。
				row.ContextMenu(func(m *ui.Menu) {
					del := m.Item("从列表移除").Shortcut(0, ui.KeyDelete)
					if del.Chosen() {
						a.pendingRemove = i + 1
					}
					m.Separator()
					reveal := m.Item("在文件管理器中显示")
					if reveal.Chosen() {
						revealInFileManager(f.path)
					}
					copyNew := m.Item("复制新名字").Disabled(newNameFor(a, i) == "")
					if copyNew.Chosen() {
						c.WriteClipboard(newNameFor(a, i))
					}
					m.Separator()
					copyOld := m.Item("复制原文件名")
					if copyOld.Chosen() {
						c.WriteClipboard(filepath.Base(f.path))
					}
				})
				row.Children(func() {
					// 序号列:这一行的 #N 就是模板里 <N> 的值,也就是
					// 「追加序号」这类步骤发号的顺序。以前发号顺序只存在
					// 于 a.files 的下标里,用户看不见也改不了——排序或拖动
					// 之后想知道"第 3 个文件会变成 03 还是 04",只能执行一次
					// 再回滚。窄栏(<260)时藏起来:那时连名字都只剩省略号,
					// 再挤一列数字只会把名字压得更短。
					if showSeq {
						ui.Text(c, "#"+strconv.Itoa(i+1)).FontSize(12).TextColor(t.TextMuted).
							Width(seqW).TextAlign(ui.End).Shrink(0).FontFeatures("tnum").
							// <N> 只在「追加序号」规则的格式串里生效;模板变量叫
							// <SEQ>。写 <N> 会被模板引擎判成"不认识的变量"。
							Tooltip("这一行是第 " + strconv.Itoa(i+1) +
								" 个，模板里的 <SEQ> 与序号规则都按这个顺序发号")
					}
					// 卡内上下 8、卡间 12:内边距必须小于间距,分组才成立
					// (PUI p.18 的"内 < 外")。两个值都在 4px 网格上。
					card := ui.Column(c).Fill().Gap(4).Padding(8, 10).Radius(10).
						Background(dt.panes(a.isDark()).card)
					// 选中态:键盘上下键选中的那一行必须看得见。以前 a.fileSel
					// 只喂给列表做"当前行"记账,渲染里一次都没读,于是按方向键
					// 选中文件后界面毫无变化,再按 Delete 就把一个看不见的
					// 选择删掉了。底色 + 主色描边两重编码:底色回答"选了哪行",
					// 描边回答"这一行还是可操作目标"。
					if selected {
						card.Background(t.Selection).Border(1, t.Accent.Alpha(0.65))
					}
					// 失败的行要能一眼从"将更名"里挑出来:整卡降饱和太狠会
					// 连文件名都读不清,所以只加一道危险色描边,文字保持原样。
					if i < len(a.ops) && a.ops[i].Err != nil {
						card.Border(1, t.Danger.Alpha(0.55))
					}
					// 刚改名的那几行亮一下再淡出:执行成功是当天最重要的事,
					// 以前只有左下角一行 12px 灰字。
					if i < len(a.ops) && a.ops[i].Applied {
						if k := a.flashAlpha(); k > 0 {
							card.Border(1, t.Success.Alpha(0.55*k)).Background(t.Success.Alpha(0.16 * k))
						}
					}
					card.Children(func() {
						oldName := filepath.Base(f.path)
						newName := oldName
						if i < len(a.ops) && a.ops[i].NewName != "" {
							newName = a.ops[i].NewName
						}
						changed := newName != oldName
						oStem, oExt := filepathSplitName(oldName)
						nStem, nExt := filepathSplitName(newName)
						// 类型色系:原名组按原扩展名,预览组按新扩展名——
						// 改扩展名时颜色随类别变化,本身就是信息
						oCol := a.fileColor(dt, oExt)
						nCol := a.fileColor(dt, nExt)
						// 名字组 = [胶囊文件名] . [胶囊扩展名],点是两胶囊之间
						// 的独立文本;原名中性胶囊组,预览类型色胶囊组。
						// 整组包在一个不换行的 Row 里:否则外层 Wrap 会把
						// 中间的「.」留在上一行、扩展名胶囊掉到下一行,
						// 读起来像文件名后面多了个孤零零的句点。
						// 压缩由文件名胶囊独自承担:它有 MinWidth(70) + Ellipsis,
						// 压到极限也只是省略号。扩展名胶囊 Shrink(0),四个字母
						// 本来就不该被挤——实测被压时会缩成 9px 宽的一列。
						nameChips := func(stem, ext string, stemBg, extBg, extFg ui.Color) {
							// Wrap:这一组自己也允许换行。外层那个 Wrap 只能把
							// "整组"挪到下一行,组内溢出时它管不了——实测右栏
							// 内宽 124~154 这一档,文件名胶囊的 MinWidth(70) 加上
							// 扩展名胶囊的 Shrink(0)(webm 就有 57.7 宽)必然超过
							// 可用宽度,于是「webm」被顶到窗口外 936.8 > 900。
							// 组内换行让扩展名掉到第二行,虽然多占一行,但至少
							// 还在窗口里。
							// 不 Wrap:扩展名必须和名字同一行。允许换行时,
							// 组内放不下就把「. flac」单独甩到下一行,那一行
							// 只剩一个句点和三颗字母,读起来像渲染坏了。
							// 宽度不够就让名字收缩(它有 TruncateMiddle),
							// 名字的最小宽度由 nameMinW 按可用宽度分档。
							ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
								// TruncateMiddle:超长文件名从中间省略,保留开头和结尾。
								// 尾部省略("01 - Awich - THE UNION 很长…")把真正
								// 用来认文件的尾巴和扩展名一起切掉了,而这一列的
								// 任务就是"让人认出这是哪个文件"——开头是序号/艺人,
								// 结尾是集数/版本/扩展名,两头都比中间有信息量。
								//
								// MinWidth(110):以前是 70,那一档下"第2话"这种短名
								// 也会被压到只剩两三个字,而 110 正好放得下
								// "01-…-01.mkv" 这类最常见的形态。
								// TruncateMiddle 之后中间是省略号:窄栏里最常见的
								// 就是"01 - Awich…名字.flac",光看行认不出是哪一个。
								// 悬停给出完整文件名(带扩展名,那正是被截掉的部分)。
								ui.Text(c, stem).FontSize(14).Padding(2, 10).Radius(6).
									Background(stemBg).MinWidth(nameMinW).MaxWidth(190).
									Shrink(1).SingleLine().TruncateMiddle().
									Tooltip(stem + ext)
								if ext != "" {
									ui.Text(c, ".").FontSize(14).TextColor(t.TextMuted)
									// Shrink(0):扩展名是最短的一颗胶囊,允许它收缩时
									// 最先塌掉(实测「flac」被挤成 9px 宽)。
									ui.Text(c, strings.TrimPrefix(ext, ".")).FontSize(14).Padding(2, 10).Radius(6).
										Background(extBg).TextColor(extFg).SingleLine().Shrink(0)
								}
							})
						}
						// Wrap:窗口窄到放不下「原名 → 新名」时换行,而不是把
						// 文件名压成「…」。名字是这个软件唯一要看的东西,
						// 宁可卡片长高一点,也不能让名字读不出来。
						ui.Row(c).Gap(4).Wrap().Children(func() {
							// 原文件名:胶囊文件名 . 胶囊扩展名(原类型色,淡)
							if showExt {
								nameChips(oStem, oExt, oCol.Alpha(0.10), oCol.Alpha(0.30), t.Text)
							} else {
								nameChips(oStem, "", oCol.Alpha(0.10), oCol.Alpha(0.30), t.Text)
							}
							if changed {
								// 「→ 新名」包成一组:Wrap 换行时箭头要跟着新名字
								// 一起换到下一行,否则窄窗下箭头孤零零挂在行尾,
								// 读起来像"改成了空"。
								ui.Row(c).Gap(4).Children(func() {
									// Shrink(0):箭头是这一组的分隔符,不是可以
									// 让位的填充物。默认它和名字一样可收缩,于是
									// 右栏窄到 innerW=124 时先塌的是它——实测宽
									// 0.89 DIP(Linux 上 0.0),读起来像"改成了空"。
									// 让名字(它有 TruncateMiddle)去让位。
									ui.Text(c, "→").TextColor(t.TextMuted).Shrink(0)
									// 预览:胶囊文件名 . 胶囊扩展名(新类型色,实)。
									// 以前这里用饱和色底 + 白字,实测只有 3.1–3.6,
									// 和上面那排类别胶囊是同一个毛病;改成同色相浅底深字,
									// 比原名胶囊重一档即可——要的是"能读出来",不是"很显眼"。
									nExtBg, nExtFg := chipTonesEmph(nCol, a.isDark())
									if showExt {
										nameChips(nStem, nExt, nCol.Alpha(0.18), nExtBg, nExtFg)
									} else {
										nameChips(nStem, "", nCol.Alpha(0.18), nExtBg, nExtFg)
									}
								})
							} else if a.previewErr != "" {
								// 整轮算不出来:这里以前什么都不画,而右边原本该
								// 出现新名字的位置留空——用户看到的是"这个名字
								// 没有要改的地方",其实是一个名字都算不出来。
								ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
									ui.Text(c, "→").TextColor(t.TextMuted).Shrink(0)
									ui.Text(c, "等步骤修好").FontSize(14).Padding(2, 10).Radius(6).
										Background(t.SurfaceHover).TextColor(t.TextMuted).SingleLine()
								})
							}
							// 结果的颜色回声:名字旁边一颗同色点。
							if showEcho {
								if i < len(a.ops) {
									res, echo := a.resultChip(a.ops[i])
									ui.Box(c).Size(6, 6).Radius(6 / 2).
										Background(echo).Shrink(0).Tooltip(res)
								} else if a.previewErr != "" {
									ui.Box(c).Size(6, 6).Radius(6 / 2).
										Background(neutralStroke(t)).Shrink(0).
										Tooltip("预览算不出来：" + a.previewErr)
								}
							}
							ui.Spacer(c)
							// 悬停出 ×:200 个文件里只有 3 个不想改时,不必
							// 为这 3 个清空整表。画在卡片名字行右端而不是
							// 卡片外面——飘在卡外的红点看着像错误标记。
							// 宽度占位始终留着,否则一悬停整行就抖一下。
							ui.Row(c).Width(18).AlignItems(ui.Center).Children(func() {
								if !row.Hovered() {
									return
								}
								x := ui.ButtonBase(c).Size(18, 18).Radius(18 / 2).Padding(0).
									Background(t.Danger.Alpha(0.12)).Tooltip("从列表移除（Delete）")
								x.Children(func() {
									ui.Text(c, "×").FontSize(12).TextColor(t.Danger)
								})
								if x.Clicked() {
									a.pendingRemove = i + 1
								}
							})
						})
						// 下行:原始数据胶囊。
						// 一个文件行里说同一件事两次是噪音:扩展名胶囊已经写着
						// 「mp3」,再挂一个「MP3 音频」只是把同样的信息换个说法;
						// 文件夹名已经在上面的分组头里,每行再挂一遍路径胶囊
						// 等于把「Awich - THE UNION」重复 4 次。所以:
						// 路径只在没有分组头时出现,类型只在扩展名缺失时出现,
						// 内容嗅探只在真不符时出现(相符是默认,不用报)。
						//
						// Wrap 与 SingleLine 都是必需的:窗口拉到 900 宽时右栏
						// 只剩约 350,这一行原来既不换行也不禁断行,于是每个
						// 胶囊被压成"日/期"竖排两行、"1 B"也竖着排。现在整颗
						// 胶囊换到下一行,胶囊内部永不断行。
						ui.Row(c).Gap(6).Wrap().Children(func() {
							if f.group == "" {
								path := ui.Text(c, pathTail3(filepath.Dir(f.path))).FontSize(12).Padding(1, 8).Radius(6).
									Background(dt.panes(a.isDark()).chip).TextColor(t.TextMuted).MaxWidth(170).SingleLine().Ellipsis("…")
								path.Tooltip(filepath.Dir(f.path))
							}
							// 真实类型:与扩展名相符时不必说;只有真不符才标红。
							// EPUB/DOCX 的容器本来就是 ZIP,m4a/mov 本来就是 MP4,
							// 按字符串判等会把整屏正常文件标红,假警报淹掉真警报。
							//
							// 但"嗅探不出来"不等于"没问题":以前 real=="" 直接
							// 静默放过,于是一个内容被写坏的 .docx(根本不是 ZIP)
							// 在界面上看起来和正常文件一模一样。现在分三档:
							// 真不符标红;声称是二进制格式却读不出魔数,给一条
							// 中性提示(不红,因为可能是加密/自定义封装);其余不画。
							// 目录本身是改名对象时,类型/嗅探/扩展名这些列都
							// 没有意义:它不是文件。只画一颗"文件夹"标记,
							// 让"这一行和上面那些不是同一种东西"一眼可见——
							// 混排时最危险的不是改错,而是根本没看出它是目录。
							if f.isDir {
								ui.Text(c, "文件夹").FontSize(12).Padding(1, 8).Radius(6).
									Background(dt.panes(a.isDark()).chip).TextColor(t.TextMuted).SingleLine().
									Tooltip("这一行是文件夹本身，改名不会动它里面的文件")
								ui.Spacer(c)
								return
							}
							extNoDot := strings.ToLower(strings.TrimPrefix(oExt, "."))
							switch contentCheck(extNoDot, f.realType, f.size) {
							case contentMismatch:
								ui.Text(c, "内容为 "+contentLabel(f.realType)).FontSize(12).Padding(1, 8).Radius(6).
									Background(t.Danger.Alpha(0.15)).TextColor(t.Danger).SingleLine().
									Tooltip("扩展名是 ." + extNoDot + "，但文件内容像 " + contentLabel(f.realType))
							case contentUnrecognized:
								ui.Text(c, "内容未识别").FontSize(12).Padding(1, 8).Radius(6).
									Background(dt.panes(a.isDark()).chip).TextColor(t.TextMuted).SingleLine().
									Tooltip("扩展名是 ." + extNoDot + "，但文件开头读不出已知的格式标记")
							default:
								if oExt == "" && f.typ != "" && f.typ != "无扩展名" {
									ui.Text(c, f.typ).FontSize(12).Padding(1, 8).Radius(6).
										Background(dt.panes(a.isDark()).chip).TextColor(t.TextMuted).SingleLine()
								}
							}
							// 日期与大小是补充信息,按宽度优先级让位:名字和
							// 结果列才是这个软件唯一要看的东西。阈值来自实测
							// 胶囊宽度(日期 73 DIP、大小最长「12.0 MB」55 DIP,
							// 每颗前后各 6 的间隔),再留出名字胶囊的余地。
							// FontFeatures("tnum") 让数字等宽:日期、大小、
							// 序号这些数在行与行之间竖着对齐,扫一列比扫
							// 一堆宽度不一的字形快得多。中文标签不受影响。
							if showDate {
								ui.Text(c, f.modTime.Format("2006-01-02")).FontSize(12).Padding(1, 8).Radius(6).
									Background(dt.panes(a.isDark()).chip).TextColor(t.TextMuted).
									FontFeatures("tnum").SingleLine()
							}
							if showSize {
								ui.Text(c, humanSize(f.size)).FontSize(12).Padding(1, 8).Radius(6).
									Background(dt.panes(a.isDark()).chip).TextColor(t.TextMuted).
									FontFeatures("tnum").SingleLine()
							}
							ui.Spacer(c)
						})
						// 失败原因直接写在卡片里:只写"失败"等于不说。
						// 允许折两行——单行 + 省略号会把最有信息量的
						// 后半句吃掉,而失败原因往往后半句才是关键。
						if i < len(a.ops) && a.ops[i].Err != nil {
							ui.Text(c, a.ops[i].Err.Error()).FontSize(12).TextColor(t.Danger).MaxLines(2)
						}
					})
					// 右缘结果:成功/失败/将更名/不变。
					// 整轮算不出来时也要占住这一列:留空的话右缘整片空白,
					// 加上新名列一起消失,读起来就是"预览没了"——而真相是
					// "预览暂时算不出来",两句话对用户的意义完全不同。
					if i >= len(a.ops) && a.previewErr != "" {
						// 窄栏时这一列只放一个字形标记:再放一个 Spacer 会把
						// 唯一的标记挤掉(Spacer 与 Gap 各占一份收缩权重)。
						// Spacer 是"把内容推到右边"用的,而这时列里只有一个
						// 字符,没有东西可推。
						resultRow := ui.Row(c).Width(resultW).Shrink(0).AlignItems(ui.Center)
						if showResultText {
							resultRow = resultRow.Gap(4)
						}
						resultRow.Children(func() {
							if showResultText {
								ui.Spacer(c)
							}
							dot := ui.Box(c).Size(7, 7).Radius(7 / 2).Background(neutralStroke(t)).Shrink(0)
							dot.Tooltip("预览算不出来：" + a.previewErr)
							if showResultText {
								ui.Text(c, "算不出").FontSize(12).TextColor(t.TextMuted).SingleLine().
									Tooltip("预览算不出来：" + a.previewErr)
							}
						})
					} else if i < len(a.ops) {
						// 结果是"状态",不是"类别":用状态点 + 纯文字,
						// 不用胶囊形状,免得和类别胶囊混成一种语言
						res, col := a.resultChip(a.ops[i])
						// 极窄的右栏放不下"状态点 + 三个字":整列会被挤到
						// 视口外,只剩半个字被裁掉。那时只留状态点,词收进
						// Tooltip。
						//
						// 但"只留颜色"等于把状态编码进色觉:红绿不分的人
						// 看到的是五个一样的小圆点。所以收掉文字时,点本身
						// 带上形状——实心圆=已更名、叉=失败、短横=跳过、
						// 空心圆=不变、箭头=将更名。形状在灰度下也读得出,
						// 颜色只是第二层线索。
						resultRow := ui.Row(c).Width(resultW).Shrink(0).AlignItems(ui.Center)
						if showResultText {
							resultRow = resultRow.Gap(4)
						}
						resultRow.Children(func() {
							if showResultText {
								ui.Spacer(c)
							}
							if showResultText {
								ui.Box(c).Size(7, 7).Radius(7 / 2).Background(col).Shrink(0)
								txt := ui.Text(c, res).FontSize(12).TextColor(col).SingleLine()
								if a.ops[i].Err != nil {
									txt.Tooltip(a.ops[i].Err.Error())
								}
								return
							}
							mark, shapeTip := resultMark(a.rowOutcome(a.ops[i]))
							// Shrink(0):这一列只放一个字形标记,它是"收掉
							// 文字之后唯一的状态线索"。默认它可收缩,于是槽里
							// 还要给 Gap 和前置 Spacer 让位,箭头被压到不足
							// 1 DIP(Linux 的字体度量下直接是 0)——一个看不见
							// 的状态标记比没有更糟。让名字去让位,它有
							// TruncateMiddle。
							glyph := ui.Text(c, mark).FontSize(12).TextColor(col).SingleLine().Shrink(0)
							tip := shapeTip + "：" + res
							if a.ops[i].Err != nil {
								tip = shapeTip + "：" + res + "：" + a.ops[i].Err.Error()
							}
							glyph.Tooltip(tip)
						})
					}
				})
			}).Gap(12).Grow(1)
		}
	})
}
