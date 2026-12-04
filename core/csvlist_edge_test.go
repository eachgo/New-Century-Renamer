package core

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCSVRows(t *testing.T, path string, rows [][]string) {
	t.Helper()
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Excel 截断/清空 sha256 单元格时,旧代码在 sum[:12] 处 panic。
func TestImportCSVRejectsMalformedFingerprint(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(dir, "list.csv")
	writeCSVRows(t, csvPath, [][]string{
		{"sha256", "dir", "name", "new_name"},
		{"", dir, "a.txt", "x.txt"},
		{"abc", dir, "a.txt", "x.txt"},
		{strings.Repeat("z", 64), dir, "a.txt", "x.txt"},
	})
	plan, errs := ImportCSV(csvPath)
	if len(plan) != 3 || len(errs) != 3 {
		t.Fatalf("plan=%d errs=%d, want 3/3", len(plan), len(errs))
	}
	for i, op := range plan {
		if op.Err == nil {
			t.Fatalf("第 %d 行应报错", i+1)
		}
		if !strings.Contains(op.ErrText, "指纹") {
			t.Errorf("第 %d 行的错误应说明指纹问题：%q", i+1, op.ErrText)
		}
	}
}

// 旧实现对每一行都重扫目录、逐文件算哈希,导回一大张表是 O(N²)。
// 这里用可计数的哈希入口证明:每行只尝试一次记录名,目录索引只建一次。
func TestImportCSVHashWorkIsLinear(t *testing.T) {
	dir := t.TempDir()
	const n = 48
	var files []string
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, fmt.Sprintf("old-%02d.bin", i))
		body := fmt.Sprintf("content-%02d-%s", i, strings.Repeat("x", i))
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	var buf bytes.Buffer
	if err := ExportCSV(&buf, files); err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(buf.String(), "\xef\xbb\xbf")))
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows[1:] {
		rows[i+1][3] = fmt.Sprintf("new-%02d.bin", i)
	}
	csvDir := t.TempDir() // 别把 list.csv 放进被扫描的目录
	csvPath := filepath.Join(csvDir, "list.csv")
	writeCSVRows(t, csvPath, rows)

	// 全部改名:记录名都失配,定位只能靠内容指纹
	for i := 0; i < n; i++ {
		if err := os.Rename(files[i], filepath.Join(dir, fmt.Sprintf("moved-%02d.bin", i))); err != nil {
			t.Fatal(err)
		}
	}

	orig := hashFile
	calls := 0
	hashFile = func(p string) (string, error) {
		calls++
		return orig(p)
	}
	t.Cleanup(func() { hashFile = orig })

	plan, errs := ImportCSV(csvPath)
	for _, e := range errs {
		t.Fatalf("import: %v", e)
	}
	if len(plan) != n {
		t.Fatalf("plan=%d, want %d", len(plan), n)
	}
	for i, op := range plan {
		if op.Err != nil {
			t.Fatalf("第 %d 行: %v", i+2, op.Err)
		}
		if wantOld, wantNew := fmt.Sprintf("moved-%02d.bin", i), fmt.Sprintf("new-%02d.bin", i); op.OldName != wantOld || op.NewName != wantNew {
			t.Fatalf("第 %d 行定位错: got %q -> %q, want %q -> %q", i+2, op.OldName, op.NewName, wantOld, wantNew)
		}
	}
	// 每行一次记录名探测 + 每目录一次 N 个文件的索引 = 2N。
	if limit := 2*n + 4; calls > limit {
		t.Fatalf("哈希调用 %d 次,超过线性上限 %d（N=%d），疑似回到 O(N²)", calls, limit, n)
	}
	t.Logf("N=%d: %d 次哈希调用（线性上限 %d）", n, calls, 2*n+4)
}

func BenchmarkImportCSVManyRenamedFiles(b *testing.B) {
	dir := b.TempDir()
	const n = 64
	var files []string
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, fmt.Sprintf("old-%02d.bin", i))
		body := fmt.Sprintf("content-%02d-%s", i, strings.Repeat("x", i))
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
		files = append(files, p)
	}
	var buf bytes.Buffer
	if err := ExportCSV(&buf, files); err != nil {
		b.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(buf.String(), "\xef\xbb\xbf")))
	rows, err := r.ReadAll()
	if err != nil {
		b.Fatal(err)
	}
	for i := range rows[1:] {
		rows[i+1][3] = fmt.Sprintf("new-%02d.bin", i)
	}
	csvPath := filepath.Join(b.TempDir(), "list.csv")
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	if err := w.WriteAll(rows); err != nil {
		b.Fatal(err)
	}
	w.Flush()
	if err := os.WriteFile(csvPath, out.Bytes(), 0o644); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if err := os.Rename(files[i], filepath.Join(dir, fmt.Sprintf("moved-%02d.bin", i))); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		plan, errs := ImportCSV(csvPath)
		if len(errs) != 0 || len(plan) != n {
			b.Fatalf("plan=%d errs=%d", len(plan), len(errs))
		}
	}
}
