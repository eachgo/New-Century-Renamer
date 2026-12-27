package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// 负数删除长度以前会让 rs[j:] 的 j 小于 0,在预览阶段直接 panic。
func TestParseRulesRejectsNegativeDeleteLen(t *testing.T) {
	for _, spec := range []string{"delete=0,-5", "delete=-3,-1"} {
		if _, err := ParseRules([]string{spec}); err == nil {
			t.Fatalf("%s 应报错", spec)
		} else if !strings.Contains(err.Error(), "LEN") {
			t.Fatalf("%s 的错误应指名 LEN：%v", spec, err)
		}
	}
}

// 执行侧是第二道闸:直接构造的规则(导入的 JSON、测试、脚本)也不能
// 用负数长度把进程打崩。
func TestDeleteRuleApplyRejectsNegativeLen(t *testing.T) {
	r := deleteRule{pos: 0, n: -5}
	got, err := r.Apply(&Ctx{}, t.TempDir(), "abcdef.txt")
	if err == nil {
		t.Fatal("直接构造的负数 delete 必须报错")
	}
	if got != "abcdef.txt" {
		t.Fatalf("失败时应原样返回名字，got %q", got)
	}
}

func TestParseRulesRejectsBadSeqParams(t *testing.T) {
	specs := []string{
		"seq=1,-2,1",           // 负宽度:fmt 会左对齐并补空格
		"seq=start:1,width:-1", // 键值写法的负宽度
		"seq=width:256",        // 超出上限,避免一次分配整块内存
		"seq=start:x",          // 不是整数
		"seq=base:roman",       // base 只认 digit|letter
		"seq=case:UPPER",       // case 只认 upper|lower
		"seq=group:folder",     // group 只认 none|ext|dir
		"insert=x,前缀",          // POS 不是整数
		"filter=,invert",       // 空通配符
		"filter=[,invert",      // 通配符语法错误
		"if:>>pinyin",          // if 前缀空模式
		"if:[>>pinyin",         // if 前缀模式语法错误
	}
	for _, spec := range specs {
		if _, err := ParseRules([]string{spec}); err == nil {
			t.Errorf("%s 应报错", spec)
		}
	}
}

// 两条 seq 串联时各自计数:seq=1,2,1 之后的 seq=100,2,1 必须从 100
// 开始,而不是接着第一条规则的 1、2、3……
func TestSeqRulesKeepIndependentCounters(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	plan := edgeRun(t, []string{"seq=1,2,1", "seq=100,2,1"}, files)
	want := []string{"a01100.txt", "b02101.txt", "c03102.txt"}
	for i, w := range want {
		if plan[i].NewName != w {
			t.Errorf("file %d: got %q want %q (两条 seq 的计数器串了)", i, plan[i].NewName, w)
		}
	}
}

// 按字节切 w[:1] 会把多字节首字母劈成非法 UTF-8。首字母大写必须按
// rune 做,并且 ASCII 的既有行为不变。
func TestCaseTitleKeepsUTF8Intact(t *testing.T) {
	r := caseRule("title")
	cases := []struct{ in, want string }{
		{"éclair 中文名.mp3", "Éclair 中文名.mp3"},
		{"über cool.txt", "Über Cool.txt"},
		{"中文标题.mp3", "中文标题.mp3"},
		{"🎵song 名字.flac", "🎵song 名字.flac"},
		{"the union.mp3", "The Union.mp3"},
		{"straße.txt", "Straße.txt"},
	}
	for _, c := range cases {
		got, err := r.Apply(&Ctx{}, "", c.in)
		if err != nil {
			t.Fatalf("title %q: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("title %q = %q, want %q", c.in, got, c.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("title %q 产生了非法 UTF-8：%q", c.in, got)
		}
	}
}

func edgeRun(t *testing.T, specs []string, files []string) []RenameOp {
	t.Helper()
	rules, err := ParseRules(specs)
	if err != nil {
		t.Fatalf("ParseRules(%v): %v", specs, err)
	}
	plan, errs := RunPipeline(rules, files)
	for _, e := range errs {
		t.Fatalf("pipeline: %v", e)
	}
	return plan
}

// 扩展名里带空格（例如 ".jpge bak"、". jpge"）时，SplitExt 必须照常切出
// 扩展名；否则 GUI 卡片把它画成扩展名胶囊，scope=ext 却把它当成无扩展名
// 而直接跳过。
func TestSplitExtWithSpaces(t *testing.T) {
	cases := []struct {
		in, stem, ext string
	}{
		{"a.jpge", "a", ".jpge"},
		{"a.jpge bak", "a", ".jpge bak"},
		{"a. jpge", "a", ". jpge"},
		{"a.jpge ", "a", ".jpge "},
		{"a.tar.gz", "a.tar", ".gz"},
		{".gitignore", ".gitignore", ""},
		{"trailing.", "trailing.", ""},
		{"noext", "noext", ""},
	}
	for _, c := range cases {
		stem, ext := SplitExt(c.in)
		if stem != c.stem || ext != c.ext {
			t.Errorf("SplitExt(%q) = (%q, %q), want (%q, %q)", c.in, stem, ext, c.stem, c.ext)
		}
	}
}

func TestScopeExtWorksWhenExtContainsSpace(t *testing.T) {
	dir := t.TempDir()
	mk := func(names ...string) []string {
		var out []string
		for _, n := range names {
			p := filepath.Join(dir, n)
			if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
		return out
	}

	// 复现用户场景：scope=ext + 删除第 4 位起 1 个字符，jpge -> jpg、jpge bak -> jpg bak
	files := mk("435621013_39017665.jpge", "435621013_39017665.jpge bak")
	plan := edgeRun(t, []string{"scope=ext", "delete=3,1"}, files)
	if plan[0].NewName != "435621013_39017665.jpg" || plan[1].NewName != "435621013_39017665.jpg bak" {
		t.Fatalf("scope=ext delete: got [%q, %q]", plan[0].NewName, plan[1].NewName)
	}

	// 中间态带尾随空格 / 前导空格的多步流水线：不能在中间某步突然失焦
	plan = edgeRun(t, []string{"scope=ext", "replace=bak,", "replace= ,"}, []string{files[1]})
	if plan[0].NewName != "435621013_39017665.jpge" {
		t.Fatalf("trailing space mid-pipeline: got %q", plan[0].NewName)
	}
	plan = edgeRun(t, []string{"scope=ext", "delete=0,4", "delete=0,1"}, []string{files[1]})
	if plan[0].NewName != "435621013_39017665.bak" {
		t.Fatalf("leading space mid-pipeline: got %q", plan[0].NewName)
	}

	// 扩展名以空格开头也能用 scope=ext 清理
	leadFile := mk("photo. jpge")
	plan = edgeRun(t, []string{"scope=ext", "delete=0,1"}, leadFile)
	if plan[0].NewName != "photo.jpge" {
		t.Fatalf("leading space ext: got %q", plan[0].NewName)
	}

	// scope=name 保留带空格的扩展名，ext= 直接替换而不是追加
	plan = edgeRun(t, []string{"scope=name", "case=upper"}, mk("abc.jpge bak"))
	if plan[0].NewName != "ABC.jpge bak" {
		t.Fatalf("scope=name: got %q", plan[0].NewName)
	}
	plan = edgeRun(t, []string{"ext=jpg"}, mk("def.jpge bak"))
	if plan[0].NewName != "def.jpg" {
		t.Fatalf("ext replace: got %q", plan[0].NewName)
	}
	plan = edgeRun(t, []string{"ext="}, mk("ghi.jpge bak"))
	if plan[0].NewName != "ghi" {
		t.Fatalf("ext delete: got %q", plan[0].NewName)
	}

	// sanitize 仍保留 "bad . name" 内部空格，同时清理主名两端空格
	if got := applySanitize("  foo  .jpge bak. "); got != "foo.jpge bak" {
		t.Fatalf("sanitize ext with space: got %q", got)
	}
}
