package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ncreamer/core"
)

// 计划是按"这一份有序清单"算出来的:成员换了位置,第 i 份计划就不再
// 属于第 i 个文件。只比数量时,重排之后旧计划会被当成有效,执行下去
// 就是把 A 的新名字写到 B 上——批量里最不可挽回的一种错。
func TestPlanGateCatchesReorder(t *testing.T) {
	dir := t.TempDir()
	pa := filepath.Join(dir, "A.txt")
	pb := filepath.Join(dir, "B.txt")
	writeTestFile(t, pa, "a")
	writeTestFile(t, pb, "b")

	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings()}
	a.addPaths([]string{pa, pb})
	a.steps = []guiRule{step("case.lower")}
	a.preview()
	if a.planStale() {
		t.Fatalf("刚算完的计划就被判成过期(planGen=%d filesGen=%d)", a.planGen, a.filesGen)
	}

	// 拖动重排:文件数一个没变。
	a.files[0], a.files[1] = a.files[1], a.files[0]
	if !a.planStale() {
		t.Fatal("重排之后旧计划仍被判成有效:执行会把新名字写到别的文件上")
	}
}

// 等量替换:删掉一个再加一个,数量还是 2。以前只比 len(files),这种情况
// 会被当成"计划没问题"。
func TestPlanGateCatchesEqualSizeReplacement(t *testing.T) {
	dir := t.TempDir()
	pa := filepath.Join(dir, "A.txt")
	pb := filepath.Join(dir, "B.txt")
	pc := filepath.Join(dir, "C.txt")
	for _, p := range []string{pa, pb, pc} {
		writeTestFile(t, p, "x")
	}

	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings()}
	a.addPaths([]string{pa, pb})
	a.steps = []guiRule{step("case.lower")}
	a.preview()
	if a.planStale() {
		t.Fatal("刚算完的计划就被判成过期")
	}

	a.files[1] = statFile(pc) // 换人,不换数量
	if !a.planStale() {
		t.Fatal("等量替换之后旧计划仍被判成有效")
	}
}

// 执行期间外部拖进来的文件必须排队,不能当场改动 a.files:a.ops 与
// a.files 是按下标对齐的,中途插一行,后面每一行都错位。
func TestDropDuringApplyStaysQueued(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "a.txt")
	p2 := filepath.Join(dir, "b.txt")
	writeTestFile(t, p1, "a")
	writeTestFile(t, p2, "b")

	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.addPaths([]string{p1})

	a.applying = true
	a.queueDrop(p2)
	a.drainPendingDrop()
	if len(a.files) != 1 {
		t.Fatalf("执行期间文件清单被改了:%d 个文件", len(a.files))
	}
	if len(a.pendingDrop) != 1 {
		t.Fatal("排队中的路径被丢掉了")
	}

	a.applying = false
	a.drainPendingDrop()
	if len(a.files) != 2 {
		t.Fatalf("执行结束后排队路径没有加进来:%d 个文件", len(a.files))
	}
}

// 连按执行只许改一遍。第二下必须当场退出,而不是把已经改好的名字再
// 撞一次"目标已存在同名文件"。
func TestDoubleApplyRunsOnce(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "A.TXT")
	writeTestFile(t, p, "x")

	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(dir, "journal.json")
	a.addPaths([]string{p})
	a.steps = []guiRule{step("case.lower")}
	tt := ui.NewTester(a.view, 1200, 720)
	tt.Frame()
	a.preview()
	if !a.hasChanges() {
		t.Fatal("测试前提错误:应当有待更名的文件")
	}

	a.startApply()
	a.startApply() // 第二下:此时已经开始执行

	if !pumpUntil(tt, 3*time.Second, func() bool { return !a.applying && !a.busy }) {
		t.Fatal("执行没有收尾")
	}
	tt.Frame()

	want := "成功 1；可用“撤销上次”退回"
	if a.status != want {
		t.Fatalf("底栏 = %q, 期望 %q(连按把同一批改了第二遍)", a.status, want)
	}
	sum, ok := core.ReadJournalSummary(a.settings.Journal)
	if !ok || len(sum.Names) != 1 {
		t.Fatalf("日志里应当只有 1 条更名,实际 ok=%v names=%v", ok, sum.Names)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatalf("文件没有被更名: %v", err)
	}
}

// 执行结果只能合并回"它出发时那份计划"。计划在这期间被换掉的话,
// 按座位号合并会把 A 的结果写进 B 的行里。
func TestFinishApplyDoesNotMergeIntoAnotherPlan(t *testing.T) {
	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings()}
	a.files = []fileInfo{statFile(filepath.Join(t.TempDir(), "a.txt"))}
	a.ops = []core.RenameOp{{OldName: "a.txt", NewName: "A.txt"}}
	s, ok := a.beginApply()
	if !ok {
		t.Fatal("beginApply 被拒绝了")
	}
	// 换掉计划:代际号往前走,摘要也变了。
	a.ops = []core.RenameOp{{OldName: "zzz.txt", NewName: "ZZZ.txt"}}
	a.bumpFiles()
	a.storePlan(a.ops, a.snapshotPlan())

	a.finishApply(s, core.ApplyReport{Renamed: 1}, nil)
	if a.ops[0].Applied || a.ops[0].NewName != "ZZZ.txt" {
		t.Fatalf("结果被合并进了另一份计划:%+v", a.ops[0])
	}
}

// 慢模型跑完时清单可能已经不是开局那一个:结果按旧下标算,装上去就是
// 错位。宁可作废并说清楚,也不能把名字安到别的文件上。
func TestPreviewResultFromOldFileListIsDiscarded(t *testing.T) {
	a := &app{settings: defaultSettings()}
	a.files = []fileInfo{{path: "a.txt"}}
	snap := a.snapshotPlan()

	a.files = append(a.files, fileInfo{path: "b.txt"}) // 计算期间的拖放
	a.bumpFiles()

	a.commitPreview(previewOutcome{ops: []core.RenameOp{{OldName: "a.txt", NewName: "A.txt"}}}, snap)
	if len(a.ops) != 0 {
		t.Fatalf("旧清单的结果被装进了新清单:%+v", a.ops)
	}
	if !strings.Contains(a.status, "作废") {
		t.Fatalf("作废了却没说,底栏 = %q", a.status)
	}
}
