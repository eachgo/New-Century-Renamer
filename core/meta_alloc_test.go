package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// headBytes 以前先按上限整块 make,再问文件有多大:一个 8 KB 的 mkv 也
// 会分配 4 MiB,mp3 分配 512 KiB。加一个几百个文件的目录就是几百 MB 的
// 瞬时分配(见 BenchmarkExtractMetaSmallFiles 的 before/after)。
// 现在缓冲不得超过文件实际大小。
func TestHeadBytesOnlyAllocatesFileSize(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		n    int
	}{
		{"small.mkv", 4 << 20},
		{"small.mp3", 512 << 10},
		{"small.flac", 256 << 10},
	} {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, make([]byte, 8192), 0o644); err != nil {
			t.Fatal(err)
		}
		b := headBytes(p, tc.n)
		if len(b) != 8192 {
			t.Fatalf("%s: 读到 %d 字节, 应为 8192", tc.name, len(b))
		}
		if cap(b) > 8192 {
			t.Fatalf("%s: 为 8 KB 文件分配了 %d 字节缓冲 (cap=%d)", tc.name, tc.n, cap(b))
		}
	}
}

// 空文件和读不到的文件:返回空切片即可,不能按上限分配,也不能 panic。
func TestHeadBytesEmptyAndMissing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "empty.mkv")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if b := headBytes(p, 4<<20); len(b) != 0 {
		t.Fatalf("空文件应返回 0 字节, got %d", len(b))
	}
	if b := headBytes(filepath.Join(dir, "nope.mkv"), 4<<20); b != nil {
		t.Fatalf("不存在的文件应返回 nil, got %v", b)
	}
	if b := headBytes(p, 0); b != nil {
		t.Fatalf("n=0 应立即返回 nil, got %v", b)
	}
}

// 一整批小文件的元数据解析必须停在"KB 级"。旧实现在这里要分配
// 50*4 MiB (mkv) + 50*512 KiB (mp3) ≈ 225 MB。
func TestExtractMetaSmallBatchAllocations(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	body := make([]byte, 8192)
	for i := 0; i < 50; i++ {
		for _, ext := range []string{"mkv", "mp3"} {
			p := filepath.Join(dir, "f"+strconv.Itoa(i)+"."+ext)
			if err := os.WriteFile(p, body, 0o644); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, p)
		}
	}
	// 先跑一遍,把首次调用的固定开销(路径、map)排除在测量之外。
	for _, p := range paths {
		_ = ExtractMeta(p)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for _, p := range paths {
		_ = ExtractMeta(p)
	}
	runtime.ReadMemStats(&after)
	alloc := after.TotalAlloc - before.TotalAlloc
	if alloc > 5<<20 {
		t.Fatalf("100 个小文件分配了 %d 字节, 应 < 5 MiB", alloc)
	}
	t.Logf("100 个小文件分配 %d 字节", alloc)
}

func BenchmarkExtractMetaSmallFiles(b *testing.B) {
	dir := b.TempDir()
	var paths []string
	body := make([]byte, 8192)
	for i := 0; i < 50; i++ {
		for _, ext := range []string{"mkv", "mp3"} {
			p := filepath.Join(dir, "f"+strconv.Itoa(i)+"."+ext)
			if err := os.WriteFile(p, body, 0o644); err != nil {
				b.Fatal(err)
			}
			paths = append(paths, p)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, p := range paths {
			_ = ExtractMeta(p)
		}
	}
}
