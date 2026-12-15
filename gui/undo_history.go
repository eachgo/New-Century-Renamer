package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"ncreamer/core"
)

// 多批次撤销的历史弹窗。
//
// 日志本身早就是栈(保留最近若干批),但界面上只有一个「撤销上次」:
// 用户想退到"上午那批"就得连点好几次,而每点一次都要过一次确认,
// 中途退错了没有回头路。这个弹窗把栈摊开——最近可撤销的批次、各自的
// 时间与文件数,以及"连续退到这一批"。
//
// 只在 Batches > 1 时出现:只有一批时,"历史"就是一个空壳,点开看到
// 一行和自己按钮上写着一样的东西。

// openUndoHistory 打开历史弹窗。列表在打开这一刻读,之后不跟着日志变:
// 弹窗是一次短操作,边看边变会让"我要退到第 3 批"变成"退到第 4 批"。
func (a *app) openUndoHistory() {
	if a.busy {
		return
	}
	// 每次打开都回到顶部:停在上次的滚动位置会让"最新的一批"落在
	// 视口之外,而用户点开这个弹窗要找的正是它。这一步放在读日志之前,
	// 免得"没有记录"那条提前返回把旧位置留给下一次成功打开。
	a.undoScroll = ui.ScrollState{}
	a.undoBatches = core.ListJournalBatches(a.settings.Journal)
	if len(a.undoBatches) == 0 {
		a.status = "没有可撤销的记录"
		return
	}
	a.undoOpen = true
}

// undoHistoryDialog 是那个弹窗。列表按"最新在前"排,和撤销顺序一致:
// 第一行就是「撤销上次」会退掉的那批。
func (a *app) undoHistoryDialog(c *ui.Context) {
	if !a.undoOpen {
		return
	}
	t := c.Theme()
	dt := a.currentTheme()
	cardBg := dt.cardBgFor(a.isDark())

	ui.Modal(c, &a.undoOpen, func() {
		w, h := c.Size()
		dw := float32(460)
		if w-48 < dw {
			dw = w - 48
		}
		dh := h - 48

		dialogPanel(c, dw, dh).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "撤销历史").Bold().FontSize(18)
				ui.Spacer(c)
				if softButton(c, "关闭", true).Radius(6).Clicked() {
					a.undoOpen = false
				}
			})
			prose(c, "每一条是一批更名。撤销从最新的一批开始退，退完就弹出栈。")
			ui.Scroll(c).Grow(1).TrackScroll(&a.undoScroll).KeepScrollbars(true).Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					for _, b := range a.undoBatches {
						b := b
						when := "时间未知"
						if !b.Time.IsZero() {
							when = b.Time.Format("2006-01-02 15:04:05")
						}
						// 每一行整块可点:它本身就是那颗"退到这一批"的按钮。
						// 用 ButtonBase 而不是 Row+子按钮,是为了让读屏与键盘
						// 用户也能整行聚焦——一个"只能点右边小字"的行,
						// 键盘用户根本不知道它可点。
						row := ui.ButtonBase(c).FillWidth().Gap(10).Padding(8, 12).Radius(10).
							Background(cardBg).Border(1, cardBorder(t))
						if row.Hovered() {
							row = row.Border(1, cardBorderHover(t))
						}
						row.Label(fmt.Sprintf("退到第 %d 批：%s，%d 个文件", b.Index, when, b.Count))
						row.Children(func() {
							ui.Text(c, fmt.Sprintf("第 %d 批", b.Index)).FontSize(12).Bold().
								TextColor(t.TextMuted).Width(48).Shrink(0)
							// Gap(4) 而不是 2:2 不在间距阶梯上,而这一档("紧凑")
							// 对两行 12/14px 的小字正合适。
							ui.Column(c).Gap(4).Grow(1).Children(func() {
								ui.Text(c, when).FontSize(14).TextColor(t.Text).SingleLine()
								ui.Text(c, fmt.Sprintf("%d 个文件", b.Count)).FontSize(12).
									TextColor(t.TextMuted).SingleLine()
							})
							// 第 1 行就是「撤销上次」,标出来免得用户以为
							// 这里还有一条"更近的"没显示。
							if b.Index == 1 {
								ui.Text(c, "撤销上次").FontSize(12).TextColor(t.Accent).Shrink(0)
							} else {
								ui.Text(c, fmt.Sprintf("连退 %d 批", b.Index)).FontSize(12).
									TextColor(t.TextMuted).Shrink(0)
							}
						})
						if row.Clicked() {
							a.undoOpen = false
							// 复用现有的两步确认与异步撤销:这里只是把"退几批"
							// 换成 b.Index,后面的路径和点「撤销上次」完全一致。
							a.armUndoSteps(b.Index)
						}
					}
				})
			})
			prose(c, "撤销会动磁盘。选了之后还要再确认一次。")
		})
	})
}

// armUndoSteps 挂起"连续回退 N 批"的确认态。确认后走 startUndoSteps,
// 它和 startUndo 是同一条路,只是把 1 换成 N。
func (a *app) armUndoSteps(steps int) {
	if a.busy || steps < 1 {
		return
	}
	a.pendingUndoSteps = steps
	a.confirmUndoSteps = true
	a.confirmAt = time.Now()
	// 和 armConfirm 同一个时限与同一个做法:自己排一次重画,由那一帧的
	// 过期判断在 UI 线程上收回确认态。
	go func() {
		time.Sleep(3*time.Second + 100*time.Millisecond)
		a.update()
	}()
}

func (a *app) dropUndoStepsConfirm() {
	a.confirmUndoSteps = false
	a.pendingUndoSteps = 0
}

// startUndoSteps 连续回退 N 批。N=1 时它就是原来的 startUndo。
func (a *app) startUndoSteps(steps int) {
	if !a.beginUndo() {
		return
	}
	journal := a.settings.Journal
	a.update()
	go func() {
		rep, err := core.UndoJournalSteps(journal, steps)
		a.onUI(func() {
			a.finishUndo(rep, err)
			a.update()
		})
	}()
}

// undoSteps 同步版本,给测试与无窗口路径用。
func (a *app) undoSteps(steps int) {
	if !a.beginUndo() {
		return
	}
	a.update()
	rep, err := core.UndoJournalSteps(a.settings.Journal, steps)
	a.finishUndo(rep, err)
	a.update()
}
