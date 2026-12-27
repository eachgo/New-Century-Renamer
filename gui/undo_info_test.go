package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ncreamer/core"
)

// 「撤销上次」不能是三个字的哑按钮:它得说清是哪一次、几个文件。
// 日志里本来就写着时间与完整清单,以前 GUI 一次都没读过。
func TestUndoButtonShowsWhatItWillUndo(t *testing.T) {
	dir := t.TempDir()
	a := &app{stepSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(dir, "journal.json")

	var ops []core.RenameOp
	for _, n := range []string{"01. THE UNION.flac", "02. Ali Baba.flac", "03. NIGHT FLOWER.flac"} {
		p := filepath.Join(dir, n)
		writeTestFile(t, p, "x")
		ops = append(ops, core.RenameOp{Dir: dir, OldName: n, NewName: n, Applied: true})
	}
	if err := core.WriteJournal(a.settings.Journal, ops); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.view, 1280, 720)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if !tt.HasText("撤销上次（3 个）") {
		t.Fatalf("回滚按钮没说明要回滚几个文件: %v", tt.Texts())
	}
}

// 点了「撤销上次」不能立刻动磁盘:先挂确认态,再点一次才真撤销。
// 回滚和清空列表一样是"动磁盘"的动作,不该一键生效。
func TestUndoNeedsConfirm(t *testing.T) {
	dir := t.TempDir()
	a := &app{stepSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(dir, "journal.json")

	old := filepath.Join(dir, "旧名.txt")
	writeTestFile(t, old, "x")
	op := core.RenameOp{Dir: dir, OldName: "旧名.txt", NewName: "新名.txt"}
	if err := core.ApplyPlan([]core.RenameOp{op}, a.settings.Journal); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "新名.txt")); err != nil {
		t.Fatalf("准备失败,改名没生效: %v", err)
	}

	tt := ui.NewTester(a.view, 1280, 720)
	// 确认之后回滚在后台跑:等它收尾再让 t.TempDir() 被删。
	settle(t, a, tt)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if err := tt.Click("撤销上次（1 个）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(dir, "新名.txt")); err != nil {
		t.Fatal("第一次点击就回滚了,应该只是进入确认态")
	}
	if !a.confirmUndo {
		t.Fatal("第一次点击未进入确认态")
	}
	if err := tt.Click("确认撤销 1 个?"); err != nil {
		t.Fatalf("找不到确认按钮: %v", err)
	}
	for i := 0; i < 20; i++ {
		tt.Frame()
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("第二次点击没有真的回滚: %v", err)
	}
}

// 悬停提示要说清是哪一批、前几个文件叫什么——点之前就该知道要点掉什么。
func TestUndoTipNamesTheBatch(t *testing.T) {
	a := &app{stepSel: -1, settings: defaultSettings()}
	sum := core.JournalSummary{
		Time:  time.Date(2026, 11, 13, 1, 20, 0, 0, time.Local),
		Names: []string{"a.flac", "b.flac", "c.flac", "d.flac"},
	}
	tip := a.undoTip(sum)
	for _, want := range []string{"11-13 01:20", "a.flac", "b.flac", "c.flac", "…等 4 个文件"} {
		if !contains(tip, want) {
			t.Fatalf("提示里缺 %q:\n%s", want, tip)
		}
	}
	if contains(tip, "d.flac") {
		t.Fatalf("提示里不该列出第 4 个文件:\n%s", tip)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// 日志默认路径必须是绝对的:相对路径跟着进程工作目录走,
// 换个目录启动就"撤销上次"不可用,或者撤销到别处记录里的文件。
func TestDefaultJournalIsAbsolute(t *testing.T) {
	p := defaultJournalPath()
	if !filepath.IsAbs(p) {
		t.Fatalf("默认日志路径不是绝对路径: %q", p)
	}
}

// 多批时才有历史入口:只有一批时点开看到的是一行和按钮上一模一样的东西。
func TestUndoHistoryEntryOnlyWithMultipleBatches(t *testing.T) {
	dir := t.TempDir()
	a := &app{stepSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(dir, "journal.json")
	writeTestFile(t, filepath.Join(dir, "a.txt"), "a")
	if _, err := core.ApplyPlanReport([]core.RenameOp{{Dir: dir, OldName: "a.txt", NewName: "a1.txt"}}, a.settings.Journal, nil); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.view, 1280, 720)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if tt.HasText("历史（") {
		t.Fatalf("只有一批时不该有历史入口: %v", tt.Texts())
	}

	// 第二批。
	writeTestFile(t, filepath.Join(dir, "b.txt"), "b")
	if _, err := core.ApplyPlanReport([]core.RenameOp{{Dir: dir, OldName: "b.txt", NewName: "b1.txt"}}, a.settings.Journal, nil); err != nil {
		t.Fatal(err)
	}
	a.journalCacheOK = false
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if !tt.HasText("历史（2 批）") {
		t.Fatalf("两批时应出现历史入口: %v", tt.Texts())
	}
}

// 打开历史弹窗要列出每一批,并且能一次退到指定批次。
func TestUndoHistoryListsBatchesAndUndoesToChosenOne(t *testing.T) {
	dir := t.TempDir()
	a := &app{stepSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(dir, "journal.json")
	for _, n := range []string{"a", "b", "c"} {
		old := n + ".txt"
		writeTestFile(t, filepath.Join(dir, old), n)
		if _, err := core.ApplyPlanReport([]core.RenameOp{{Dir: dir, OldName: old, NewName: n + "-1.txt"}}, a.settings.Journal, nil); err != nil {
			t.Fatal(err)
		}
	}
	a.journalCacheOK = false

	tt := ui.NewTester(a.view, 1280, 720)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if err := tt.Click("历史（3 批）"); err != nil {
		t.Fatalf("点击历史: %v", err)
	}
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !a.undoOpen {
		t.Fatal("历史弹窗应当打开")
	}
	for _, want := range []string{"第 1 批", "第 2 批", "第 3 批"} {
		if !tt.HasText(want) {
			t.Fatalf("弹窗里缺少 %q: %v", want, tt.Texts())
		}
	}

	// 选第 3 批 = 连退 3 批。
	if err := tt.Click("第 3 批"); err != nil {
		t.Fatalf("点击第 3 批: %v", err)
	}
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !a.confirmUndoSteps || a.pendingUndoSteps != 3 {
		t.Fatalf("应挂起「连退 3 批」的确认态, got confirm=%v steps=%d", a.confirmUndoSteps, a.pendingUndoSteps)
	}
	if err := tt.Click("确认连退 3 批?"); err != nil {
		t.Fatalf("点击确认: %v", err)
	}
	// 等「三批真的退回去了」这个结果,而不是等 !a.busy 这个瞬时状态。
	//
	// 以前等的是 !a.busy:可它在点击被处理之前就已经成立(撤销还没开始,
	// busy 自然还是 false),于是 pumpUntil 第一次检查就返回,等于没等;
	// 整包 -race 满载时更明显,后面那句"应已退回"就会偶发失败。改成把
	// 文件与日志一起作为结束条件:只有真正退完才算数,等待时长不再是
	// 正确性的一部分。
	restored := func() bool {
		for _, n := range []string{"a", "b", "c"} {
			if _, err := os.Stat(filepath.Join(dir, n+".txt")); err != nil {
				return false
			}
		}
		return core.JournalCount(a.settings.Journal) == 0
	}
	if !pumpUntil(tt, 10*time.Second, func() bool { return !a.busy && restored() }) {
		t.Fatalf("连退 3 批没有完成:busy=%v 剩余可撤=%d",
			a.busy, core.JournalCount(a.settings.Journal))
	}

	// 三批都退回去了,日志清空。
	for _, n := range []string{"a", "b", "c"} {
		if _, err := os.Stat(filepath.Join(dir, n+".txt")); err != nil {
			t.Fatalf("%s.txt 应已退回: %v", n, err)
		}
	}
	if n := core.JournalCount(a.settings.Journal); n != 0 {
		t.Fatalf("全部撤销后不该还有可撤销记录, got %d", n)
	}
}

// 弹窗关着时不该有副作用:openUndoHistory 只在有记录时打开。
func TestUndoHistoryOpenWithNoJournal(t *testing.T) {
	dir := t.TempDir()
	a := &app{stepSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(dir, "missing.json")
	a.openUndoHistory()
	if a.undoOpen {
		t.Fatal("没有日志时不该打开空弹窗")
	}
	if a.status != "没有可撤销的记录" {
		t.Fatalf("应说清没有记录, got %q", a.status)
	}
}
