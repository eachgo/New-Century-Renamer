package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ncreamer/core"
)

// 执行已经改了磁盘、日志却没写成时,界面必须按磁盘刷新。
//
// finishApply 原来在 err != nil 时整段跳过刷新:行里还是旧名字、底栏
// 写着"执行出错",磁盘上却已经是新名字——界面和磁盘当场对不上,用户
// 以为没改成,再点一次就全撞"目标已存在"。
func TestPartialApplyWithJournalErrorStillRefreshesRows(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	dir := t.TempDir()
	a.settings.Journal = filepath.Join(dir, "journal.json")
	old := filepath.Join(dir, "OLD.TXT")
	writeTestFile(t, old, "x")
	a.files = []fileInfo{statFile(old)}
	a.steps = []guiRule{step("case.lower")}

	a.preview()
	if len(a.ops) != 1 || a.ops[0].NewName == "OLD.TXT" {
		t.Fatalf("前提不成立:预览没算出新名字, ops=%+v", a.ops)
	}
	s, ok := a.beginApply()
	if !ok {
		t.Fatal("前提不成立:忙碌态没立起来")
	}
	// 模拟 core 已经把文件改好,只是收尾写日志失败。
	newPath := filepath.Join(dir, a.ops[0].NewName)
	if err := os.Rename(old, newPath); err != nil {
		t.Fatal(err)
	}
	s.plan[0].Applied = true
	a.finishApply(s, core.ApplyReport{Renamed: 1}, errors.New("日志写不进去"))

	if got := a.files[0].path; got != newPath {
		t.Fatalf("磁盘已经是 %q,界面还指着 %q", newPath, got)
	}
	if !a.applied || a.appliedCount != 1 {
		t.Fatalf("改成功了一个却没有「刚才那批」可撤回: applied=%v count=%d",
			a.applied, a.appliedCount)
	}
	if !strings.Contains(a.status, "成功 1") {
		t.Fatalf("底栏没有报出成功数: %q", a.status)
	}
	if !strings.Contains(a.status, "日志未能更新") {
		t.Fatalf("底栏没提日志没写成(撤销会缺记录): %q", a.status)
	}
}

// 一个都没改成时,不能因为 err 之外的原因把「刚才那批」横幅点亮。
func TestNothingRenamedLeavesNoUndoBanner(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	dir := t.TempDir()
	a.settings.Journal = filepath.Join(dir, "journal.json")
	old := filepath.Join(dir, "A.TXT")
	writeTestFile(t, old, "x")
	a.files = []fileInfo{statFile(old)}
	a.steps = []guiRule{step("case.lower")}
	a.preview()
	s, ok := a.beginApply()
	if !ok {
		t.Fatal("前提不成立:忙碌态没立起来")
	}
	a.finishApply(s, core.ApplyReport{Failed: 1}, errors.New("目标被占用"))
	if a.applied || a.appliedCount != 0 {
		t.Fatalf("一个都没改成却点亮了撤销横幅: applied=%v count=%d", a.applied, a.appliedCount)
	}
	if !strings.Contains(a.status, "执行出错") {
		t.Fatalf("全失败时底栏没说执行出错: %q", a.status)
	}
}

// 刚加完文件,最后一句必须还是"预览算不出来":加文件成功不能把真正
// 要修的东西顶出屏幕。
func TestAddPathsKeepsPreviewErrorInStatus(t *testing.T) {
	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	a.steps = []guiRule{step("replace.re")}
	a.steps[0].oldStr = "[unclosed"
	a.steps[0].regex = true
	a.preview()
	if a.previewErr == "" {
		t.Fatal("前提不成立:坏正则没有让预览失败")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	writeTestFile(t, src, "x")
	a.addPaths([]string{src})
	if a.previewErr == "" {
		t.Fatal("加文件把 previewErr 清掉了")
	}
	if !strings.Contains(a.status, "预览算不出来") {
		t.Fatalf("加文件之后底栏不再提预览失败: %q", a.status)
	}
}
