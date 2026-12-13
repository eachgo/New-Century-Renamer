package core

import (
	"encoding/json"
	"fmt"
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

// 撤销过的记录(applied:false)不能证明"这一批已经落盘"。把同一对名字再
// 改一次、中途崩溃时,.partial 必须被当成待撤销的一批保留下来并能退回去,
// 而不是当成上一批的残留删掉——那会让"改名→撤销→再改名+崩溃"这一串
// 操作把磁盘状态变成不可撤销。
func TestUndoDoesNotDropPartialWhenMainHasRevertedSameTriple(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")
	oldPath := filepath.Join(dir, "a.txt")
	newPath := filepath.Join(dir, "b.txt")

	// 第一批:改名成功,主日志记一条 applied:true。
	if err := os.WriteFile(oldPath, []byte("FIRST"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := []RenameOp{{Dir: dir, OldName: "a.txt", NewName: "b.txt"}}
	if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(journal); n != 1 {
		t.Fatalf("第一批后应有 1 条可撤销记录, got %d", n)
	}

	// 撤销:文件退回旧名,主日志留下同一个三元组,但 applied:false。
	if _, err := UndoJournalReport(journal); err != nil {
		t.Fatal(err)
	}
	if n := JournalCount(journal); n != 0 {
		t.Fatalf("撤销后不该还有可撤销记录, got %d", n)
	}
	raw, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"applied":true`) {
		t.Fatalf("撤销后主日志不该留下 applied:true:\n%s", raw)
	}

	// 第二批:把同一个 a.txt 再改成 b.txt(内容不同 → 指纹也不同),
	// 只写下 .partial 就"崩溃"——主日志还停在上一批的 applied:false。
	if err := os.WriteFile(oldPath, []byte("SECOND"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}
	fp, err := fingerprintFile(newPath)
	if err != nil {
		t.Fatal(err)
	}
	op := RenameOp{Dir: dir, OldName: "a.txt", NewName: "b.txt", Applied: true, FP: &fp}
	if err := appendJournalOp(journal, op); err != nil {
		t.Fatal(err)
	}

	// 关键断言:.partial 不能被当成"上一批已完成"删掉。
	top, fromPartial, err := readTopJournal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if !fromPartial {
		t.Fatal("崩溃留下的 .partial 应被当成待撤销的一批")
	}
	if len(top.Renames) != 1 || !top.Renames[0].Applied {
		t.Fatalf("待撤销记录不对: %+v", top.Renames)
	}
	if _, err := os.Stat(journalPartialPath(journal)); err != nil {
		t.Fatalf(".partial 被误删了: %v", err)
	}
	if n := JournalCount(journal); n != 1 {
		t.Fatalf("崩溃后应能撤销 1 个, got %d", n)
	}

	// 撤销必须真的把文件退回去,内容还是第二批的。
	if err := UndoJournal(journal); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatalf("撤销后旧名不在: %v", err)
	}
	if string(b) != "SECOND" {
		t.Fatalf("撤销后内容 = %q, 应为 SECOND", b)
	}
	if _, err := os.Stat(journalPartialPath(journal)); !os.IsNotExist(err) {
		t.Fatalf("撤销完应清掉 .partial, err=%v", err)
	}
}

// journalHasAll 的三条判据:主日志必须 applied:true、partial 的指纹必须
// 能对上、旧版无指纹的 partial 退回三键比较。
func TestJournalHasAllRequiresAppliedAndFingerprint(t *testing.T) {
	fp1 := &Fingerprint{Size: 1, Hash: "aaa"}
	fp2 := &Fingerprint{Size: 2, Hash: "bbb"}
	main := []RenameOp{{Dir: "d", OldName: "a", NewName: "b", Applied: true, FP: fp1}}
	partial := []RenameOp{{Dir: "d", OldName: "a", NewName: "b", Applied: true, FP: fp1}}
	if !journalHasAll(main, partial) {
		t.Fatal("同三元组 + 同指纹应算已完成")
	}

	partial[0].FP = fp2
	if journalHasAll(main, partial) {
		t.Fatal("指纹不同是另一批改名,不能算已完成")
	}

	partial[0].FP = fp1
	main[0].Applied = false
	if journalHasAll(main, partial) {
		t.Fatal("主日志里撤销过的记录不能算已完成")
	}

	main[0].Applied = true
	main[0].FP = nil
	if journalHasAll(main, partial) {
		t.Fatal("主日志没有指纹、partial 有指纹时不能算已完成")
	}

	// 旧版 partial 没有指纹:保留原来的三键比较,不然升级后第一次崩溃
	// 就会因为"主日志没指纹"而把已完成的一批重放一遍。
	partial[0].FP = nil
	main[0].FP = nil
	if !journalHasAll(main, partial) {
		t.Fatal("两边都无指纹时应按三键比较")
	}

	// partial 里 applied:false 的条目没有撤销价值,不该影响判断。
	partial[0].Applied = false
	if journalHasAll(main, partial) {
		t.Fatal("全部 applied:false 的 partial 不构成一个已完成批")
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

// 连续三批更名后逐批撤销三次,必须全部还原;而且每一批只退自己那一批。
func TestMultiBatchUndoRestoresEachBatchInTurn(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")

	// 三批互不相干的文件,各自改成不同名字。
	batches := [][2]string{{"a.txt", "A1.txt"}, {"b.txt", "B1.txt"}, {"c.txt", "C1.txt"}}
	for _, b := range batches {
		p := filepath.Join(dir, b[0])
		if err := os.WriteFile(p, []byte(b[0]), 0o644); err != nil {
			t.Fatal(err)
		}
		plan := []RenameOp{{Dir: dir, OldName: b[0], NewName: b[1]}}
		if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
			t.Fatal(err)
		}
	}
	sum, ok := ReadJournalSummary(journal)
	if !ok {
		t.Fatal("三批之后应可撤销")
	}
	if sum.Batches != 3 {
		t.Fatalf("应记 3 批, got %d", sum.Batches)
	}

	// 逐批撤销:最新的那批先退。
	for i := len(batches) - 1; i >= 0; i-- {
		b := batches[i]
		if err := UndoJournal(journal); err != nil {
			t.Fatalf("撤销第 %d 批失败: %v", i+1, err)
		}
		if _, err := os.Stat(filepath.Join(dir, b[0])); err != nil {
			t.Fatalf("第 %d 批的旧名应已回来: %v", i+1, err)
		}
		if _, err := os.Stat(filepath.Join(dir, b[1])); !os.IsNotExist(err) {
			t.Fatalf("第 %d 批的新名应已消失", i+1)
		}
		// 更早的批次还没动:它们的新名字还在。
		for j := 0; j < i; j++ {
			if _, err := os.Stat(filepath.Join(dir, batches[j][1])); err != nil {
				t.Fatalf("撤销第 %d 批时误动了第 %d 批", i+1, j+1)
			}
		}
	}
	if n := JournalCount(journal); n != 0 {
		t.Fatalf("全部撤销后不该还有可撤销记录, got %d", n)
	}
}

// 旧格式(只有 time + renames)必须照常能撤销。
func TestLegacySingleBatchJournalStillUndoes(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "legacy.json")
	p := filepath.Join(dir, "旧.txt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := []RenameOp{{Dir: dir, OldName: "旧.txt", NewName: "新.txt"}}
	if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
		t.Fatal(err)
	}
	// 把新格式压回旧格式:去掉 history,只留 time/renames。
	raw, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	var full map[string]any
	if err := json.Unmarshal(raw, &full); err != nil {
		t.Fatal(err)
	}
	delete(full, "history")
	legacy, _ := json.MarshalIndent(full, "", "  ")
	if err := os.WriteFile(journal, append(legacy, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	if n := JournalCount(journal); n != 1 {
		t.Fatalf("旧格式日志应可撤销 1 条, got %d", n)
	}
	if err := UndoJournal(journal); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("旧格式日志撤销后旧名应回来: %v", err)
	}
}

// 超过上限时截断最旧的批次,但栈顶永远是最新的那批。
func TestJournalHistoryTruncatesOldest(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")
	total := journalHistoryLimit + 5
	for i := 0; i < total; i++ {
		ops := []RenameOp{{Dir: dir, OldName: "x.txt", NewName: fmt.Sprintf("x%d.txt", i)}}
		if err := WriteJournal(journal, ops); err != nil {
			t.Fatal(err)
		}
	}
	j := readJournalFile(journal)
	if len(j.History) != journalHistoryLimit {
		t.Fatalf("历史应截到 %d 批, got %d", journalHistoryLimit, len(j.History))
	}
	top := j.History[len(j.History)-1]
	if top.Renames[0].NewName != fmt.Sprintf("x%d.txt", total-1) {
		t.Fatalf("栈顶应是最后一批, got %q", top.Renames[0].NewName)
	}
}

// -steps N 连续回退 N 批。
func TestUndoJournalSteps(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")
	for i := 0; i < 3; i++ {
		old := filepath.Join(dir, fmt.Sprintf("f%d.txt", i))
		os.WriteFile(old, []byte(old), 0o644)
		plan := []RenameOp{{Dir: dir, OldName: filepath.Base(old), NewName: fmt.Sprintf("g%d.txt", i)}}
		if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := UndoJournalSteps(journal, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Restored) != 2 {
		t.Fatalf("应退回 2 个, got %v", rep.Restored)
	}
	if n := JournalCount(journal); n != 1 {
		t.Fatalf("还剩 1 批可撤, got %d", n)
	}
}

func TestListJournalBatches(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")
	for i := 0; i < 2; i++ {
		old := filepath.Join(dir, fmt.Sprintf("h%d.txt", i))
		os.WriteFile(old, []byte(old), 0o644)
		plan := []RenameOp{{Dir: dir, OldName: filepath.Base(old), NewName: fmt.Sprintf("i%d.txt", i)}}
		if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
			t.Fatal(err)
		}
	}
	list := ListJournalBatches(journal)
	if len(list) != 2 {
		t.Fatalf("应列出 2 批, got %v", list)
	}
	if list[0].Index != 1 || list[1].Index != 2 {
		t.Fatalf("最新的一批应是第 1 行, got %+v", list)
	}
	if list[0].Count != 1 {
		t.Fatalf("每批 1 个文件, got %d", list[0].Count)
	}
}

// 部分失败时留在栈里的那一批必须"缩水",而不是被旧快照覆盖。
//
// syncTop 的方向是 History → Time/Renames。popJournalTop 的 keepBatch
// 分支如果只把翻过 applied:false 的 jf.Renames 交给 syncTop,写盘时会被
// History 栈顶那份旧 Renames 覆盖:退回去的文件重新变成可撤销,下一次
// 撤销会把它们再退一遍,更早的批次也跟着错位。
func TestPartialUndoShrinksTopBatchInHistory(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")

	// 第 1 批:一个文件。
	writeFile(t, dir, "first.txt", "first")
	if _, err := ApplyPlanReport([]RenameOp{{Dir: dir, OldName: "first.txt", NewName: "FIRST.txt"}}, journal, nil); err != nil {
		t.Fatal(err)
	}
	// 第 2 批:两个文件,其中一个撤销时会被冲突挡住。
	writeFile(t, dir, "second.txt", "second")
	writeFile(t, dir, "conflict.txt", "conflict")
	plan := []RenameOp{
		{Dir: dir, OldName: "second.txt", NewName: "second-renamed.txt"},
		{Dir: dir, OldName: "conflict.txt", NewName: "conflict-renamed.txt"},
	}
	if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
		t.Fatal(err)
	}
	if sum, ok := ReadJournalSummary(journal); !ok || sum.Batches != 2 {
		t.Fatalf("应有 2 批可撤, got %+v ok=%v", sum, ok)
	}

	// 在 conflict.txt 的原位放一个不同的文件:撤销这一条会被拒绝。
	// 名字必须和改名后的完全不同——Windows/macOS 的大小写不敏感卷上,
	// "conflict.txt" 与 "CONFLICT.txt" 是同一个文件,造不出冲突。
	writeFile(t, dir, "conflict.txt", "different content")
	rep, err := UndoJournalReport(journal)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Restored) != 1 || len(rep.Failed) != 1 {
		t.Fatalf("应退回 1 个、失败 1 个, got %+v", rep)
	}

	// 关键断言:第 2 批现在只剩那 1 个没退成的,而不是又变回 2 个。
	list := ListJournalBatches(journal)
	if len(list) != 2 {
		t.Fatalf("应仍是 2 批(第 2 批部分失败留在栈里), got %+v", list)
	}
	if list[0].Count != 1 {
		t.Fatalf("栈顶那批应缩到 1 个, got %d (%+v)", list[0].Count, list)
	}
	sum, ok := ReadJournalSummary(journal)
	if !ok {
		t.Fatal("栈顶仍有 1 个待撤销")
	}
	if len(sum.Names) != 1 || sum.Names[0] != "conflict-renamed.txt" {
		t.Fatalf("栈顶只剩 conflict-renamed.txt, got %v", sum.Names)
	}

	// 解决冲突后能退掉这一个,并弹栈;第 1 批仍完好可撤。
	if err := os.Remove(filepath.Join(dir, "conflict.txt")); err != nil {
		t.Fatal(err)
	}
	rep, err = UndoJournalReport(journal)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Restored) != 1 {
		t.Fatalf("冲突解决后应退回 1 个, got %+v", rep)
	}
	list = ListJournalBatches(journal)
	if len(list) != 1 {
		t.Fatalf("第 2 批应已弹出,只剩第 1 批, got %+v", list)
	}
	if list[0].Count != 1 {
		t.Fatalf("第 1 批应完好(1 个), got %+v", list)
	}
	if _, err := os.Stat(filepath.Join(dir, "FIRST.txt")); err != nil {
		t.Fatalf("第 1 批应仍可撤, FIRST.txt 应在: %v", err)
	}
}

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
