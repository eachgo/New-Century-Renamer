package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 全失败的一次执行不该覆盖上一批的撤销记录——那是用户唯一的退路。
func TestApplyPlanKeepsJournalWhenNothingApplied(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")

	// 第一批:成功一个,日志里有记录
	p1 := filepath.Join(dir, "旧名字.txt")
	if err := os.WriteFile(p1, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan1 := runRules(t, []string{"replace=旧,新"}, []string{p1})
	if err := ApplyPlan(plan1, journal); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(journal); n != 1 {
		t.Fatalf("第一批后日志应有 1 条, got %d", n)
	}

	// 第二批:目标已存在,必然全部失败
	p2 := filepath.Join(dir, "占用.txt")
	blocked := filepath.Join(dir, "改名后.txt")
	os.WriteFile(p2, []byte("y"), 0o644)
	os.WriteFile(blocked, []byte("z"), 0o644) // 占住目标名
	plan2 := runRules(t, []string{"replace=占用,改名后"}, []string{p2})
	if err := ApplyPlan(plan2, journal); err != nil {
		t.Fatal(err)
	}
	for _, op := range plan2 {
		if op.Applied {
			t.Fatalf("不该有成功的: %+v", op)
		}
	}
	if n := JournalCount(journal); n != 1 {
		t.Fatalf("全失败后日志被覆盖了: 仍有 %d 条(应为上一批的 1 条)", n)
	}
	// 上一批仍然可以撤销
	if err := UndoJournal(journal); err != nil {
		t.Fatalf("上一批应仍可撤销: %v", err)
	}
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("撤销后旧名应回来: %v", err)
	}
}

// 空日志 / 不存在的日志都不能让界面以为"有东西可撤销"。
func TestJournalCountEmpty(t *testing.T) {
	dir := t.TempDir()
	if n := JournalCount(filepath.Join(dir, "nope.json")); n != 0 {
		t.Fatalf("不存在的日志应为 0, got %d", n)
	}
	empty := filepath.Join(dir, "empty.json")
	if err := WriteJournal(empty, nil); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(empty); n != 0 {
		t.Fatalf("空日志应为 0, got %d", n)
	}
}

// 撤销遇到单个失败要继续做完其余文件,并报出退了多少、哪些失败。
func TestUndoJournalBestEffort(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")

	var files []string
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	plan := runRules(t, []string{"replace=.txt,-new.txt"}, files)
	if err := ApplyPlan(plan, journal); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(journal); n != 3 {
		t.Fatalf("应有 3 条待撤销, got %d", n)
	}

	// 手动制造一个"改过的文件不见了"的失败:b-new.txt 被删掉
	if err := os.Remove(filepath.Join(dir, "b-new.txt")); err != nil {
		t.Fatal(err)
	}
	err := UndoJournal(journal)
	if err == nil {
		t.Fatal("有文件撤销不了时应当报错")
	}
	ue, ok := err.(*UndoError)
	if !ok {
		t.Fatalf("应返回 *UndoError, got %T: %v", err, err)
	}
	if ue.Done != 2 {
		t.Errorf("应已撤销 2 个, got %d (%v)", ue.Done, err)
	}
	if len(ue.Failed) != 1 || !strings.Contains(ue.Failed[0], "b-new.txt") {
		t.Errorf("失败清单应点名 b-new.txt, got %v", ue.Failed)
	}
	// 其余两个真的回去了
	for _, n := range []string{"a.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s 应当已撤销: %v", n, err)
		}
	}
	// 日志已标记为撤销过,再点一次不会再动任何文件
	if n := JournalCount(journal); n != 1 {
		t.Errorf("撤销后日志应只剩失败的那 1 条, got %d", n)
	}
}

// renameOne applies a single a.txt -> b.txt rename and returns its journal.
func renameOne(t *testing.T, dir string) (string, RenameOp) {
	t.Helper()
	src := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(src, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(dir, "j.json")
	plan := []RenameOp{{Dir: dir, OldName: "a.txt", NewName: "b.txt"}}
	if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
		t.Fatal(err)
	}
	return journal, plan[0]
}

// 撤销的第一条红线:旧名已经被用户的新文件占住时,绝不能覆盖它。
// Windows 的 os.Rename 会静默替换目标,这一步只能靠调用前的检查。
func TestUndoRefusesWhenOldNameOccupied(t *testing.T) {
	dir := t.TempDir()
	journal, _ := renameOne(t, dir)

	// 用户在执行之后又新建了一个同名文件
	old := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(old, []byte("NEW-USER-WORK"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := UndoJournalReport(journal)
	if err != nil {
		t.Fatalf("整批错误不该返回: %v", err)
	}
	if len(rep.Restored) != 0 || len(rep.Failed) != 1 {
		t.Fatalf("应拒绝撤销, rep=%+v", rep)
	}
	if !strings.Contains(rep.Failed[0], "没有覆盖") {
		t.Errorf("失败原因应说明没有覆盖: %q", rep.Failed[0])
	}
	if b, _ := os.ReadFile(old); string(b) != "NEW-USER-WORK" {
		t.Fatalf("用户的新文件被改动了: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(b) != "ORIGINAL" {
		t.Fatalf("改名后的文件不该被移动: %q", b)
	}
	// 拒绝之后日志仍是可撤销的(等用户处理掉冲突再退)
	if n := JournalCount(journal); n != 1 {
		t.Errorf("拒绝撤销不该把记录标记成已撤销, got %d", n)
	}
}

// 撤销的第二条红线:新名下面的文件已经被换成别的东西时,不能把它当成
// 自己改过的文件搬回旧名。
func TestUndoRefusesWhenNewNameReplaced(t *testing.T) {
	dir := t.TempDir()
	journal, _ := renameOne(t, dir)

	newPath := filepath.Join(dir, "b.txt")
	if err := os.Remove(newPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("STRANGER"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := UndoJournalReport(journal)
	if err != nil {
		t.Fatalf("整批错误不该返回: %v", err)
	}
	if len(rep.Restored) != 0 || len(rep.Failed) != 1 {
		t.Fatalf("应拒绝撤销, rep=%+v", rep)
	}
	if !strings.Contains(rep.Failed[0], "外部修改") {
		t.Errorf("失败原因应说明内容已变: %q", rep.Failed[0])
	}
	if b, _ := os.ReadFile(newPath); string(b) != "STRANGER" {
		t.Fatalf("陌生文件被移动了: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err == nil {
		t.Fatal("陌生文件不该被改成旧名")
	}
}

// 同尺寸、同 mtime 附近但内容不同的文件也要挡住:指纹比的是内容。
func TestUndoRefusesModifiedContent(t *testing.T) {
	dir := t.TempDir()
	journal, _ := renameOne(t, dir)
	newPath := filepath.Join(dir, "b.txt")
	// 长度与原来一样("ORIGINAL" 8 字节),只改内容
	if err := os.WriteFile(newPath, []byte("TAMPERED"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, _ := UndoJournalReport(journal)
	if len(rep.Restored) != 0 || len(rep.Failed) != 1 {
		t.Fatalf("内容变了仍被撤销: %+v", rep)
	}
	if b, _ := os.ReadFile(newPath); string(b) != "TAMPERED" {
		t.Fatalf("被改过的文件被搬走了: %q", b)
	}
}

// 旧版日志没有指纹:仍要拒绝覆盖,只是无法再做身份校验。
func TestUndoLegacyJournalRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "old.json")
	j := journalFile{Time: "2026-01-01T00:00:00Z", Renames: []RenameOp{
		{Dir: dir, OldName: "a.txt", NewName: "b.txt", Applied: true},
	}}
	b, _ := json.Marshal(j)
	if err := os.WriteFile(journal, b, 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("USER"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("RENAMED"), 0o644)

	rep, err := UndoJournalReport(journal)
	if err != nil {
		t.Fatalf("整批错误不该返回: %v", err)
	}
	if len(rep.Failed) != 1 || len(rep.Restored) != 0 {
		t.Fatalf("旧日志也不该覆盖已占用的旧名: %+v", rep)
	}
	if c, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(c) != "USER" {
		t.Fatalf("用户文件被覆盖: %q", c)
	}
}

// 中途崩溃:主日志还没写,但 .partial 里已经有改过名的记录,仍要能退。
func TestUndoJournalRecoversAfterCrashMidBatch(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")
	src := filepath.Join(dir, "a.txt")
	os.WriteFile(src, []byte("ORIGINAL"), 0o644)
	os.Rename(src, filepath.Join(dir, "b.txt"))
	fp, err := fingerprintFile(filepath.Join(dir, "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// 模拟"第二个文件改到一半进程被杀":主日志从未写
	op := RenameOp{Dir: dir, OldName: "a.txt", NewName: "b.txt", Applied: true, FP: &fp}
	if err := appendJournalOp(journal, op); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(journal); n != 1 {
		t.Fatalf("增量日志应算作可撤销, got %d", n)
	}
	if err := UndoJournal(journal); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(src); string(b) != "ORIGINAL" {
		t.Fatalf("崩溃后没能退回: %q", b)
	}
	if _, err := os.Stat(journalPartialPath(journal)); !os.IsNotExist(err) {
		t.Fatalf("撤销完应清掉 .partial, err=%v", err)
	}
}

// 整批成功但 .partial 没删掉(删除失败)时,不能把同一批撤销两遍。
func TestUndoIgnoresPartialLeftoverOfFinishedBatch(t *testing.T) {
	dir := t.TempDir()
	journal, op := renameOne(t, dir)
	// 重新造一份与主日志同内容的 partial
	os.Remove(journalPartialPath(journal))
	if err := appendJournalOp(journal, op); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(journal); n != 1 {
		t.Fatalf("同一批只该算一次, got %d", n)
	}
	if err := UndoJournal(journal); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(journal); n != 0 {
		t.Fatalf("撤销后不该还有可撤销记录, got %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatalf("撤销后旧名应回来: %v", err)
	}
}

// 日志写入必须是原子替换:中途不留半截文件,也不留临时文件。
func TestJournalWriteLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	journal, _ := renameOne(t, dir)
	left, err := filepath.Glob(filepath.Join(dir, "."+filepath.Base(journal)+".tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) > 0 {
		t.Fatalf("原子写留下了临时文件: %v", left)
	}
	var jf journalFile
	b, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &jf); err != nil {
		t.Fatalf("日志不是完整 JSON: %v", err)
	}
	if len(jf.Renames) != 1 || jf.Renames[0].FP == nil {
		t.Fatalf("日志应带指纹: %+v", jf.Renames)
	}
}
