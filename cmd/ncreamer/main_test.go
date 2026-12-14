package main

// CLI 集成测试:真的构建 ncreamer 可执行文件再运行它。
// 退出码、标准输出和磁盘上的结果都是进程边界之外可观察的事实,
// 这样测的才是用户(和脚本)实际拿到的东西。
import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"ncreamer/core"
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
	return runEnv(t, dir, nil, args...)
}

// runEnv is run with extra environment variables. The process gets the test's
// own environment plus env, so PATH and friends still work.
func runEnv(t *testing.T, dir string, env []string, args ...string) result {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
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

// ---- 预设与 -json ----

// 仓库里 presets/ 下的每一个预设都必须能被 core.ParseRules 完整解析:
// 预设是给用户复制粘贴的第一份样本,里面有一个写错的规则,用户会以为
// 是自己的文件有问题。
func TestAllBundledPresetsParse(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "presets", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("没有找到 presets/*.json")
	}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var preset struct {
			Rules []string `json:"rules"`
		}
		if err := json.Unmarshal(raw, &preset); err != nil {
			t.Errorf("%s: JSON 解析失败：%v", p, err)
			continue
		}
		if len(preset.Rules) == 0 {
			t.Errorf("%s: 没有规则", p)
			continue
		}
		if _, err := core.ParseRules(preset.Rules); err != nil {
			t.Errorf("%s: 规则解析失败：%v（%v）", p, err, preset.Rules)
		}
	}
}

// -json 的输出必须是可解析的结构化数据,字段齐全。
func TestJSONOutputIsParseable(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "ABC.txt", "x")
	write(t, dir, "DEF.txt", "y")
	r := run(t, dir, "-json", "-r", "case=lower", ".")
	if r.code != 0 {
		t.Fatalf("预览应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	var out struct {
		Applied bool `json:"applied"`
		Plan    []struct {
			Dir     string `json:"dir"`
			Old     string `json:"old"`
			New     string `json:"new"`
			Changed bool   `json:"changed"`
		} `json:"plan"`
		Summary struct {
			Files   int `json:"files"`
			Changed int `json:"changed"`
			Errors  int `json:"errors"`
		} `json:"summary"`
		Errors []string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("-json 输出不是合法 JSON：%v\n%s", err, r.stdout)
	}
	if out.Applied {
		t.Fatal("预览时 applied 应为 false")
	}
	if out.Summary.Files != 2 || out.Summary.Changed != 2 {
		t.Fatalf("summary 不对: %+v", out.Summary)
	}
	if len(out.Plan) != 2 {
		t.Fatalf("plan 应有 2 条, got %d", len(out.Plan))
	}
	for _, op := range out.Plan {
		if op.Dir == "" || op.Old == "" || op.New == "" {
			t.Fatalf("plan 条目缺字段: %+v", op)
		}
		if !op.Changed {
			t.Fatalf("大小写改名应标记 changed: %+v", op)
		}
	}
}

// -json -apply 之后 summary 要有真实的执行计数,而且磁盘上真的改了。
func TestJSONApplyReportsCounts(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "ABC.txt", "x")
	r := run(t, dir, "-json", "-apply", "-r", "case=lower", "ABC.txt")
	if r.code != 0 {
		t.Fatalf("应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	var out struct {
		Applied bool `json:"applied"`
		Summary struct {
			Renamed int `json:"renamed"`
			Failed  int `json:"failed"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("-json 输出不是合法 JSON：%v\n%s", err, r.stdout)
	}
	if !out.Applied || out.Summary.Renamed != 1 || out.Summary.Failed != 0 {
		t.Fatalf("执行计数不对: %+v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "abc.txt")); err != nil {
		t.Fatalf("磁盘上应已改名: %v", err)
	}
}

// import 子命令也支持 -json。
func TestImportJSONOutput(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "ABC.txt", "x")
	// 先导出一张清单,再 import -json 读回来(预览)。
	if r := run(t, dir, "export", "-o", "list.csv", "."); r.code != 0 {
		t.Fatalf("export 失败: %s%s", r.stdout, r.stderr)
	}
	r := run(t, dir, "import", "-json", "list.csv")
	if r.code != 0 {
		t.Fatalf("import -json 应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	var out struct {
		Applied bool `json:"applied"`
		Summary struct {
			Files int `json:"files"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("import -json 输出不是合法 JSON：%v\n%s", err, r.stdout)
	}
	if out.Applied || out.Summary.Files != 1 {
		t.Fatalf("import 预览结果不对: %+v", out)
	}
}

// 多批次撤销在 CLI 上:-list 列出批次,-steps 连续回退。
func TestCLIUndoListAndSteps(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		write(t, dir, name, name)
		if r := run(t, dir, "-apply", "-journal", journal, "-r",
			fmt.Sprintf("replace=f%d,g%d", i, i), name); r.code != 0 {
			t.Fatalf("第 %d 批失败: %s%s", i, r.stdout, r.stderr)
		}
	}
	r := run(t, dir, "undo", "-journal", journal, "-list")
	if r.code != 0 {
		t.Fatalf("undo -list 应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) != 3 {
		t.Fatalf("应列出 3 批, got %d:\n%s", len(lines), r.stdout)
	}
	if !strings.HasPrefix(lines[0], "1\t") {
		t.Fatalf("最新的一批应是第 1 行, got %q", lines[0])
	}

	r = run(t, dir, "undo", "-journal", journal, "-steps", "2")
	if r.code != 0 {
		t.Fatalf("undo -steps 2 应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	// f1、f2 退回原名；f0 还在 g0。
	for _, want := range []string{"f1.txt", "f2.txt", "g0.txt"} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Fatalf("%s 应存在: %v", want, err)
		}
	}
}

// PNG 视觉输入必须在"生产二进制"里也能工作。
//
// 这条测试故意在 cmd/ 里跑,而 cmd/ 的任何 _test.go 都不导入
// image/png:之前 PNG 解码器只被 core 的测试文件注册,测试全绿,但
// 编出来的 ncreamer 一旦遇到 .png 就解码失败、静默退回纯文本——用户
// 打开视觉模式却拿不到图片,而日志里什么都没有。
func TestVisionSendsPNGFromRealBinary(t *testing.T) {
	var gotImage bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		for _, m := range req.Messages {
			var parts []struct {
				Type     string `json:"type"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if json.Unmarshal(m.Content, &parts) != nil {
				continue
			}
			for _, p := range parts {
				if p.Type == "image_url" && strings.HasPrefix(p.ImageURL.URL, "data:image/jpeg;base64,") {
					gotImage = true
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": "照片名"}}},
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	// 真 PNG 字节:1×1 的 RGBA。用常量而不是 image/png,正是为了让
	// 这条测试不替生产代码注册解码器。
	pngBytes := []byte{
		0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
		0x00, 0x00, 0x00, 0x0a, 'I', 'D', 'A', 'T',
		0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01,
		0x0d, 0x0a, 0x2d, 0xb4,
		0x00, 0x00, 0x00, 0x00, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	env := []string{
		"NCREAMER_AI_BASE=" + srv.URL + "/v1",
		"NCREAMER_AI_KEY=k",
		"NCREAMER_AI_MODEL=m",
		"NCREAMER_AI_TIMEOUT=10",
		"NCREAMER_AI_VISION=1",
	}
	r := runEnv(t, dir, env, "-r", "template=<AI:起名><.EXT>", "photo.png")
	if r.code != 0 {
		t.Fatalf("退出码 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	if !gotImage {
		t.Fatalf("生产二进制没有发出 image_url:PNG 解码器可能没编进去\n%s%s", r.stdout, r.stderr)
	}
}

// ---- -dirs:改名目录本身 ----

// -dirs 改的是"这个目录里的子目录",不碰传进去的那个目录本身。
func TestDirsRenamesSubdirectoriesOnly(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "Albums")
	for _, n := range []string{"Photo-Album", "2024-Trip"} {
		if err := os.MkdirAll(filepath.Join(root, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 目录里的文件必须原样留在改名后的目录里。
	if err := os.WriteFile(filepath.Join(root, "Photo-Album", "a.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, dir, "-dirs", "-apply", "-journal", filepath.Join(dir, "j.json"),
		"-r", "case=lower", root)
	if r.code != 0 {
		t.Fatalf("应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	// 根目录本身不能改。
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("传进去的根目录不该被改名: %v", err)
	}
	for _, n := range []string{"photo-album", "2024-trip"} {
		if _, err := os.Stat(filepath.Join(root, n)); err != nil {
			t.Fatalf("子目录应已改名: %s: %v", n, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "photo-album", "a.jpg")); err != nil {
		t.Fatalf("目录里的文件应跟着目录走: %v", err)
	}
}

// -dirs 与 -recursive 互斥:一个要改名目录本身,一个要展开里面的文件。
func TestDirsAndRecursiveAreMutuallyExclusive(t *testing.T) {
	dir := t.TempDir()
	r := run(t, dir, "-dirs", "-recursive", "-r", "case=lower", dir)
	if r.code == 0 {
		t.Fatal("两个开关同时给应当报错")
	}
	if !strings.Contains(r.stderr, "互斥") {
		t.Fatalf("错误信息应说清互斥: %s", r.stderr)
	}
}

// -dirs 不接受文件参数:那会让用户以为自己在改名文件。
func TestDirsRejectsFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", "x")
	r := run(t, dir, "-dirs", "-r", "case=lower", "a.txt")
	if r.code == 0 {
		t.Fatal("传文件给 -dirs 应当报错")
	}
	if !strings.Contains(r.stderr, "只接受目录") {
		t.Fatalf("错误信息应说清只接受目录: %s", r.stderr)
	}
}

// 嵌套目录分两趟也能改对:-dirs 只取"传进去那个目录的子目录",
// 所以想改两层就传两次父目录。深度排序本身在 core 里
// (TestApplyPlanRenamesNestedDirsDeepestFirst),这里验证 CLI 这条路
// 不会因为父目录已改名而对子目录的旧路径动手。
func TestDirsRenamesNestedOverTwoPasses(t *testing.T) {
	dir := t.TempDir()
	outer := filepath.Join(dir, "Outer")
	if err := os.MkdirAll(filepath.Join(outer, "Inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(dir, "j.json")
	// 第一趟:Outer 的子目录 = Inner。
	if r := run(t, dir, "-dirs", "-apply", "-journal", journal, "-r", "case=lower", outer); r.code != 0 {
		t.Fatalf("改 Inner 失败：%s%s", r.stdout, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(outer, "inner")); err != nil {
		t.Fatalf("Inner 应已改成 inner: %v", err)
	}
	// 第二趟:dir 的子目录 = Outer。
	if r := run(t, dir, "-dirs", "-apply", "-journal", journal, "-r", "case=lower", dir); r.code != 0 {
		t.Fatalf("改 Outer 失败：%s%s", r.stdout, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "outer", "inner")); err != nil {
		t.Fatalf("应得到 outer/inner: %v", err)
	}
}

// tv-nfo.json 必须保住扩展名。
//
// 预设里写的是显式模板(`nfo=<NFO:showtitle> - S… - <NFO:title>`),而
// 显式模板不会自动补 <NFOName><.EXT>——漏掉 <(.EXT)> 就会把 01.mkv 改成
// 一个没有扩展名的文件,媒体播放器再也认不出它。这条用真实预设跑一遍,
// 断言结果仍以 .mkv 结尾。
func TestTVNFOPresetKeepsExtension(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "presets", "tv-nfo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var preset struct {
		Rules []string `json:"rules"`
	}
	if err := json.Unmarshal(raw, &preset); err != nil {
		t.Fatal(err)
	}
	rules, err := core.ParseRules(preset.Rules)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	// 一集 NFO + 一个空文件;内容不重要,编号与标题才重要。
	if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte(
		`<tvshow><showtitle>Dark</showtitle><season>1</season>
<episodedetails><season>1</season><episode>1</episode><title>Secrets</title></episodedetails>
</tvshow>`), 0o644); err != nil {
		t.Fatal(err)
	}
	ep := filepath.Join(dir, "01.mkv")
	if err := os.WriteFile(ep, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	plan, errs := core.RunPipeline(rules, []string{ep})
	for _, e := range errs {
		t.Fatalf("预设跑出错误: %v", e)
	}
	if len(plan) != 1 {
		t.Fatalf("期望 1 条计划, got %d", len(plan))
	}
	got := plan[0].NewName
	if !strings.HasSuffix(got, ".mkv") {
		t.Fatalf("预设丢了扩展名: %q", got)
	}
	if got != "Dark - S01E01 - Secrets.mkv" {
		t.Fatalf("got %q", got)
	}
}

// 目录扫描必须跳过撤销日志本身。
//
// `ncreamer -apply -r 'template=<CRC32>' .` 会把 .ncreamer-journal.json
// 当成待改名文件:改完之后日志跟着改名,下一次 undo 找不到它,整批
// 再也退不回去。默认名与 .partial 都要跳过。
func TestDirScanSkipsJournalFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.txt", "x")
	write(t, dir, "b.txt", "y")
	write(t, dir, ".ncreamer-journal.json", "{}")
	write(t, dir, ".ncreamer-journal.json.partial", "{}")

	// 预览:计划里不能出现那两个日志文件。
	r := run(t, dir, "-r", "case=upper", ".")
	if r.code != 0 {
		t.Fatalf("应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	if strings.Contains(r.stdout, ".ncreamer-journal.json") {
		t.Fatalf("目录扫描把撤销日志当成了待改名文件:\n%s", r.stdout)
	}

	// 真的执行:日志文件在磁盘上必须原样还在,名字不能变。
	r = run(t, dir, "-apply", "-journal", filepath.Join(dir, "j.json"),
		"-r", "case=upper", ".")
	if r.code != 0 {
		t.Fatalf("应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	for _, n := range []string{".ncreamer-journal.json", ".ncreamer-journal.json.partial"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("%s 应当原样留在原地: %v", n, err)
		}
	}
}

// 显式点名一个文件时不拦:那是用户的决定,不是扫描猜出来的。
func TestExplicitJournalPathIsNotSkipped(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".ncreamer-journal.json", "{}")
	r := run(t, dir, "-r", "case=upper", ".ncreamer-journal.json")
	if r.code != 0 {
		t.Fatalf("应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "1 个将更名") {
		t.Fatalf("显式点名的文件应当被处理:\n%s", r.stdout)
	}
}

// -recursive 那条路也要跳过日志:递归扫到一个深目录里的日志同样危险。
func TestRecursiveScanSkipsJournalFiles(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, sub, "a.txt", "x")
	write(t, sub, ".ncreamer-journal.json", "{}")
	r := run(t, dir, "-recursive", "-r", "case=upper", dir)
	if r.code != 0 {
		t.Fatalf("应退出 0，实际 %d：%s%s", r.code, r.stdout, r.stderr)
	}
	if strings.Contains(r.stdout, ".ncreamer-journal.json") {
		t.Fatalf("-recursive 把撤销日志当成了待改名文件:\n%s", r.stdout)
	}
}
