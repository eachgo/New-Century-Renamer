package main

// CLI 集成测试:真的构建 ncreamer 可执行文件再运行它。
// 退出码、标准输出和磁盘上的结果都是进程边界之外可观察的事实,
// 这样测的才是用户(和脚本)实际拿到的东西。
import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

var binPath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ncreamer-cli-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(dir)

	name := "ncreamer"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binPath = filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "构建 ncreamer 失败：%v\n%s", err, out)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

type result struct {
	stdout string
	stderr string
	code   int
}

func run(t *testing.T, dir string, args ...string) result {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("运行 %v 失败：%v", args, err)
		}
	}
	return result{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func hasName(t *testing.T, dir, want string) bool {
	t.Helper()
	for _, n := range names(t, dir) {
		if n == want {
			return true
		}
	}
	return false
}

func journalPath(dir string) string {
	return filepath.Join(dir, ".ncreamer-journal.json")
}

func assertNoJournal(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(journalPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("不应生成撤销日志，但 %s 存在（err=%v）", journalPath(dir), err)
	}
}

func assertNoJournalClaim(t *testing.T, r result) {
	t.Helper()
	for _, s := range []string{"日志写入", "已执行"} {
		if strings.Contains(r.stdout+r.stderr, s) {
			t.Fatalf("一个文件都没改，输出却出现 %q：\n%s", s, r.stdout+r.stderr)
		}
	}
}

// 全部失败(目标已存在):非零退出、准确说"未执行任何更名"、不写空日志。
func TestApplyAllFailedExitsNonZeroAndWritesNoJournal(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", "a")
	write(t, dir, "taken.txt", "taken")

	r := run(t, dir, "-r", "template=taken.txt", "-apply", "a.txt")
	if r.code == 0 {
		t.Fatalf("全部失败却退出 0：\n%s", r.stdout)
	}
	assertNoJournalClaim(t, r)
	if !strings.Contains(r.stdout, "未执行任何更名（未写入撤销日志）") {
		t.Fatalf("缺少如实的未执行提示：\n%s", r.stdout)
	}
	if !strings.Contains(r.stdout, "成功 0 个") || !strings.Contains(r.stdout, "跳过 1 个") {
		t.Fatalf("计数不准确：\n%s", r.stdout)
	}
	assertNoJournal(t, dir)
	if !hasName(t, dir, "a.txt") {
		t.Fatalf("失败时不应改动源文件，当前文件：%v", names(t, dir))
	}
}

// 部分成功:非零退出、成功项真的落盘并写进日志、失败项不混进日志。
func TestApplyPartialSuccessExitsNonZeroAndJournalsOnlyRenamed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", "a")
	write(t, dir, "b.txt", "b")
	write(t, dir, "bx.txt", "occupied")

	r := run(t, dir, "-r", "template=<NAME>x.txt", "-apply", "a.txt", "b.txt")
	if r.code == 0 {
		t.Fatalf("部分失败却退出 0：\n%s", r.stdout)
	}
	if !strings.Contains(r.stdout, "已执行") || !strings.Contains(r.stdout, "成功 1 个") {
		t.Fatalf("没有准确汇报成功数：\n%s", r.stdout)
	}
	if !strings.Contains(r.stdout, "跳过 1 个") {
		t.Fatalf("没有准确汇报被跳过的文件：\n%s", r.stdout)
	}
	if !hasName(t, dir, "ax.txt") || hasName(t, dir, "a.txt") {
		t.Fatalf("成功项没有落盘：%v", names(t, dir))
	}
	b, err := os.ReadFile(journalPath(dir))
	if err != nil {
		t.Fatalf("成功项应写日志：%v", err)
	}
	if !strings.Contains(string(b), "ax.txt") {
		t.Fatalf("日志缺少成功项：\n%s", b)
	}
	if strings.Contains(string(b), "bx.txt") {
		t.Fatalf("日志混进了失败项：\n%s", b)
	}
}

// 正常 dry-run:退出 0、不改文件。
func TestDryRunLeavesFilesUntouched(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "hello.txt", "x")

	r := run(t, dir, "-r", "case=upper", "hello.txt")
	if r.code != 0 {
		t.Fatalf("dry-run 应退出 0，实际 %d：\n%s%s", r.code, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "预览模式") {
		t.Fatalf("缺少预览提示：\n%s", r.stdout)
	}
	got := names(t, dir)
	if len(got) != 1 || got[0] != "hello.txt" {
		t.Fatalf("dry-run 改动了文件：%v", got)
	}
}

// 正常 apply + undo 端到端。
func TestApplyThenUndoRoundTrip(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Hello.txt", "x")

	r := run(t, dir, "-r", "case=upper", "-apply", "Hello.txt")
	if r.code != 0 {
		t.Fatalf("apply 应退出 0，实际 %d：\n%s%s", r.code, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "日志写入") {
		t.Fatalf("成功执行应提示日志位置：\n%s", r.stdout)
	}
	if !hasName(t, dir, "HELLO.TXT") {
		t.Fatalf("没有改名：%v", names(t, dir))
	}

	u := run(t, dir, "undo")
	if u.code != 0 {
		t.Fatalf("undo 应退出 0，实际 %d：\n%s%s", u.code, u.stdout, u.stderr)
	}
	if !hasName(t, dir, "Hello.txt") || hasName(t, dir, "HELLO.TXT") {
		t.Fatalf("撤销后名字不对：%v", names(t, dir))
	}
}

// 选项写在文件路径后面:要么生效,要么明确报错;绝不静默 exit 0。
func TestOptionsAfterFilesAreHonored(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lower.txt", "x")

	r := run(t, dir, "lower.txt", "-r", "case=upper", "-apply")
	if r.code != 0 {
		t.Fatalf("选项写在路径后应正常生效，实际退出 %d：\n%s%s", r.code, r.stdout, r.stderr)
	}
	if !hasName(t, dir, "LOWER.TXT") {
		t.Fatalf("路径后的 -r 没有被执行：%v", names(t, dir))
	}
}

// 无法识别的选项(哪怕写在路径后面)必须明确报错并给出非零退出码。
func TestUnknownOptionAfterFileFailsLoudly(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lower.txt", "x")

	r := run(t, dir, "lower.txt", "-bogus")
	if r.code == 0 {
		t.Fatalf("未知选项却退出 0：\n%s", r.stdout)
	}
	if !strings.Contains(r.stderr, "未知选项 -bogus") {
		t.Fatalf("没有说清是哪个选项：\n%s", r.stderr)
	}
	if !hasName(t, dir, "lower.txt") {
		t.Fatalf("报错时不应改动文件：%v", names(t, dir))
	}
}

// -- 之后的横线开头文件名按文件处理,不再当选项。
func TestDashDashProtectsDashLeadingFileNames(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "-dash.txt", "x")

	r := run(t, dir, "-r", "case=upper", "-apply", "--", "-dash.txt")
	if r.code != 0 {
		t.Fatalf("-- 用法应成功，实际 %d：\n%s%s", r.code, r.stdout, r.stderr)
	}
	if !hasName(t, dir, "-DASH.TXT") {
		t.Fatalf("-- 之后的文件名没有被处理：%v", names(t, dir))
	}
}

// import -apply 同样受契约约束:选项写在 CSV 路径后也要生效,
// 全部失败时非零退出且不写日志。
func TestImportApplyAllFailedExitsNonZero(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", "a")
	write(t, dir, "taken.txt", "taken")

	sum := sha256.Sum256([]byte("a"))
	csvPath := filepath.Join(dir, "list.csv")
	f, err := os.Create(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	if err := w.Write([]string{"sha256", "dir", "name", "new_name"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]string{hex.EncodeToString(sum[:]), dir, "a.txt", "taken.txt"}); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	r := run(t, dir, "import", "list.csv", "-apply")
	if r.code == 0 {
		t.Fatalf("import 全部失败却退出 0：\n%s", r.stdout)
	}
	assertNoJournalClaim(t, r)
	if !strings.Contains(r.stdout, "未执行任何更名（未写入撤销日志）") {
		t.Fatalf("import 缺少如实的未执行提示：\n%s", r.stdout)
	}
	assertNoJournal(t, dir)
}

// 改名已生效、但撤销日志写不进去:必须如实报出已更名的数量、日志路径和
// 失败原因,并以非零码退出。只说一句"错误"会让用户以为一个文件都没动,
// 再跑一遍就会撞上"目标已存在"。
func TestApplyJournalWriteFailureReportsRenamed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", "a")
	// 用一个普通文件占住日志的父目录:改名能成功,写 .partial 时
	// MkdirAll 必然失败(不是目录)。
	write(t, dir, "blocker", "not a directory")
	journal := filepath.Join(dir, "blocker", "j.json")

	r := run(t, dir, "-r", "case=upper", "-apply", "-journal", journal, "a.txt")
	if r.code == 0 {
		t.Fatalf("日志写失败却退出 0：\n%s%s", r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "成功 1 个") {
		t.Fatalf("没有如实报告已更名的数量：\n%s", r.stdout)
	}
	if !strings.Contains(r.stderr, "撤销日志写入失败") {
		t.Fatalf("没有说清日志写入失败：\n%s", r.stderr)
	}
	if !strings.Contains(r.stderr, journal) {
		t.Fatalf("错误里缺少日志路径 %s：\n%s", journal, r.stderr)
	}
	if strings.Contains(r.stdout, "可用 `ncreamer undo") {
		t.Fatalf("没有撤销记录时不应声称可以撤销：\n%s", r.stdout)
	}
	if !hasName(t, dir, "A.TXT") || hasName(t, dir, "a.txt") {
		t.Fatalf("改名应已在磁盘上生效：%v", names(t, dir))
	}
}

// 增量日志写进去了、整批日志落盘失败:除了如实报告,还要指出 .partial
// 里仍有可撤销的记录,而且这条提示必须真的能撤销回原名。
func TestApplyJournalFinalWriteFailurePointsAtPartial(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", "a")
	// 日志路径本身是一个目录:增量日志 <journal>.partial 能写,
	// 最后把临时文件 rename 成这个目录时必然失败。
	journal := filepath.Join(dir, "journaldir")
	if err := os.Mkdir(journal, 0o755); err != nil {
		t.Fatal(err)
	}

	r := run(t, dir, "-r", "case=upper", "-apply", "-journal", journal, "a.txt")
	if r.code == 0 {
		t.Fatalf("整批日志落盘失败却退出 0：\n%s%s", r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "成功 1 个") || !strings.Contains(r.stdout, "增量日志") {
		t.Fatalf("没有报告成功数或增量日志位置：\n%s", r.stdout)
	}
	if !strings.Contains(r.stderr, "撤销日志写入失败") || !strings.Contains(r.stderr, journal) {
		t.Fatalf("错误里缺少失败原因或日志路径：\n%s", r.stderr)
	}
	partial := journal + ".partial"
	b, err := os.ReadFile(partial)
	if err != nil {
		t.Fatalf("增量日志应留有可撤销记录：%v", err)
	}
	if !strings.Contains(string(b), "A.TXT") {
		t.Fatalf("增量日志里没有已更名的文件：\n%s", b)
	}

	u := run(t, dir, "undo", "-journal", journal)
	if u.code != 0 {
		t.Fatalf("按提示用增量日志撤销应成功，实际 %d：\n%s%s", u.code, u.stdout, u.stderr)
	}
	if !hasName(t, dir, "a.txt") || hasName(t, dir, "A.TXT") {
		t.Fatalf("撤销后名字不对：%v", names(t, dir))
	}
}
