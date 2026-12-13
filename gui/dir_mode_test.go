package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"ncreamer/core"
)

// dirApp 造一个"清单里已经有两个子文件夹"的 app。
func dirApp(t *testing.T) (*app, string) {
	t.Helper()
	root := t.TempDir()
	for _, n := range []string{"Photo-Album", "2024-Trip"} {
		if err := os.MkdirAll(filepath.Join(root, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(t.TempDir(), "journal.json")
	a.steps = []guiRule{step("case.lower")}
	a.stepUID = a.steps[0].opUID
	a.addDirPaths([]string{root})
	a.preview()
	return a, root
}

// 加进来的必须是子目录本身,而不是里面的文件;根目录不能进清单。
func TestAddDirPathsAddsSubdirectoriesOnly(t *testing.T) {
	a, root := dirApp(t)
	if len(a.files) != 2 {
		t.Fatalf("应加进 2 个子目录, got %d", len(a.files))
	}
	for _, f := range a.files {
		if !f.isDir {
			t.Fatalf("%s 应标记为目录", f.path)
		}
		if filepath.Dir(f.path) != filepath.Clean(root) {
			t.Fatalf("%s 应是 root 的直接子目录", f.path)
		}
	}
	if !a.dirMode() {
		t.Fatal("清单应处于目录模式")
	}
}

// 文件夹和文件不能混排:目录改名会让里面每一条路径失效。
func TestListRefusesToMixDirsAndFiles(t *testing.T) {
	a, root := dirApp(t)
	before := len(a.files)

	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.addPaths([]string{file})
	if len(a.files) != before {
		t.Fatalf("目录模式下加文件应被拒绝, got %d 个", len(a.files))
	}
	if !strings.Contains(a.status, "不能在同一批里改名") {
		t.Fatalf("应说清为什么拒绝, got %q", a.status)
	}

	// 反方向:文件清单里加子目录也要拒绝。
	b := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	b.settings.Journal = filepath.Join(t.TempDir(), "j.json")
	b.addPaths([]string{file})
	if len(b.files) != 1 {
		t.Fatalf("应先加进 1 个文件, got %d", len(b.files))
	}
	b.addDirPaths([]string{root})
	if len(b.files) != 1 {
		t.Fatalf("文件模式下加目录应被拒绝, got %d 个", len(b.files))
	}
}

// 目录行要说清"这一行是文件夹",否则混排时最危险的不是改错,
// 而是根本没看出它是目录。
func TestDirRowShowsFolderMark(t *testing.T) {
	a, _ := dirApp(t)
	tt := ui.NewTester(a.view, 1280, 720)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	if !tt.HasText("文件夹") {
		t.Fatalf("目录行应有「文件夹」标记: %v", tt.Texts())
	}
}

// 目录模式里「添加文件…」必须点不动。
func TestDirModeDisablesAddFiles(t *testing.T) {
	a, _ := dirApp(t)
	tt := ui.NewTester(a.view, 1280, 720)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	info, ok := tt.Access("添加文件…")
	if !ok {
		t.Fatal("找不到「添加文件…」")
	}
	if !info.Disabled {
		t.Fatal("目录模式下「添加文件…」应当是灰的")
	}
}

// 嵌套目录:应用计划时从深到浅改,父目录改名不能让子目录失效。
// 这一条走 GUI 的 startApply 路径,验证它拿到的计划真的按深度排了。
func TestNestedDirsApplyDeepestFirst(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Outer", "Inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.settings.Journal = filepath.Join(t.TempDir(), "journal.json")

	// 故意把父目录排在前面:GUI 拿到的计划顺序不该被信任。
	a.files = []fileInfo{
		statDirInfo(filepath.Join(root, "Outer")),
		statDirInfo(filepath.Join(root, "Outer", "Inner")),
	}
	a.ops = []core.RenameOp{
		{Dir: root, OldName: "Outer", NewName: "outer"},
		{Dir: filepath.Join(root, "Outer"), OldName: "Inner", NewName: "inner"},
	}
	a.bumpFiles()
	a.applied = false
	a.apply()

	if _, err := os.Stat(filepath.Join(root, "outer", "inner")); err != nil {
		t.Fatalf("应得到 outer/inner: %v", err)
	}
}
