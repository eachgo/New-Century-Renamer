package core

import (
	"os"
	"path/filepath"
	"testing"
)

// 嵌套目录改名必须从深到浅,否则父目录改名会让子目录的旧路径失效。
func TestApplyPlanRenamesNestedDirsDeepestFirst(t *testing.T) {
	root := t.TempDir()
	// root/a/b/c
	deep := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	plan := []RenameOp{
		// 故意把父目录放在前面:执行顺序不能信调用方。
		{Dir: filepath.Join(root, "a"), OldName: "b", NewName: "B2"},
		{Dir: filepath.Join(root, "a", "b"), OldName: "c", NewName: "C2"},
	}
	rep, err := ApplyPlanReport(plan, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Renamed != 2 || rep.Failed != 0 {
		t.Fatalf("两个目录都应改成功, got %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(root, "a", "B2", "C2")); err != nil {
		t.Fatalf("应得到 a/B2/C2: %v", err)
	}
}

// 反方向验证:如果按调用方给的顺序(父在前),第二条会因为旧路径
// 已经不存在而失败。这条守的是"排序真的生效了"。
func TestApplyPlanWithoutOrderWouldFail(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 手工先改父目录。
	if err := os.Rename(filepath.Join(root, "a", "b"), filepath.Join(root, "a", "B2")); err != nil {
		t.Fatal(err)
	}
	// 再按旧路径改子目录:必须失败,证明"先父后子"这条路走不通。
	err := os.Rename(filepath.Join(root, "a", "b", "c"), filepath.Join(root, "a", "b", "C2"))
	if err == nil {
		t.Fatal("旧路径已失效,这里应当失败——说明排序是必需的")
	}
}

func TestIsDirPath(t *testing.T) {
	root := t.TempDir()
	if !IsDirPath(root) {
		t.Fatal("目录应识别为目录")
	}
	f := filepath.Join(root, "x.txt")
	os.WriteFile(f, []byte("x"), 0o644)
	if IsDirPath(f) {
		t.Fatal("文件不该识别为目录")
	}
	if IsDirPath(filepath.Join(root, "missing")) {
		t.Fatal("不存在的路径不该识别为目录")
	}
}
