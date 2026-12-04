package main

import (
	"os"
	"path/filepath"
	"testing"
)

// `ncreamer-gui.exe D:\TV`、把文件拖到 exe 图标上,都该真的把东西加进来。
//
// 原来 main() 从不看 os.Args:第二实例把参数投过来也没人接,用户双击
// 一个文件夹启动,窗口里是空的,还以为拖错了。
func TestStartupPathsAcceptsFoldersAndAnyExtension(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "TV")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	// 不是媒体扩展名也要收:重命名器对扩展名没有意见。
	odd := filepath.Join(dir, "notes.weird")
	writeTestFile(t, odd, "x")

	got := startupPaths([]string{folder, odd, "-flag", "--x", filepath.Join(dir, "missing")})
	if len(got) != 2 || got[0] != folder || got[1] != odd {
		t.Fatalf("启动参数筛选错了: %v", got)
	}
}

// 自己(第二实例被拒绝后重新投递参数时)不能被当成"要打开的文件"。
func TestStartupPathsSkipsTheExecutable(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skip("拿不到测试二进制路径")
	}
	if got := startupPaths([]string{exe}); len(got) != 0 {
		t.Fatalf("把自己的 exe 当成文件加进来了: %v", got)
	}
}
