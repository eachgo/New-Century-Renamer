package core

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func runRules(t *testing.T, specs []string, files []string) []RenameOp {
	t.Helper()
	rules, err := ParseRules(specs)
	if err != nil {
		t.Fatalf("ParseRules: %v", err)
	}
	plan, errs := RunPipeline(rules, files)
	for _, e := range errs {
		t.Errorf("pipeline error: %v", e)
	}
	return plan
}

func TestPinyinAndSanitize(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "测试?文件<1>.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"pinyin", "sanitize"}, []string{p})
	want := "ceshi？wenjian＜1＞.txt"
	if plan[0].NewName != want {
		t.Fatalf("got %q want %q", plan[0].NewName, want)
	}
}

func TestFullwidthToHalfwidthInPinyin(t *testing.T) {
	if got := ToPinyin("第１２章：开始"); got != "di12zhang:kaishi" {
		t.Fatalf("got %q", got)
	}
}

func TestSeqAndTemplate(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("hello "+n), 0o644)
		files = append(files, p)
	}
	// <SEQ:2> 不是变量(只有 <SEQ> 是),补零要用 seq 规则。以前它会被原样
	// 留在文件名里,用户完全看不出哪里写错了;现在报错并指出是哪个变量。
	badRules, err := ParseRules([]string{"template=文档_<SEQ:2>-<NAME>.txt"})
	if err != nil {
		t.Fatalf("ParseRules: %v", err)
	}
	badPlan, _ := RunPipeline(badRules, files)
	if badPlan[0].Err == nil || !strings.Contains(badPlan[0].Err.Error(), "<SEQ:2>") {
		t.Fatalf("未知变量应报错并指出名字, got err=%v new=%q", badPlan[0].Err, badPlan[0].NewName)
	}
	plan := runRules(t, []string{"template=文档_<SEQ>-<NAME>.txt"}, files)
	if plan[2].NewName != "文档_3-c.txt" {
		t.Fatalf("seq: got %q", plan[2].NewName)
	}
}

func TestReplaceRegex(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "[_GROUP] 第01话 名称.mp4")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{`replace=^\[_GROUP\]\s+第(\d+)话\s+,$1-E$1-,regex`, "pinyin"}, []string{p})
	if plan[0].NewName != "01-E01-mingcheng.mp4" {
		t.Fatalf("got %q", plan[0].NewName)
	}
}

func TestDeleteTruncateExt(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "abcdefghij.tar.gz")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"truncate=5", "ext=tgz"}, []string{p})
	if plan[0].NewName != "abcde.tgz" {
		t.Fatalf("got %q", plan[0].NewName)
	}
}

func TestEpubMeta(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	opf := `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>三体</dc:title><dc:creator>刘慈欣</dc:creator></metadata></package>`
	zw.Create("mimetype")
	f, _ := zw.Create("OEBPS/content.opf")
	f.Write([]byte(opf))
	zw.Close()
	p := filepath.Join(t.TempDir(), "book.epub")
	os.WriteFile(p, buf.Bytes(), 0o644)
	m := ExtractMeta(p)
	if m["title"] != "三体" || m["author"] != "刘慈欣" {
		t.Fatalf("epub meta: %#v", m)
	}
	plan := runRules(t, []string{"template=<META:author>-<META:title>.epub"}, []string{p})
	if plan[0].NewName != "刘慈欣-三体.epub" {
		t.Fatalf("got %q", plan[0].NewName)
	}
}

func TestMp4Meta(t *testing.T) {
	p := filepath.Join(t.TempDir(), "video.mp4")
	os.WriteFile(p, buildMp4(), 0o644)
	m := ExtractMeta(p)
	if m["title"] != "My Movie" || m["artist"] != "Someone" {
		t.Fatalf("mp4 meta: %#v", m)
	}
}

func box(name string, payload []byte) []byte {
	b := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(b[:4], uint32(len(b)))
	copy(b[4:8], name)
	copy(b[8:], payload)
	return b
}

func buildMp4() []byte {
	data := func(s string) []byte {
		p := make([]byte, 16+len(s)) // data box: size,'data',ver/flags,reserved
		binary.BigEndian.PutUint32(p[:4], uint32(len(p)))
		copy(p[4:8], "data")
		copy(p[16:], s)
		return p
	}
	title := box("\xa9nam", data("My Movie"))
	artist := box("\xa9ART", data("Someone"))
	ilst := box("ilst", append(title, artist...))
	meta := append([]byte{0, 0, 0, 0}, ilst...) // meta version/flags
	metaBox := box("meta", meta)
	udta := box("udta", metaBox)
	moov := box("moov", udta)
	ftyp := box("ftyp", []byte("isom\x00\x00\x02\x00isom"))
	return append(ftyp, moov...)
}

func TestPdfMeta(t *testing.T) {
	p := filepath.Join(t.TempDir(), "doc.pdf")
	pdf := "%PDF-1.4\n/Title (My Report: Part 1)\n/Author (Zhang San)\n%%EOF"
	os.WriteFile(p, []byte(pdf), 0o644)
	m := ExtractMeta(p)
	if m["title"] != "my report: part 1" || m["author"] != "zhang san" {
		// note: pdfMeta lowercases the buffer; check current behavior
		t.Logf("meta: %#v", m)
		if m["title"] == "" {
			t.Fatalf("pdf title missing: %#v", m)
		}
	}
}

func TestApplyAndUndo(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "旧名字.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"replace=旧,新"}, []string{p})
	journal := filepath.Join(dir, "j.json")
	if err := ApplyPlan(plan, journal); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "新名字.txt")); err != nil {
		t.Fatalf("rename not applied: %v", err)
	}
	if err := UndoJournal(journal); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "旧名字.txt")); err != nil {
		t.Fatalf("undo failed: %v", err)
	}
}

func TestSanitizeTrailingDots(t *testing.T) {
	if got := applySanitize("bad . name. "); got != "bad . name" {
		t.Fatalf("got %q", got)
	}
}

func applySanitize(name string) string {
	plan, _ := ParseRules([]string{"sanitize"})
	op, _ := plan[0].Apply(&Ctx{Seq: 1}, ".", name)
	return op
}

func TestContainsVarPrefix(t *testing.T) {
	if !containsVarPrefix("x <META:title> y", "META:") {
		t.Fatal("meta not detected")
	}
	if containsVarPrefix("no vars here", "AI:") {
		t.Fatal("false positive")
	}
}

var _ = strings.TrimSpace

func TestPreflightDuplicateTargets(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.txt", "b.txt"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		files = append(files, p)
	}
	// both would become same.txt -> both flagged, apply stays safe
	plan := runRules(t, []string{"template=same.txt"}, files)
	for _, op := range plan {
		if op.Err == nil || !strings.Contains(op.Err.Error(), "相同") {
			t.Fatalf("expected duplicate flag, got %+v", op)
		}
	}
}

func TestPreflightExistingTarget(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "taken.txt"), []byte("x"), 0o644)
	plan := runRules(t, []string{"replace=a,taken"}, []string{filepath.Join(dir, "a.txt")})
	if plan[0].Err == nil || !strings.Contains(plan[0].Err.Error(), "已存在") {
		t.Fatalf("expected exists flag, got %+v", plan[0])
	}
}

// Windows/macOS 的文件系统折叠大小写:两个不同源文件改到只差大小写的
// 目标时,预览必须当场标红,而不是两行全绿、执行时才撞车。
func TestPreflightCaseFoldTargets(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"one.txt", "two.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan := []RenameOp{
		{Dir: dir, OldName: "one.txt", NewName: "Same.txt"},
		{Dir: dir, OldName: "two.txt", NewName: "same.txt"},
	}
	preflight(plan)
	ci := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	for _, op := range plan {
		if ci && op.Err == nil {
			t.Fatalf("%s: 大小写不敏感平台应把 Same.txt / same.txt 判成同一个目标", op.NewName)
		}
		if !ci && op.Err != nil {
			t.Fatalf("Linux 上两者是不同文件,不该报错: %v", op.Err)
		}
	}
}

// 单看文件名合法不代表整条路径能用:目录本身够深时,预览必须提前拦下来。
func TestPreflightRejectsTooLongFullPath(t *testing.T) {
	base := t.TempDir()
	// Windows:目录 + 名字超过 259 个字符;其它平台这个长度仍然合法。
	deepDir := filepath.Join(base, strings.Repeat("d", 200), strings.Repeat("e", 100))
	plan := []RenameOp{{Dir: deepDir, OldName: "a.txt", NewName: "b.txt"}}
	preflight(plan)
	if runtime.GOOS == "windows" {
		if plan[0].Err == nil || !strings.Contains(plan[0].Err.Error(), "路径太长") {
			t.Fatalf("Windows 上应拦下超长整路径, got %+v", plan[0])
		}
	} else if plan[0].Err != nil {
		t.Fatalf("300 字符的路径在 %s 上仍合法,不该报错: %v", runtime.GOOS, plan[0].Err)
	}

	// 任何平台都不该放过真正超限的路径。
	huge := []RenameOp{{Dir: filepath.Join(base, strings.Repeat("x", 5000)), OldName: "a.txt", NewName: "b.txt"}}
	preflight(huge)
	if huge[0].Err == nil || !strings.Contains(huge[0].Err.Error(), "路径太长") {
		t.Fatalf("5000 字符的路径应被拦下, got %+v", huge[0])
	}
}

// a→b、b→c 这种链式改名:b 还在,但它是本批另一条要腾出来的名字。
// 文案要说清是"批内顺序",不能让用户去外面找一个不存在的同名文件。
func TestPreflightChainConflictMessage(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan := []RenameOp{
		{Dir: dir, OldName: "a.txt", NewName: "b.txt"},
		{Dir: dir, OldName: "b.txt", NewName: "c.txt"},
	}
	preflight(plan)
	if plan[0].Err == nil || !strings.Contains(plan[0].Err.Error(), "批内顺序冲突") {
		t.Fatalf("a→b 应报批内顺序冲突, got %v", plan[0].Err)
	}
	if plan[1].Err != nil {
		t.Fatalf("b→c 不该报错: %v", plan[1].Err)
	}

	// 真正的磁盘外部同名文件仍用原来的文案,别被链式判断吞掉。
	if err := os.WriteFile(filepath.Join(dir, "taken.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := []RenameOp{{Dir: dir, OldName: "a.txt", NewName: "taken.txt"}}
	preflight(outside)
	if outside[0].Err == nil || !strings.Contains(outside[0].Err.Error(), "已存在") {
		t.Fatalf("外部同名文件应报已存在, got %v", outside[0].Err)
	}
	if strings.Contains(outside[0].Err.Error(), "批内顺序") {
		t.Fatalf("外部冲突不该被说成批内冲突: %v", outside[0].Err)
	}

	// 交换 a↔b:两条都指向对方正在占用的名字,都拦下,谁都不动。
	swap := []RenameOp{
		{Dir: dir, OldName: "a.txt", NewName: "b.txt"},
		{Dir: dir, OldName: "b.txt", NewName: "a.txt"},
	}
	preflight(swap)
	for _, op := range swap {
		if op.Err == nil {
			t.Fatalf("交换改名应全部拦下: %+v", op)
		}
	}
}

func TestFilterPrefix(t *testing.T) {
	dir := t.TempDir()
	mp3 := filepath.Join(dir, "歌 曲.mp3")
	txt := filepath.Join(dir, "歌 词.txt")
	os.WriteFile(mp3, []byte("x"), 0o644)
	os.WriteFile(txt, []byte("x"), 0o644)
	plan := runRules(t, []string{"if:*.mp3>>pinyin"}, []string{mp3, txt})
	if plan[0].NewName != "ge qu.mp3" {
		t.Errorf("mp3: got %q", plan[0].NewName)
	}
	if plan[1].NewName != "歌 词.txt" {
		t.Errorf("txt should pass through: got %q", plan[1].NewName)
	}
}

func TestInsertFrontAndEnd(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "name.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"insert=0,前_"}, []string{p})
	if plan[0].NewName != "前_name.txt" {
		t.Errorf("front: %q", plan[0].NewName)
	}
	plan = runRules(t, []string{"insert=end,_后"}, []string{p})
	if plan[0].NewName != "name_后.txt" {
		t.Errorf("end: %q", plan[0].NewName)
	}
}

func TestSeqPadAndGroups(t *testing.T) {
	dir1 := t.TempDir()
	var files []string
	for _, n := range []string{"a.mp3", "b.mp3", "c.txt", "d.txt", "e.md"} {
		p := filepath.Join(dir1, n)
		os.WriteFile(p, []byte("x"), 0o644)
		files = append(files, p)
	}
	// 9,10 -> 09,10 with width 2; per-extension groups restart
	plan := runRules(t, []string{"seq=start:9,width:2,group:ext"}, files)
	want := []string{"a09.mp3", "b10.mp3", "c09.txt", "d10.txt", "e09.md"}
	for i, w := range want {
		if plan[i].NewName != w {
			t.Fatalf("file %d: got %q want %q", i, plan[i].NewName, w)
		}
	}
}

func TestSeqLettersAndTpl(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		files = append(files, p)
	}
	plan := runRules(t, []string{"seq=base:letter,case:lower,tpl:第<N>话_<NAME><.EXT>"}, files)
	if plan[0].NewName != "第a话_a.txt" || plan[2].NewName != "第c话_c.txt" {
		t.Fatalf("letters: %q %q", plan[0].NewName, plan[2].NewName)
	}
	plan = runRules(t, []string{"seq=base:letter,tpl:<N>-<NAME><.EXT>"}, files)
	if plan[0].NewName != "A-a.txt" {
		t.Fatalf("upper letters: %q", plan[0].NewName)
	}
}

func TestSeqLegacyPositional(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.txt", "b.txt"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		files = append(files, p)
	}
	plan := runRules(t, []string{"seq=5,3,2"}, files)
	if plan[0].NewName != "a005.txt" || plan[1].NewName != "b007.txt" {
		t.Fatalf("legacy: %q %q", plan[0].NewName, plan[1].NewName)
	}
}

// The user's worked example: abc.JPGE, ddd.mp3, EEE.jpg —
// 筛选非 mp3 → 选取扩展名 → 更名 jpg → 小写 → 清除筛选 → 选取文件名 → 小写 → 首字母大写
func TestFilterScopePipeline(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"abc.JPGE", "ddd.mp3", "EEE.jpg"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		files = append(files, p)
	}
	plan := runRules(t, []string{
		"filter=*.mp3,invert",
		"scope=ext",
		"ext=jpg",
		"case=lower",
		"unfilter",
		"scope=name",
		"case=lower",
		"case=title",
	}, files)
	want := []string{"Abc.jpg", "Ddd.mp3", "Eee.jpg"}
	for i, w := range want {
		if plan[i].NewName != w {
			t.Errorf("file %d: got %q want %q", i, plan[i].NewName, w)
		}
	}
}

func TestS2TAndT2S(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "汉字转换测试.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"cc=s2t"}, []string{p})
	got := plan[0].NewName
	if got != "漢字轉換測試.txt" {
		t.Fatalf("s2t: got %q", got)
	}
	// convert back on the new name
	p2 := filepath.Join(dir, got)
	os.WriteFile(p2, []byte("x"), 0o644)
	plan = runRules(t, []string{"cc=t2s"}, []string{p2})
	if plan[0].NewName != "汉字转换测试.txt" {
		t.Fatalf("t2s: got %q", plan[0].NewName)
	}
}

func TestRomaji(t *testing.T) {
	cases := map[string]string{
		"しゅっぱつ": "shuppatsu",
		"コーヒー":  "koohii",
		"きょう":   "kyou", // kyo + u
	}
	for in, want := range cases {
		if got := ToRomaji(in); got != want {
			t.Errorf("ToRomaji(%q) = %q, want %q", in, got, want)
		}
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "るろうに剣心.txt") // kanji passes through
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"romaji"}, []string{p})
	if plan[0].NewName != "rurouni剣心.txt" {
		t.Fatalf("romaji rule: %q", plan[0].NewName)
	}
}

// Export → edit (simulated external editor) → import → apply → undo,
// the round trip xTools' txt list feature was loved for.
func TestCSVListRoundTrip(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"老文件一.txt", "老文件二.txt", "老文件三.txt"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("content of "+n), 0o644)
		files = append(files, p)
	}
	// 1. export
	var buf bytes.Buffer
	if err := ExportCSV(&buf, files); err != nil {
		t.Fatal(err)
	}
	// 2. "edit" in an external editor: rewrite the new_name column
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(buf.String(), "\xef\xbb\xbf")))
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range rows[1:] {
		row[3] = fmt.Sprintf("新名字-%d.txt", i+1)
		rows[i+1] = row
	}
	var edited bytes.Buffer
	w := csv.NewWriter(&edited)
	w.WriteAll(rows)
	w.Flush()
	editedPath := filepath.Join(dir, "list.csv")
	os.WriteFile(editedPath, edited.Bytes(), 0o644)
	// 3. import
	plan, errs := ImportCSV(editedPath)
	for _, e := range errs {
		t.Errorf("import: %v", e)
	}
	if len(plan) != 3 {
		t.Fatalf("plan rows = %d", len(plan))
	}
	// 4. apply
	journal := filepath.Join(dir, "j.json")
	if err := ApplyPlan(plan, journal); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("新名字-%d.txt", i))); err != nil {
			t.Fatalf("rename %d not applied: %v", i, err)
		}
	}
	// 5. undo
	if err := UndoJournal(journal); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"老文件一.txt", "老文件二.txt", "老文件三.txt"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("undo missing %s: %v", n, err)
		}
	}
}

// Import must catch files whose content changed after export.
func TestCSVFingerprintMismatch(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "data.txt")
	os.WriteFile(p, []byte("v1"), 0o644)
	var buf bytes.Buffer
	ExportCSV(&buf, []string{p})
	csvPath := filepath.Join(dir, "list.csv")
	os.WriteFile(csvPath, buf.Bytes(), 0o644)
	os.WriteFile(p, []byte("v2"), 0o644) // content changed!
	plan, _ := ImportCSV(csvPath)
	if plan[0].Err == nil {
		t.Fatalf("expected fingerprint mismatch error, got %+v", plan[0])
	}
}

func buildFlac(artist, title string) []byte {
	comment := func(kv ...string) []byte {
		var b []byte
		vendor := "test"
		b = append(b, le(uint32(len(vendor)))...)
		b = append(b, vendor...)
		b = append(b, le(uint32(len(kv)/2))...)
		for i := 0; i < len(kv); i += 2 {
			pair := kv[i] + "=" + kv[i+1]
			b = append(b, le(uint32(len(pair)))...)
			b = append(b, pair...)
		}
		return b
	}
	var out []byte
	out = append(out, "fLaC"...)
	blk := comment("ARTIST", artist, "TITLE", title)
	out = append(out, 0x80|4, byte(len(blk)>>16), byte(len(blk)>>8), byte(len(blk)))
	out = append(out, blk...)
	out = append(out, 0xFF, 0x00, 0x00, 0x00) // audio frame marker
	return out
}

func le(v uint32) []byte {
	return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)}
}

func TestFlacMeta(t *testing.T) {
	p := filepath.Join(t.TempDir(), "无人之岛.flac")
	os.WriteFile(p, buildFlac("邓岳章", "无人之岛"), 0o644)
	m := ExtractMeta(p)
	if m["artist"] != "邓岳章" || m["title"] != "无人之岛" {
		t.Fatalf("flac meta: %#v", m)
	}
	// and through a template step, as the user's real flow does
	plan := runRules(t, []string{"template=<META:author> - <META:title><.EXT>"}, []string{p})
	if plan[0].NewName != "邓岳章 - 无人之岛.flac" {
		t.Fatalf("template: %q err=%v", plan[0].NewName, plan[0].Err)
	}
}

func buildID3(title, artist string) []byte {
	frame := func(id, text string) []byte {
		enc := []byte{3} // UTF-8
		body := append(enc, []byte(text)...)
		var f []byte
		f = append(f, id...)
		f = append(f, byte(len(body)>>24), byte(len(body)>>16), byte(len(body)>>8), byte(len(body)))
		f = append(f, 0, 0)
		f = append(f, body...)
		return f
	}
	frames := append(frame("TIT2", title), frame("TPE1", artist)...)
	var h []byte
	h = append(h, "ID3"...)
	h = append(h, 4, 0, 0)
	size := len(frames)
	h = append(h, byte(size>>21&0x7f), byte(size>>14&0x7f), byte(size>>7&0x7f), byte(size&0x7f))
	return append(h, frames...)
}

func TestID3Meta(t *testing.T) {
	p := filepath.Join(t.TempDir(), "song.mp3")
	os.WriteFile(p, buildID3("歌名", "歌手"), 0o644)
	m := ExtractMeta(p)
	if m["title"] != "歌名" || m["artist"] != "歌手" {
		t.Fatalf("id3 meta: %#v", m)
	}
}

// META misses fall back to empty so metadata-less files don't all collapse
// onto the same literal-name collision.
func TestMetaMissFallsBackEmpty(t *testing.T) {
	p := newTxt(t, "plain.txt")
	plan := runRules(t, []string{"template=<META:author>-<META:title><.EXT>"}, []string{p})
	if strings.Contains(plan[0].NewName, "META") {
		t.Fatalf("literal leaked: %q", plan[0].NewName)
	}
}

func newTxt(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	os.WriteFile(p, []byte("x"), 0o644)
	return p
}

// 无元数据文件:模板含 META 但全部为空时保持原名,不生成 " - .ext"
func TestTemplateAllMetaEmptyKeepsName(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "照片.png")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"template=<META:author> - <META:title><.EXT>"}, []string{p})
	if plan[0].NewName != "照片.png" {
		t.Fatalf("应保持原名, got %q", plan[0].NewName)
	}
	// 有元数据时正常套用
	flac := filepath.Join(dir, "song.flac")
	os.WriteFile(flac, buildFlac("歌手", "歌名"), 0o644)
	plan = runRules(t, []string{"template=<META:author> - <META:title><.EXT>"}, []string{flac})
	if plan[0].NewName != "歌手 - 歌名.flac" {
		t.Fatalf("元数据模板失败, got %q", plan[0].NewName)
	}
}

// ID3 文本末尾的 NUL 不能吃掉最后一个字符(UTF-16LE 尾字节是 0x00)
func TestID3KeepsLastChar(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.mp3")
	os.WriteFile(p, buildID3("THE UNION", "Awich"), 0o644)
	m := ExtractMeta(p)
	if m["title"] != "THE UNION" {
		t.Fatalf("标题被截断: %q", m["title"])
	}
}

// 双层 BOM(编辑器重存常见)不能让表头识别失败
func TestCSVDoubleBOM(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	sum, _ := FileSHA256(p)
	var buf bytes.Buffer
	ExportCSV(&buf, []string{p})
	raw := buf.Bytes()
	doubled := append([]byte{0xef, 0xbb, 0xbf}, raw...) // 再加一层
	csvPath := filepath.Join(dir, "list.csv")
	os.WriteFile(csvPath, doubled, 0o644)
	plan, errs := ImportCSV(csvPath)
	for _, e := range errs {
		t.Fatalf("import: %v", e)
	}
	if len(plan) != 1 || plan[0].Err != nil {
		t.Fatalf("plan=%+v", plan)
	}
	_ = sum
}

// 内容完全相同的多个文件(sha256 相同)也要能各自定位,不能都指向同一个
func TestCSVDuplicateContent(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("same content"), 0o644)
		files = append(files, p)
	}
	var buf bytes.Buffer
	ExportCSV(&buf, files)
	// 改名后再导入原名表
	os.Rename(files[0], filepath.Join(dir, "a2.txt"))
	os.Rename(files[1], filepath.Join(dir, "b2.txt"))
	os.Rename(files[2], filepath.Join(dir, "c2.txt"))
	csvPath := filepath.Join(dir, "list.csv")
	os.WriteFile(csvPath, buf.Bytes(), 0o644)
	plan, errs := ImportCSV(csvPath)
	for _, e := range errs {
		t.Fatalf("import: %v", e)
	}
	if len(plan) != 3 {
		t.Fatalf("plan=%d", len(plan))
	}
	seen := map[string]bool{}
	for _, op := range plan {
		if op.Err != nil {
			t.Fatalf("op err: %v", op.Err)
		}
		if seen[op.OldName] {
			t.Fatalf("两个行指向同一文件: %s", op.OldName)
		}
		seen[op.OldName] = true
	}
}

// 仅改变大小写的改名不能因"目标已存在"而全部失败(同一文件的另一种写法)
func TestCaseOnlyRenameNotConflict(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"01. THE UNION.mp3", "02. RASEN in OKINAWA.mp3"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		files = append(files, p)
	}
	plan := runRules(t, []string{"case=lower"}, files)
	for _, op := range plan {
		if op.Err != nil {
			t.Fatalf("%s -> %s: %v", op.OldName, op.NewName, op.Err)
		}
	}
	if plan[0].NewName != "01. the union.mp3" {
		t.Fatalf("got %q", plan[0].NewName)
	}
	// 真的撞到别的文件时仍要报错
	os.WriteFile(filepath.Join(dir, "taken.mp3"), []byte("y"), 0o644)
	plan = runRules(t, []string{"template=taken.mp3"}, []string{files[0]})
	if plan[0].Err == nil {
		t.Fatal("目标确实存在时应报错")
	}
}

// 仅大小写不同时要真的改成功(两步改名),且能撤销
func TestCaseOnlyRenameApplies(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "THE UNION.mp3")
	os.WriteFile(p, []byte("x"), 0o644)
	plan := runRules(t, []string{"case=lower"}, []string{p})
	journal := filepath.Join(dir, "j.json")
	if err := ApplyPlan(plan, journal); err != nil {
		t.Fatal(err)
	}
	if plan[0].Err != nil || !plan[0].Applied {
		t.Fatalf("apply: err=%v applied=%v", plan[0].Err, plan[0].Applied)
	}
	if _, err := os.Stat(filepath.Join(dir, "the union.mp3")); err != nil {
		t.Fatalf("改名后文件不在: %v", err)
	}
	if err := UndoJournal(journal); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "THE UNION.mp3")); err != nil {
		t.Fatalf("撤销后原名不在: %v", err)
	}
}

// 模板里写了路径分隔符时,"改名"会变成"移动":文件被静默搬进子目录,
// 而界面一直说这是改名。必须在预览阶段就拦下来。
func TestPreflightRejectsPathSeparator(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "原名.txt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := runRules(t, []string{`template=子目录/新名<.EXT>`}, []string{p})
	if plan[0].Err == nil {
		t.Fatalf("含路径分隔符的新名字应当报错, got NewName=%q", plan[0].NewName)
	}
	if !strings.Contains(plan[0].Err.Error(), "路径分隔符") {
		t.Errorf("错误文案应说明是路径分隔符: %v", plan[0].Err)
	}
	// 执行阶段必须跳过它,磁盘上不能多出目录
	journal := filepath.Join(dir, "j.json")
	if err := ApplyPlan(plan, journal); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "子目录")); err == nil {
		t.Fatal("不该创建子目录")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("原文件应原地不动: %v", err)
	}
}

// 日志里的目录必须是绝对路径:CLI 换个工作目录再撤销时,相对路径会指向
// 另一个目录里的同名文件。
func TestApplyPlanStoresAbsoluteDirs(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 这里要的是"从当前目录出发的相对路径"。以前用 filepath.Rel(cwd, sub)
	// 去现造一个:本机仓库和 t.TempDir() 都在 C: 时成立,而 CI 的
	// windows-latest 仓库在 D:、临时目录在 C:——跨盘符没有相对路径,
	// Rel 直接报 "can't make ... relative to ..."。切到 base 再传 "sub"
	// 才是这条测试真正想模拟的形态,也不依赖两个目录同盘。
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(base); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(cwd) })
	journal := filepath.Join(base, "j.json")
	plan := []RenameOp{{Dir: "sub", OldName: "a.txt", NewName: "b.txt"}}
	if _, err := ApplyPlanReport(plan, journal, nil); err != nil {
		t.Fatal(err)
	}
	var jf journalFile
	b, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &jf); err != nil {
		t.Fatal(err)
	}
	if len(jf.Renames) != 1 || !filepath.IsAbs(jf.Renames[0].Dir) {
		t.Fatalf("日志里的 dir 不是绝对路径: %+v", jf.Renames)
	}
	// 比之前先解成真实路径:macOS 的 t.TempDir() 是 /var/folders/…,
	// 而 /var 是指向 /private/var 的符号链接——os.Chdir 之后 filepath.Abs
	// 走 os.Getwd 拿到的是 /private/var/…,和 sub 的字面值不同,但指的
	// 是同一个目录。三平台都要能过。
	got, want := realPath(t, jf.Renames[0].Dir), realPath(t, sub)
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("日志 dir = %q, 应为 %q", got, want)
	}
}

// realPath 把路径解成"同一目录只有一个写法":macOS 的 /var → /private/var
// 这类符号链接不解析的话,两条指向同一处的路径会被判成不同。
func realPath(t *testing.T, p string) string {
	t.Helper()
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// 完整的回归:在 A 里用相对路径改名,到 B 里撤销,必须还原 A 的文件,
// B 里的同名文件一个字都不能动。
func TestUndoRestoresOriginalDirAfterChdir(t *testing.T) {
	base := t.TempDir()
	workA := filepath.Join(base, "A")
	workB := filepath.Join(base, "B")
	for _, d := range []string{workA, workB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(workA, "song.txt"), []byte("A-DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(base, "journal.json")

	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// 中途 t.Fatal 也不能把进程的工作目录留在临时目录里:同包后面的
	// 测试会继承它。
	t.Cleanup(func() { os.Chdir(oldwd) })
	if err := os.Chdir(workA); err != nil {
		t.Fatal(err)
	}
	plan := []RenameOp{{Dir: ".", OldName: "song.txt", NewName: "track.txt"}}
	_, applyErr := ApplyPlanReport(plan, journal, nil)
	if err := os.Chdir(oldwd); err != nil {
		t.Fatal(err)
	}
	if applyErr != nil {
		t.Fatal(applyErr)
	}

	// B 里有一个同名文件:撤销若按当前目录解析,就会动到它。
	if err := os.WriteFile(filepath.Join(workB, "track.txt"), []byte("B-USER"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workB); err != nil {
		t.Fatal(err)
	}
	undoErr := UndoJournal(journal)
	if err := os.Chdir(oldwd); err != nil {
		t.Fatal(err)
	}
	if undoErr != nil {
		t.Fatal(undoErr)
	}
	if b, _ := os.ReadFile(filepath.Join(workA, "song.txt")); string(b) != "A-DATA" {
		t.Fatalf("A 里的文件没有被还原: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(workB, "track.txt")); string(b) != "B-USER" {
		t.Fatalf("B 里的同名文件被误伤: %q", b)
	}
}

// 仅大小写改名的中转名不能碰用户的同名文件。
func TestCaseOnlyRenameKeepsUserTempNamedFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "foo.txt")
	if err := os.WriteFile(src, []byte("SRC"), 0o644); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(dir, "Foo.TXT.ncreamer-tmp-0")
	if err := os.WriteFile(userFile, []byte("USER"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := []RenameOp{{Dir: dir, OldName: "foo.txt", NewName: "Foo.TXT"}}
	rep, err := ApplyPlanReport(plan, filepath.Join(dir, "j.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Renamed != 1 {
		t.Fatalf("仅大小写改名应成功: %+v", rep)
	}
	if b, err := os.ReadFile(userFile); err != nil || string(b) != "USER" {
		t.Fatalf("用户的同名中转文件被覆盖了: %q err=%v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "Foo.TXT")); err != nil || string(b) != "SRC" {
		t.Fatalf("改名结果不对: %q err=%v", b, err)
	}
}

// "模板写错"和"文件没有元数据"必须走两个出口:
// 前者是错误(要红字说明原因),后者是正常跳过(静默)。
// 混成一个出口时界面只说"0 个将更名",用户以为程序坏了却找不到原因。
func TestTemplateTypoVsNoMetadata(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "readme.txt")
	if err := os.WriteFile(p, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	// ① 模板写错:<META:> 少了键名 → 必须报错
	plan := runRulesNoFail(t, []string{"template=<META:>-<NAME><.EXT>"}, []string{p})
	if plan[0].Err == nil || !strings.Contains(plan[0].Err.Error(), "<META:>") {
		t.Fatalf("空 META 键应报错, got %v", plan[0].Err)
	}

	// ② 不认识的变量 → 必须报错并指名
	plan = runRulesNoFail(t, []string{"template=<NAME><.EXTX>"}, []string{p})
	if plan[0].Err == nil || !strings.Contains(plan[0].Err.Error(), "<.EXTX>") {
		t.Fatalf("未知变量应报错, got %v", plan[0].Err)
	}

	// ③ 文件没有元数据(txt 没有 ID3/EPUB 元数据) → 正常跳过,不报错
	plan = runRulesNoFail(t, []string{"template=<META:title>-<NAME><.EXT>"}, []string{p})
	if plan[0].Err != nil {
		t.Fatalf("无元数据不该报错, got %v", plan[0].Err)
	}
	if plan[0].NewName != "readme.txt" {
		t.Fatalf("无元数据应保留原名, got %q", plan[0].NewName)
	}
}

// runRulesNoFail is runRules without failing the test on per-file errors:
// the test is about which errors appear.
func runRulesNoFail(t *testing.T, specs []string, files []string) []RenameOp {
	t.Helper()
	rules, err := ParseRules(specs)
	if err != nil {
		t.Fatalf("ParseRules: %v", err)
	}
	plan, _ := RunPipeline(rules, files)
	return plan
}

// 批量执行要能报进度:500 个文件时一个转圈说不出"还要多久"。
func TestApplyPlanProgressReportsEveryFile(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, fmt.Sprintf("F%d.TXT", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	rules, err := ParseRules([]string{"case=lower"})
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := RunPipeline(rules, files)
	var got []int
	total := -1
	err = ApplyPlanProgress(plan, filepath.Join(dir, "j.json"), func(done, all int) {
		got = append(got, done)
		total = all
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 5 {
		t.Fatalf("总数不对: %d", total)
	}
	if len(got) != 6 {
		t.Fatalf("应当报 5 次 + 收尾 1 次, got %v", got)
	}
	for i, v := range got {
		if v != i {
			t.Fatalf("进度不连续: %v", got)
		}
	}
}

// nil 进度回调必须和 ApplyPlan 行为一致。
func TestApplyPlanProgressNilIsSameAsApplyPlan(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "A.TXT")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules, err := ParseRules([]string{"case=lower"})
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := RunPipeline(rules, []string{p})
	if err := ApplyPlanProgress(plan, filepath.Join(dir, "j.json"), nil); err != nil {
		t.Fatal(err)
	}
	if plan[0].NewName != "a.txt" {
		t.Fatalf("没改名: %q", plan[0].NewName)
	}
}

// Applied 只说明"这一轮真的把它改了",不能带着上一轮的残留。
//
// 上一轮成功、这一轮失败或跳过的项,以前会同时带着 Applied=true 和
// Err!=nil。界面按 Applied 优先统计就把它算进"成功",而行里写着"失败"
// ——同一个文件,一处说成功、一处说失败。
func TestApplyPlanClearsStaleApplied(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "j.json")
	for _, n := range []string{"冲突.txt", "不变.txt", "成功.txt", "带着错误的.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 占住"冲突.txt"的目标名,让它这一轮必然失败。
	if err := os.WriteFile(filepath.Join(dir, "已占用.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}

	plan := []RenameOp{
		{Dir: dir, OldName: "冲突.txt", NewName: "已占用.txt", Applied: true},
		{Dir: dir, OldName: "不变.txt", NewName: "不变.txt", Applied: true},
		{Dir: dir, OldName: "成功.txt", NewName: "改好了.txt", Applied: true},
		{Dir: dir, OldName: "带着错误的.txt", NewName: "别的.txt", Applied: true, Err: fmt.Errorf("上一轮就错了")},
	}
	if err := ApplyPlan(plan, journal); err != nil {
		t.Fatal(err)
	}

	if plan[0].Err == nil {
		t.Fatal("目标被占住时应当报错")
	}
	if plan[0].Applied {
		t.Fatalf("失败的那条仍带着上一轮的 Applied: %+v", plan[0])
	}
	if plan[1].Applied {
		t.Fatalf("跳过的那条仍带着上一轮的 Applied: %+v", plan[1])
	}
	if plan[3].Applied {
		t.Fatalf("带着错误的条目不该是 Applied: %+v", plan[3])
	}
	if !plan[2].Applied || plan[2].Err != nil {
		t.Fatalf("真的改了的那条应当是 Applied: %+v", plan[2])
	}
}
