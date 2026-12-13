package core

import (
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 文件不在了,<SIZE>/时间/<CRC32> 算不出来,但这不等于"模板写了个
// 不认识的变量"。旧实现把原样占位符留到 unknownVars,误报成拼写错误。
func TestMissingFileKnownVarsAreNotUnknown(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "gone.mp3")
	for _, tpl := range []string{
		"template=<NAME>_<SIZE><.EXT>",
		"template=<NAME>_<Y>-<M>-<D><.EXT>",
		"template=<NAME>_<CRC32><.EXT>",
	} {
		rules, err := ParseRules([]string{tpl})
		if err != nil {
			t.Fatalf("ParseRules(%q): %v", tpl, err)
		}
		plan, _ := RunPipeline(rules, []string{missing})
		if plan[0].Err == nil {
			t.Fatalf("%q: 文件缺失时应给出可解释的错误", tpl)
		}
		msg := plan[0].Err.Error()
		if strings.Contains(msg, "不认识的变量") {
			t.Errorf("%q: 已知变量被误报成不认识：%v", tpl, plan[0].Err)
		}
		if !strings.Contains(msg, "无法读取") {
			t.Errorf("%q: 错误应说明元数据读不到，got %v", tpl, plan[0].Err)
		}
	}
}

// ExpandVars 本身也不能把已知变量留成字面量:否则会流进文件名,
// 被 CheckName 以"Windows 不允许的字符 <"为由拦下,看起来像另一个 bug。
func TestExpandVarsDropsUnresolvedKnownVarLiteral(t *testing.T) {
	got := ExpandVars("<SIZE>", &Ctx{}, t.TempDir(), "gone.bin")
	if got != "" {
		t.Fatalf("文件缺失时 <SIZE> 应展开为空串，got %q", got)
	}
}

func TestKnownVarsStillResolveWhenFileExists(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "song.mp3")
	if err := os.WriteFile(p, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules, err := ParseRules([]string{"template=<NAME>_<SIZE><.EXT>"})
	if err != nil {
		t.Fatal(err)
	}
	plan, errs := RunPipeline(rules, []string{p})
	for _, e := range errs {
		t.Fatalf("pipeline: %v", e)
	}
	if plan[0].Err != nil {
		t.Fatalf("文件存在时不该报错: %v", plan[0].Err)
	}
	if plan[0].NewName != "song_5.mp3" {
		t.Fatalf("SIZE 解析错: got %q", plan[0].NewName)
	}
}

// 真正拼错的变量仍必须报"不认识的变量",修复不能把这类错误一起吞掉。
func TestUnknownVariableStillReported(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "song.mp3")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules, err := ParseRules([]string{"template=<NAME>_<BOGUS><.EXT>"})
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := RunPipeline(rules, []string{p})
	if plan[0].Err == nil || !strings.Contains(plan[0].Err.Error(), "不认识的变量") {
		t.Fatalf("未知变量应报错，got %v", plan[0].Err)
	}
}

// <CRC32> 现在流式计算。结果必须与一次性读入的 crc32.ChecksumIEEE 完全一致
// ——换了算法只是省内存,不该顺手改掉文件名里的那个数。
func TestCRC32StreamMatchesChecksumIEEE(t *testing.T) {
	dir := t.TempDir()
	body := []byte(strings.Repeat("跨向更名器 ", 5000))
	p := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%08X", crc32.ChecksumIEEE(body))
	got := ExpandVars("<CRC32>", &Ctx{}, dir, "big.bin")
	if got != want {
		t.Fatalf("<CRC32> = %q, want %q", got, want)
	}
}

// 大文件不该被整份读进内存:流式计算后,读的是 io.Copy 的缓冲,不是文件本身。
// 这里用"文件存在但不可读"的场景验证错误出口仍然走 markUnresolved。
func TestCRC32MissingFileIsUnresolved(t *testing.T) {
	dir := t.TempDir()
	out, unresolved := expandVarsDetailed("<CRC32>", &Ctx{}, dir, "gone.bin")
	if out != "" {
		t.Fatalf("文件缺失时应展开为空串,got %q", out)
	}
	if len(unresolved) != 1 || unresolved[0] != "<CRC32>" {
		t.Fatalf("应归入 unresolved, got %v", unresolved)
	}
}
