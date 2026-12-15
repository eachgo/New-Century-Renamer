package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ncreamer/core"
)

// undoClear 把刚被清空的文件清单整份放回去。
//
// 恢复的不只是"哪几个文件":添加顺序(order)、序号计数器、当时的排序
// 依据都一起回来。只把文件塞回去的话,用户看到的是"文件回来了,但编号
// 和顺序全乱了"——那和没恢复差不多。
func (a *app) undoClear() {
	if len(a.clearedFiles) == 0 {
		return
	}
	n := len(a.clearedFiles)
	a.files = a.clearedFiles
	a.ops = a.clearedOps
	a.nextOrder = a.clearedOrder
	a.sortBy, a.sortDesc = a.clearedSort, a.clearedDesc
	// 计划属于"清空前的步骤"。用当前的 specKey() 当快照,用户清空后
	// 改过步骤就会把旧规则算出来的结果标成"当前最新"——于是执行按钮
	// 亮着,按下去改的是新清单配旧规则。
	snap := a.snapshotPlan()
	snap.spec = a.clearedPlanSpec
	a.clearedFiles, a.clearedOps = nil, nil
	a.clearedPlanSpec = ""
	a.clearedOrder = 0
	a.clearedSort, a.clearedDesc = "", false
	a.clearedAt = time.Time{}
	a.fileSel = -1
	// 恢复的是整份旧清单,计划也一起回来:代际号与路径摘要按恢复后的
	// 清单重新记,不然刚恢复完就显示"计划已过期"。
	a.bumpFiles()
	snap.gen, snap.key = a.filesGen, a.filesSignature()
	a.storePlan(a.ops, snap)
	a.assignExtColors(a.currentTheme())
	a.status = fmt.Sprintf("已恢复 %d 个文件", n)
	a.update()
}

// clearUndoExpired reports whether the clear-undo offer has outlived its window.
func (a *app) clearUndoExpired() bool {
	return !a.clearedAt.IsZero() && time.Since(a.clearedAt) > undoDeleteWindow
}

// dropClearUndo 丢掉"刚清空"的快照。清单被别的东西改过之后(加入新文件、
// 导入清单),旧的快照就不再是"上一个状态"了,留着只会让撤回覆盖掉
// 用户刚做的事。
func (a *app) dropClearUndo() {
	a.clearedFiles, a.clearedOps = nil, nil
	a.clearedPlanSpec = ""
	a.clearedOrder = 0
	a.clearedSort, a.clearedDesc = "", false
	a.clearedAt = time.Time{}
}

// scheduleClearExpiry 排一次重画,让"已清空"的撤回条到点自己消失。
func (a *app) scheduleClearExpiry() {
	go func() {
		time.Sleep(undoDeleteWindow + 100*time.Millisecond)
		// 只排一次重画;清空提示是否过期由那一帧的 clearUndoExpired
		// 在 UI 线程上判断,不在这里读 a.clearedAt。
		a.update()
	}()
}

// undoDeleteExpired reports whether the undo offer has outlived its window.
//
// 以栈顶(最近一次删除)为准:连着删几步时,窗口从最后一次删除重新计时
// ——否则删到第三步时前两条已经过期,而用户正看着"可以撤回"的提示。
func (a *app) undoDeleteExpired() bool {
	last, ok := a.lastStepUndo()
	if !ok || last.at.IsZero() {
		return false
	}
	return time.Since(last.at) > undoDeleteWindow
}

// scheduleUndoExpiry 排一次重画,让撤回条到点自己消失。
func (a *app) scheduleUndoExpiry() {
	if _, ok := a.lastStepUndo(); !ok {
		return
	}
	go func() {
		time.Sleep(undoDeleteWindow + 100*time.Millisecond)
		// 同上:排一帧,过期判断留在 UI 线程。
		a.update()
	}()
}

// journalKey 是日志文件的身份 (路径, 大小, mtime)。原子写(rename)会换
// inode 并更新 mtime,所以这三个值足以判断"文件变了没有"。
func (a *app) journalKey() string {
	if a.settings.Journal == "" {
		return ""
	}
	st, err := os.Stat(a.settings.Journal)
	if err != nil {
		return "missing:" + a.settings.Journal
	}
	return fmt.Sprintf("%s|%d|%d", a.settings.Journal, st.Size(), st.ModTime().UnixNano())
}

// batchSummary 只回答一个问题:这批一共有多少文件。
// 计数以前说三遍(右栏工具栏「N 个文件」+ 每个分组头「N 个文件」+
// 底栏「N 个将更名」),而"几个会改名"在底栏又说了一遍。现在分工是:
// 标题栏右侧=总数,分组头=每组数,底栏=将更名/有问题——各说一次。
func (a *app) batchSummary() string {
	if len(a.files) == 0 {
		return ""
	}
	return fmt.Sprintf("%d 个文件", len(a.files))
}

// confirmStale reports whether a pending second-click confirmation has
// outlived its window. 防错提示挂着不走,等于把"再点一下就删"的按钮
// 永远留在屏幕上——三秒内没点就当用户改主意了。
func (a *app) confirmStale() bool {
	return !a.confirmAt.IsZero() && time.Since(a.confirmAt) > 3*time.Second
}

// armConfirm 记下确认窗口的起点,并收回另一个待确认的动作——
// 同时挂着两个"再点一下就删"是没道理的状态。
func (a *app) armConfirm(which string) {
	a.confirmClear = which == "clear"
	a.confirmChosen = which == "chosen"
	a.confirmUndo = which == "undo"
	a.confirmApply = which == "apply"
	a.confirmAt = time.Now()
	// 界面只在有事件时重画。用户点完第一下就撒手,没有事件,
	// confirmStale 永远没机会跑,确认态就一直挂着。所以自己排一次重画。
	go func() {
		time.Sleep(3*time.Second + 100*time.Millisecond)
		// 只要求重画,不读 a.confirmAt:那一帧里的 confirmStale 会在
		// UI 线程上判断这次确认是否已经过期。读它就成了跨线程读。
		a.update()
	}()
}

// dropConfirm 收回所有二次确认态。
func (a *app) dropConfirm() {
	a.confirmClear = false
	a.confirmChosen = false
	a.confirmUndo = false
	a.confirmApply = false
	a.confirmFlow = false
	a.confirmDeleteFlow = ""
	a.confirmAt = time.Time{}
}

// dirMode reports whether the list is a folder-rename batch, and fileMode
// whether it is (or is still empty and could become) a file batch.
func (a *app) dirMode() bool {
	return len(a.files) > 0 && a.files[0].isDir
}

func (a *app) fileMode() bool {
	return len(a.files) > 0 && !a.files[0].isDir
}

// hasAIStep reports whether any step needs the network (<AI:...>).
func (a *app) hasAIStep() bool { return specsNeedAI(a.stepSpecs()) }

// journalInfoNames 是"还能回滚的那批"的名字,只用来数个数。
func (a *app) journalInfoNames() []string {
	sum, ok := a.journalInfo()
	if !ok {
		return nil
	}
	return sum.Names
}

// journalExists: 回滚只在真有日志可回滚时可用.
// 只看文件在不在不够——上一次执行如果全失败,日志里是空列表,
// 按钮却亮着,点下去一个文件也不动还报"已撤销"。
func (a *app) journalExists() bool {
	_, ok := a.journalInfo()
	return ok
}

// journalInfo 读出日志里还能回滚的那一批:时间、几个文件、都是谁。
// 界面上"撤销上次"要能说出这些,而不是三个字的哑按钮。
func (a *app) journalInfo() (core.JournalSummary, bool) {
	if a.settings.Journal == "" {
		return core.JournalSummary{}, false
	}
	key := a.journalKey()
	if a.journalCacheOK && a.journalCacheKey == key {
		return a.journalCache, true
	}
	sum, ok := core.ReadJournalSummary(a.settings.Journal)
	if !ok {
		// 空日志/读不到:记住"这一版没有可撤回的",下次同样的文件状态
		// 不必再解析一遍。文件一变 key 就变,不会把"后来写进去的"漏掉。
		a.journalCache, a.journalCacheKey, a.journalCacheOK = core.JournalSummary{}, key, false
		return sum, false
	}
	a.journalCache, a.journalCacheKey, a.journalCacheOK = sum, key, true
	return sum, true
}

// undoTip 是"撤销上次"悬停时的说明:什么时候改的、前三个文件名。
// 点之前就该知道要点掉什么。
func (a *app) undoTip(sum core.JournalSummary) string {
	tip := shortcutTip("Ctrl+Z")
	if len(sum.Names) == 0 {
		return tip + " · 没有可撤销的记录"
	}
	if !sum.Time.IsZero() {
		tip = sum.Time.Format("01-02 15:04") + " 的更名 · " + tip
	}
	n := len(sum.Names)
	shown := sum.Names
	if len(shown) > 3 {
		shown = shown[:3]
	}
	tip += "\n" + strings.Join(shown, "\n")
	if n > len(shown) {
		tip += fmt.Sprintf("\n…等 %d 个文件", n)
	}
	return tip
}

// applySnapshot 是"这一轮执行"的全部输入,在 UI 线程上取好再交给 worker。
// worker 不读 a.ops/a.files:那是界面状态,和这一帧的构建是同一份内存。
type applySnapshot struct {
	plan    []core.RenameOp
	journal string
	snap    planSnapshot
}

// beginApply 在 UI 线程上立起忙碌态并取快照。applying 是"已经有一次执行
// 在路上"的闸门:连按两次 Ctrl+Enter 时第二下必须当场退出,而不是把
// 同一批文件再改一遍(第二遍会把每个目标都撞成"已存在同名文件")。
func (a *app) beginApply() (*applySnapshot, bool) {
	if a.applying || a.busy {
		return nil, false
	}
	a.applying = true
	a.busy = true
	a.busyStart = time.Now()
	a.busyDone, a.busyTotal = 0, len(a.ops)
	return &applySnapshot{
		plan:    append([]core.RenameOp(nil), a.ops...),
		journal: a.settings.Journal,
		snap:    a.snapshotPlan(),
	}, true
}

// endApply 收回忙碌态。applying 要留到 finishApply 之后再清,否则
// "忙碌态已消失、结果还没落地"这一帧里,第二下执行会从同一个起点重来。
func (a *app) endApply() {
	a.busy = false
	a.busyStart = time.Time{}
	a.busyDone, a.busyTotal = 0, 0
}

// finishApply 把执行结果合并回 a.ops/a.files 并写底栏。只在 UI 线程上跑。
func (a *app) finishApply(s *applySnapshot, rep core.ApplyReport, err error) {
	defer func() { a.applying = false }()
	a.endApply()
	// 结果按快照的座位号合并回去。计划在这期间被换掉(理论上被闸门挡住,
	// 但不赌)时不能按座位号合并——那会把 A 的结果写进 B 的行里。
	if a.planMatches(s.snap) {
		for i := range s.plan {
			if i >= len(a.ops) {
				break
			}
			a.ops[i] = s.plan[i]
		}
	}
	// 先把磁盘上的结果落到界面:**不管 err 是什么**。err 是"日志没写成"
	// 那一类收尾错误,而 os.Rename 已经发生了——旧代码在 err != nil 时
	// 整段跳过刷新,于是行里还显示旧名字、底栏写着"执行出错",磁盘上
	// 却已经是新名字,界面和磁盘当场对不上。
	if rep.Renamed > 0 {
		a.applied = true
		a.appliedAt = time.Now()
		a.appliedCount = rep.Renamed
		for i := range a.files {
			if i < len(a.ops) && a.ops[i].Applied {
				fi := statFileKeepGroup(filepath.Join(a.ops[i].Dir, a.ops[i].NewName), a.files[i].group)
				fi.order = a.files[i].order
				a.files[i] = fi
			}
		}
		a.assignExtColors(a.currentTheme())
		a.startFlash()
	} else {
		// 一个都没改成就没有"刚才那批"可撤回:横幅不该亮着。
		a.applied, a.appliedAt, a.appliedCount = false, time.Time{}, 0
	}
	// 数字直接来自执行者:它在 os.Rename 成功的那一刻就记了一笔。
	// 以前是回头遍历 plan 看 op.Applied 反推,那是可变状态——绕过
	// 主按钮的 Disabled 重入一次,就能得到"底栏绿字成功、满屏行里
	// 写着失败"。现在计数和磁盘上发生的事是同一次观测。
	var parts []string
	if rep.Renamed > 0 {
		parts = append(parts, fmt.Sprintf("成功 %d", rep.Renamed))
	}
	if rep.Failed > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d", rep.Failed))
	}
	if rep.Skipped > 0 {
		// 跳过的是"进来就带着上一轮错误、这一轮没试"的行:它们不是这次
		// 的失败,但也没改成,底栏必须说,否则"成功 3"会让人以为整批
		// 都处理完了。
		parts = append(parts, fmt.Sprintf("跳过 %d", rep.Skipped))
	}
	switch {
	case err != nil && rep.Renamed == 0:
		a.status = "执行出错：" + err.Error()
		if len(parts) > 0 {
			a.status += "（" + strings.Join(parts, "，") + "）"
		}
	case err != nil:
		// 已经改了一部分,日志却没写成:两件事都要说。日志没更新意味着
		// 下一次「撤销上次」可能对不上,这比"执行出错"更值得用户注意。
		a.status = strings.Join(parts, "，") + "；日志未能更新：" + err.Error()
	case len(parts) == 0:
		a.status = "没有文件需要更名"
	default:
		// 一次干净的成功不该带"失败 0"这条尾巴:它读起来像"出了 0 个
		// 错",而用户扫底栏时只认"失败"两个字——见到就要去找是哪几个
		// 文件出了问题。没有失败就一个字都不提。
		a.status = strings.Join(parts, "，")
		if rep.Renamed > 0 {
			// 只有真的写了日志才有"撤销上次"这条路。日志路径为空时
			// ApplyPlanReport 直接跳过写盘,这时再承诺撤销就是把用户
			// 引向一个按下去什么也不会发生的按钮。
			if strings.TrimSpace(s.journal) != "" {
				a.status += "；可用“撤销上次”退回"
			} else {
				a.status += "；未记录操作日志，无法通过“撤销上次”退回"
			}
		}
	}
	// 改名之后 a.files 里的路径全变了,计划的"文件清单摘要"也要跟着换,
	// 否则下一帧会把一份刚执行完的计划判成过期。
	a.bumpFiles()
	a.storePlan(a.ops, a.snapshotPlan())
	// 日志刚被重写:缓存的"上次那批"立刻失效。
	a.journalCacheOK = false
}

// apply 同步执行一整批,给测试与无窗口路径用。
func (a *app) apply() {
	s, ok := a.beginApply()
	if !ok {
		return
	}
	a.update()
	rep, err := core.ApplyPlanReport(s.plan, s.journal, func(done, total int) {
		a.busyDone, a.busyTotal = done, total
		a.update()
	})
	a.finishApply(s, rep, err)
	a.update()
}

// startApply 是窗口里的那条路:状态在 UI 线程上立好,磁盘 IO 在后台,
// 收尾再投回 UI 线程。动几百个文件时界面不会僵住。
func (a *app) startApply() {
	s, ok := a.beginApply()
	if !ok {
		return
	}
	a.update()
	go func() {
		rep, err := core.ApplyPlanReport(s.plan, s.journal, func(done, total int) {
			a.onUI(func() {
				a.busyDone, a.busyTotal = done, total
			})
		})
		a.onUI(func() {
			a.finishApply(s, rep, err)
			a.update()
		})
	}()
}

func (a *app) beginUndo() bool {
	if a.applying || a.busy {
		return false
	}
	a.applying = true
	a.busy = true
	a.busyStart = time.Now()
	return true
}

// finishUndo 按"确实退回去了"的那些更新界面。只在 UI 线程上跑。
func (a *app) finishUndo(rep core.UndoReport, err error) {
	defer func() { a.applying = false }()
	a.busy = false
	a.busyStart = time.Time{}
	// 只按"确实退回去了"的那些更新界面。以前是遍历所有 Applied 的行
	// 一起改成旧名——部分失败时,没退成的文件也会被画成旧名,而它其实
	// 还叫新名字,界面和磁盘当场对不上。
	restored := make(map[string]bool, len(rep.Restored))
	for _, name := range rep.Restored {
		restored[name] = true
	}
	for i := range a.ops {
		if !a.ops[i].Applied || !restored[a.ops[i].NewName] || i >= len(a.files) {
			continue
		}
		fi := statFileKeepGroup(filepath.Join(a.ops[i].Dir, a.ops[i].OldName), a.files[i].group)
		fi.order = a.files[i].order
		a.files[i] = fi
		a.ops[i].Applied = false
	}
	a.assignExtColors(a.currentTheme())
	// 横幅说的是"刚才执行了哪一批",回滚之后那句话已经不成立——哪怕
	// 只退了一部分,剩下的也由底栏的「撤销上次（N 个）」接着说,那里
	// 的数字直接来自日志,比横幅可靠。
	a.applied, a.appliedAt, a.appliedCount = false, time.Time{}, 0
	switch {
	case len(rep.Restored) > 0 && len(rep.Failed) > 0:
		// 尽力而为的回滚可能只退了一部分,状态里必须说清退了多少,
		// 而不是一句"回滚失败"让用户以为文件没动过。
		a.status = fmt.Sprintf("撤销部分完成：%d 个已退回，%d 个没退成（%s）",
			len(rep.Restored), len(rep.Failed), strings.Join(rep.Failed, "; "))
	case len(rep.Restored) > 0 && err != nil:
		// 文件退回去了,但日志没写成功:下次再点回滚会对着已经改回旧名的
		// 文件再 rename 一次而失败。这件事必须说出来。
		a.status = fmt.Sprintf("已撤销 %d 个，但日志未能更新：%v", len(rep.Restored), err)
	case len(rep.Restored) > 0:
		a.status = fmt.Sprintf("已撤销 %d 个", len(rep.Restored))
	case err != nil:
		a.status = "撤销失败：" + err.Error()
	default:
		a.status = "没有可撤销的更名"
	}
	// 撤销把路径换回旧名了:计划的清单摘要跟着换,否则这一帧之后
	// "执行更名"会被判成"文件变了",撤销完反而不让再执行。
	a.bumpFiles()
	a.storePlan(a.ops, a.snapshotPlan())
	a.journalCacheOK = false
}

// undo 同步撤销,给测试与无窗口路径用。
func (a *app) undo() {
	if !a.beginUndo() {
		return
	}
	a.update()
	rep, err := core.UndoJournalReport(a.settings.Journal)
	a.finishUndo(rep, err)
	a.update()
}

// startUndo 是窗口里的那条路:日志读取与改名在后台,收尾回到 UI 线程。
func (a *app) startUndo() {
	if !a.beginUndo() {
		return
	}
	journal := a.settings.Journal
	a.update()
	go func() {
		rep, err := core.UndoJournalReport(journal)
		a.onUI(func() {
			a.finishUndo(rep, err)
			a.update()
		})
	}()
}

const (
	// undoDeleteWindow 是"删掉的步骤还能撤回"的窗口。
	// 比二次确认的 3 秒长一些:撤回是给"我点错了"留的余地,而人意识
	// 到自己点错往往要看完那一步消失之后的列表才反应过来。
	undoDeleteWindow = 8 * time.Second

	// flashDuration 是一行"刚改完"高亮的总时长。报告建议 120–160ms,
	// 那是单行的节奏;这里整批行同时亮,需要更长一点才看得出
	// "这些一起变了",所以取 320ms。
	flashDuration = 320 * time.Millisecond
	flashStep     = 40 * time.Millisecond
)
