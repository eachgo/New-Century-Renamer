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

type journalFile struct {
	Time    string     `json:"time"`
	Renames []RenameOp `json:"renames"`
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

func WriteJournal(path string, ops []RenameOp) error {
	return writeJournalFile(path, journalFile{Time: time.Now().Format(time.RFC3339), Renames: ops})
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
	return journalFile{Time: jf.Time, Renames: partial}, true, nil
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
		fmt.Printf("* %s => %s\n", cur, op.OldName)
		n++
		rep.Restored = append(rep.Restored, op.NewName)
		top.Renames[i].Applied = false
	}
	if n > 0 {
		// 标记为已撤销:再点一次"撤销上次"不该把已经退回去的文件重放一遍。
		if fromPartial {
			if err := writePartialJournal(path, top.Renames); err != nil {
				return rep, fmt.Errorf("已撤销 %d 个，但日志未能更新：%w", n, err)
			}
		} else if err := writeJournalFile(path, top); err != nil {
			return rep, fmt.Errorf("已撤销 %d 个，但日志未能更新：%w", n, err)
		}
	}
	if len(rep.Failed) == 0 {
		fmt.Printf("已撤销 %d 个更名\n", n)
	}
	return rep, nil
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
