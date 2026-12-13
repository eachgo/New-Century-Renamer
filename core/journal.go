package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// journal keeps every applied rename so `ncreamer undo` can roll the whole
// batch back — the modern form of xTools' "check before apply" caution.
//
// 一次批量执行会写两个文件:主日志(整批完成后原子写入)和 .partial(每成功
// 一项就追加一行并 fsync)。程序中途崩溃/被杀时,主日志可能还没写,但那几个
// 已经改过名的文件在 .partial 里,仍然退得回去。

// journalFile 是撤销日志的磁盘格式。
//
// 旧版只有一批:Time + Renames。新版把每批放进 History(栈顶最新),同时
// 继续写 Time/Renames 指向栈顶那一批——这样旧版程序读到新文件仍然能
// "撤销上次",而不是把一个陌生字段当坏文件。读取时 History 为空而
// Renames 非空,就当成一批(旧格式)。
type journalFile struct {
	Time    string         `json:"time"`
	Renames []RenameOp     `json:"renames"`
	History []journalBatch `json:"history,omitempty"`
}

// journalBatch 是历史里的一批更名。
type journalBatch struct {
	Time    string     `json:"time"`
	Renames []RenameOp `json:"renames"`
}

// journalHistoryLimit 是保留的批次数。撤销是"刚刚做错了"的补救,不是
// 时间机器:留二十批足够覆盖一个下午的反复调整,再多只是把日志文件
// 撑大(每批都可能上千条指纹)。
const journalHistoryLimit = 20

// batches 把日志规范化成"按时间从旧到新"的批次列表,并让 Time/Renames
// 与栈顶保持一致。
func (j *journalFile) batches() []journalBatch {
	if len(j.History) == 0 {
		if len(j.Renames) == 0 {
			return nil
		}
		return []journalBatch{{Time: j.Time, Renames: j.Renames}}
	}
	out := make([]journalBatch, len(j.History))
	copy(out, j.History)
	return out
}

// syncTop 让兼容字段指向栈顶,并截断到上限。
func (j *journalFile) syncTop() {
	if len(j.History) > journalHistoryLimit {
		j.History = j.History[len(j.History)-journalHistoryLimit:]
	}
	if len(j.History) == 0 {
		j.Time, j.Renames = "", nil
		return
	}
	top := j.History[len(j.History)-1]
	j.Time, j.Renames = top.Time, top.Renames
}

// Fingerprint is what the file looked like when the rename landed: its size,
// modification time, and a content hash. Undo compares it again before moving
// anything back, so it can tell "the file we renamed" from "a different file
// that now happens to have the same name".
//
// The hash covers the whole file up to fingerprintWindow, and the first and
// last fingerprintWindow bytes beyond that: a batch renamer must not read a
// 4 GB video twice per file, and a replaced file that matches size, mtime and
// both ends is not a realistic accident.
//
// 符号链接:os.Stat 与 os.Open 都跟随链接,所以这里记录的是"链接指向的
// 内容"。撤销改的是链接名,目标内容被人动过就拒绝退回——这是保守但不会
// 丢数据的选择;代价是"指向的内容变了"和"链接被换成了普通文件"分不开。
// 真要区分得对链接单独建档,留给单独一轮,不在安全修复里顺手改语义。
type Fingerprint struct {
	Size      int64  `json:"size"`
	ModTimeNS int64  `json:"mtime_ns"`
	Hash      string `json:"sha256"`
}

const fingerprintWindow = 64 << 10

func fingerprintFile(path string) (Fingerprint, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Fingerprint{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Fingerprint{}, err
	}
	defer f.Close()
	h := sha256.New()
	size := st.Size()
	if size <= 2*fingerprintWindow {
		if _, err := io.Copy(h, f); err != nil {
			return Fingerprint{}, err
		}
	} else {
		if _, err := io.CopyN(h, f, fingerprintWindow); err != nil {
			return Fingerprint{}, err
		}
		if _, err := f.Seek(size-fingerprintWindow, io.SeekStart); err != nil {
			return Fingerprint{}, err
		}
		if _, err := io.CopyN(h, f, fingerprintWindow); err != nil {
			return Fingerprint{}, err
		}
	}
	return Fingerprint{
		Size:      size,
		ModTimeNS: st.ModTime().UnixNano(),
		Hash:      hex.EncodeToString(h.Sum(nil)),
	}, nil
}

// Matches reports whether path still holds the fingerprinted content. mtime is
// recorded for the failure message but not required to match: a backup tool
// that touches the file without changing it should not block an undo.
func (fp Fingerprint) Matches(path string) bool {
	other, err := fingerprintFile(path)
	if err != nil {
		return false
	}
	return fp.Size == other.Size && fp.Hash == other.Hash
}

// WriteJournal 追加一批更名到撤销栈。先读已有历史再写,所以连续执行
// 多批之后可以逐批退回,而不是只有最后一批能撤。
func WriteJournal(path string, ops []RenameOp) error {
	j := readJournalFile(path)
	j.History = append(j.batches(), journalBatch{Time: time.Now().Format(time.RFC3339), Renames: ops})
	j.syncTop()
	return writeJournalFile(path, j)
}

// readJournalFile 读日志,坏文件按"空历史"处理:写入端不能因为上一份
// 日志被外部工具改坏就拒绝记录这一批(那样这一批就永久不可撤销)。
func readJournalFile(path string) journalFile {
	b, err := os.ReadFile(path)
	if err != nil {
		return journalFile{}
	}
	var j journalFile
	if json.Unmarshal(b, &j) != nil {
		return journalFile{}
	}
	return j
}

func writeJournalFile(path string, j journalFile) error {
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(b, '\n'))
}

// writeFileAtomic writes b to path through a temporary file in the same
// directory, fsyncs it, and renames it into place. A crash therefore leaves
// either the old file or the new one, never a half-written journal.
func writeFileAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	_ = os.Chmod(name, 0o644)
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

func journalPartialPath(path string) string { return path + ".partial" }

// appendJournalOp records one successful rename before the batch as a whole
// ends. It is an append + fsync, so a crash during a 5000-file batch still
// leaves an undo record for every file already moved.
func appendJournalOp(path string, op RenameOp) error {
	b, err := json.Marshal(op)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(journalPartialPath(path), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// readPartialOps returns the ops recorded while a batch was running. A torn
// last line (the crash itself) is skipped instead of failing the whole undo.
func readPartialOps(path string) []RenameOp {
	b, err := os.ReadFile(journalPartialPath(path))
	if err != nil {
		return nil
	}
	var out []RenameOp
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var op RenameOp
		if json.Unmarshal([]byte(line), &op) != nil {
			continue
		}
		out = append(out, op)
	}
	return out
}

// readTopJournal returns the batch "撤销上次" should roll back. A non-empty
// partial file is that batch (the one in progress or interrupted); otherwise
// it is the last completed batch in the main journal.
//
// 返回的 journalFile 保留完整历史(History),调用方撤销栈顶之后只需要
// 弹掉那一批再写回,下面的批次仍然可撤。
func readTopJournal(path string) (journalFile, bool, error) {
	var jf journalFile
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &jf); err != nil {
			// A corrupt main journal must not silently answer "nothing to undo"
			// while a perfectly good partial record sits next to it.
			if len(readPartialOps(path)) == 0 {
				return journalFile{}, false, fmt.Errorf("日志文件已损坏：%w", err)
			}
			jf = journalFile{}
		}
	} else if !os.IsNotExist(err) {
		if len(readPartialOps(path)) == 0 {
			return journalFile{}, false, err
		}
	}
	partial := readPartialOps(path)
	if len(partial) == 0 {
		return jf, false, nil
	}
	if journalHasAll(jf.Renames, partial) {
		// Leftover of a batch that finished (the partial file could not be
		// removed): the main journal is complete and is the authoritative copy.
		_ = os.Remove(journalPartialPath(path))
		return jf, false, nil
	}
	// 崩溃留下的一批排在栈顶(最后):它是最新的,也是唯一还没写进历史的。
	out := jf
	out.History = append(jf.batches(), journalBatch{Time: jf.Time, Renames: partial})
	out.syncTop()
	return out, true, nil
}

// journalHasAll reports whether every undoable op in partial is already in main.
//
// 只认 Applied==true 的主日志记录。撤销过的记录仍然留在文件里(标志翻成
// false),它证明的是"这批曾经做过、后来退回去了",不是"这批已经落盘"。
// 以前只比 Dir/Old/New,于是"改名 → 撤销 → 再把同一对名字改一次、中途崩溃"
// 的 .partial 会被当成上一批的残留删掉,那几个已经改过名的文件就再也退不
// 回去了。
//
// partial 项带指纹时,主日志必须有一条指纹完全相同的记录:同名不同内容是
// 另一批改名,不能互相抵消。
func journalHasAll(main, partial []RenameOp) bool {
	have := make(map[string][]*Fingerprint, len(main))
	for _, op := range main {
		if !op.Applied {
			continue
		}
		k := op.Dir + "\x00" + op.OldName + "\x00" + op.NewName
		have[k] = append(have[k], op.FP)
	}
	matched := 0
	for _, op := range partial {
		if !op.Applied {
			continue
		}
		matched++
		cands, ok := have[op.Dir+"\x00"+op.OldName+"\x00"+op.NewName]
		if !ok || !fingerprintIn(cands, op.FP) {
			return false
		}
	}
	return matched > 0
}

// fingerprintIn reports whether want matches one of the recorded
// fingerprints. A nil want means the partial entry came from an older build
// that did not record one; there is nothing to compare, so fall back to the
// name triple alone instead of calling a finished batch unfinished.
func fingerprintIn(have []*Fingerprint, want *Fingerprint) bool {
	if want == nil {
		return true
	}
	for _, fp := range have {
		if fp != nil && *fp == *want {
			return true
		}
	}
	return false
}

// JournalSummary 是"撤销上次"该说给人听的话:什么时候改的、几个文件、都是谁。
type JournalSummary struct {
	Time  time.Time
	Names []string // 只含仍可撤销(Applied)的那些,按执行顺序
	// Batches 是日志里还能撤销的批次数(栈顶为最新)。它让按钮能说
	// 「撤销上次（共 N 批可撤）」,而不是让用户以为按一下就把今天
	// 所有改动全退了。
	Batches int
}

// JournalBatchSummary 是 -list 列出的一行:第几批(1 为最新)、时间、文件数。
type JournalBatchSummary struct {
	Index int       `json:"index"`
	Time  time.Time `json:"time"`
	Count int       `json:"count"`
}

// ListJournalBatches 按"最新在前"列出还能撤销的批次。partial(崩溃留下的
// 那批)排第一,和撤销顺序一致。
func ListJournalBatches(path string) []JournalBatchSummary {
	j, _, err := readTopJournal(path)
	if err != nil {
		return nil
	}
	hist := j.batches()
	var out []JournalBatchSummary
	for i := len(hist) - 1; i >= 0; i-- {
		b := hist[i]
		n := 0
		for _, op := range b.Renames {
			if op.Applied {
				n++
			}
		}
		if n == 0 {
			continue
		}
		var t time.Time
		if pt, err := time.Parse(time.RFC3339, b.Time); err == nil {
			t = pt
		}
		out = append(out, JournalBatchSummary{Index: len(out) + 1, Time: t, Count: n})
	}
	return out
}

// ReadJournalSummary 读出可撤销的一批更名。第二个返回值为 false 表示
// 没有可撤销的内容(文件不存在、坏了、或者已经全部撤销过)。
func ReadJournalSummary(path string) (JournalSummary, bool) {
	j, _, err := readTopJournal(path)
	if err != nil {
		return JournalSummary{}, false
	}
	var s JournalSummary
	if t, err := time.Parse(time.RFC3339, j.Time); err == nil {
		s.Time = t
	}
	for _, op := range j.Renames {
		if op.Applied {
			s.Names = append(s.Names, op.NewName)
		}
	}
	for _, b := range j.batches() {
		for _, op := range b.Renames {
			if op.Applied {
				s.Batches++
				break
			}
		}
	}
	return s, len(s.Names) > 0
}

// JournalCount reports how many renames a journal can still undo.
func JournalCount(path string) int {
	s, ok := ReadJournalSummary(path)
	if !ok {
		return 0
	}
	return len(s.Names)
}

// UndoReport 说清一次撤销到底退回了哪些文件。
type UndoReport struct {
	Restored []string // 已成功退回旧名的那些"新名字"
	Failed   []string // 没退成的,格式 "新名字 (原因)"
	// Ops 是真正退回去的那些记录,按执行顺序。CLI 用它打
	// "* 新名 => 旧名";core 自己不再往 stdout 写进度行。
	Ops []RenameOp
}

// UndoError reports a rollback that restored some files and failed on
// others, so the caller can say exactly how far it got instead of a bare
// "撤销失败".
type UndoError struct {
	Done   int
	Failed []string
}

func (e *UndoError) Error() string {
	return fmt.Sprintf("已撤销 %d 个，%d 个失败：%s", e.Done, len(e.Failed), strings.Join(e.Failed, "; "))
}

func UndoJournal(path string) error {
	rep, err := UndoJournalReport(path)
	if err != nil {
		return err
	}
	if len(rep.Failed) > 0 {
		return &UndoError{Done: len(rep.Restored), Failed: rep.Failed}
	}
	return nil
}

// sameFilePaths reports whether two names resolve to the same file (a
// case-only rename, where "old" still exists as "new").
func sameFilePaths(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return os.SameFile(sa, sb)
}

// UndoJournalReport is UndoJournal that also reports which files were
// actually restored, for callers that must keep per-row state in sync.
//
// Every entry is checked before anything moves: the old name must be free (or
// be the very same file, for a case-only rename), the renamed file must still
// exist, and — when the journal carries a fingerprint — its content must be
// the content this program renamed. A failed check is reported and skipped;
// os.Rename on Windows replaces an existing target, so a blind rename here
// would destroy whatever the user created in the meantime.
func UndoJournalReport(path string) (UndoReport, error) {
	return undoJournalOne(path)
}

// UndoJournalSteps 连续回退栈顶的 N 批(默认 1)。每批都走和
// UndoJournalReport 完全相同的校验与写盘路径,所以第一批失败时不会
// 硬着头皮去动更早的批次——那是另一件事,用户没有要求。
func UndoJournalSteps(path string, steps int) (UndoReport, error) {
	if steps < 1 {
		steps = 1
	}
	var total UndoReport
	var lastErr error
	for i := 0; i < steps; i++ {
		rep, err := undoJournalOne(path)
		total.Restored = append(total.Restored, rep.Restored...)
		total.Failed = append(total.Failed, rep.Failed...)
		total.Ops = append(total.Ops, rep.Ops...)
		if err != nil {
			lastErr = err
		}
		// 这一批一个都没退成(或者已经没东西可退)就停:继续往下退,
		// 退的是更早的批次,而用户看到的是"撤销失败"——那会让人以
		// 为什么都没动,其实下面几批已经被退掉了。
		if len(rep.Restored) == 0 {
			if lastErr != nil {
				return total, lastErr
			}
			break
		}
	}
	return total, lastErr
}

func undoJournalOne(path string) (UndoReport, error) {
	var rep UndoReport
	top, fromPartial, err := readTopJournal(path)
	if err != nil {
		return rep, err
	}
	n := 0
	// reverse order: undo later renames first
	for i := len(top.Renames) - 1; i >= 0; i-- {
		op := top.Renames[i]
		if !op.Applied {
			continue
		}
		dir := absDir(op.Dir)
		old := filepath.Join(dir, op.OldName)
		cur := filepath.Join(dir, op.NewName)
		self := false
		if _, err := os.Lstat(old); err == nil {
			if !sameFilePaths(old, cur) {
				rep.Failed = append(rep.Failed, fmt.Sprintf("%s（原位已有一个不同的文件，没有覆盖）", op.OldName))
				continue
			}
			self = true
		}
		if !self {
			if _, err := os.Lstat(cur); err != nil {
				rep.Failed = append(rep.Failed, fmt.Sprintf("%s（改名后的文件已不在）", op.NewName))
				continue
			}
		}
		// 旧版日志没有指纹。那时至少要求旧名是空的、新名还在——绝不覆盖;
		// 无法确认"还是不是同一个文件",但也没有第二个证据可用。
		if op.FP != nil && !op.FP.Matches(cur) {
			rep.Failed = append(rep.Failed, fmt.Sprintf("%s（文件内容已被外部修改/替换，未撤销）", op.NewName))
			continue
		}
		// 尽力而为:一个文件失败不能把整批撤销停在半完成状态。
		if err := os.Rename(cur, old); err != nil {
			rep.Failed = append(rep.Failed, fmt.Sprintf("%s (%v)", op.NewName, err))
			continue
		}
		n++
		rep.Restored = append(rep.Restored, op.NewName)
		rep.Ops = append(rep.Ops, op)
		top.Renames[i].Applied = false
	}
	if n > 0 {
		// 撤销完的批次从栈里弹掉:再点一次"撤销上次"退的是上一批,
		// 而不是把已经退回去的文件重放一遍。
		//
		// 部分失败时保留那一批(记录里已经翻成 applied:false),这样
		// 用户修好冲突后还能再试一次;全成功才弹栈。
		if err := popJournalTop(path, top, fromPartial, len(rep.Failed) > 0); err != nil {
			return rep, fmt.Errorf("已撤销 %d 个，但日志未能更新：%w", n, err)
		}
	}
	return rep, nil
}

// popJournalTop 把栈顶那一批从日志里去掉。keepBatch=true 时改为就地
// 标记(部分失败,留着再试),不再弹栈。
func popJournalTop(path string, jf journalFile, fromPartial, keepBatch bool) error {
	if keepBatch {
		if fromPartial {
			top := jf.batches()
			if len(top) > 0 {
				return writePartialJournal(path, top[len(top)-1].Renames)
			}
			return nil
		}
		// 部分失败时留在栈里的那一批已经翻成 applied:false。它必须写回
		// History 的栈顶,否则 syncTop 会用 History 里那份**旧的**
		// Renames 覆盖 jf.Renames——退回去的文件重新变成"可撤销",
		// 下一次撤销会把它们再退一遍,而更早的批次也还在。
		hist := jf.batches()
		if len(hist) == 0 {
			hist = []journalBatch{{Time: jf.Time, Renames: jf.Renames}}
		}
		hist[len(hist)-1] = journalBatch{Time: hist[len(hist)-1].Time, Renames: jf.Renames}
		out := journalFile{History: hist}
		out.syncTop()
		return writeJournalFile(path, out)
	}
	if fromPartial {
		// 崩溃留下的那批已经退回去了,增量日志可以整个删掉。
		if err := os.Remove(journalPartialPath(path)); err != nil && !os.IsNotExist(err) {
			return err
		}
		// 主日志里可能还有更早的批次,原样保留。
		hist := jf.batches()
		rest := hist[:len(hist)-1]
		if len(rest) == 0 {
			// 没有更早的批次:整个日志文件就是空的,删掉它比留一份
			// 空壳更诚实(JournalCount 会读成 0,但界面上"撤销上次"
			// 本来就不该再亮)。
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		out := journalFile{History: rest}
		out.syncTop()
		return writeJournalFile(path, out)
	}
	hist := jf.batches()
	if len(hist) <= 1 {
		// 不再删主日志文件:旧版读取端(和测试)会把它当成"日志还在、
		// 只是没有可撤销内容"的稳定记录。留一份空历史比删掉更不容易
		// 让外部工具把"文件不见了"读成"程序坏了"。
		out := journalFile{}
		out.syncTop()
		return writeJournalFile(path, out)
	}
	out := journalFile{History: hist[:len(hist)-1]}
	out.syncTop()
	return writeJournalFile(path, out)
}

// writePartialJournal rewrites the partial journal with the entries that are
// still undoable, and removes it once none are left.
func writePartialJournal(path string, ops []RenameOp) error {
	var b []byte
	for _, op := range ops {
		if !op.Applied {
			continue
		}
		line, err := json.Marshal(op)
		if err != nil {
			return err
		}
		b = append(b, line...)
		b = append(b, '\n')
	}
	if len(b) == 0 {
		err := os.Remove(journalPartialPath(path))
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return writeFileAtomic(journalPartialPath(path), b)
}
