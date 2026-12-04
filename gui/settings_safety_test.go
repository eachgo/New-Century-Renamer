package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 设置必须落在用户配置目录,而不是可执行文件旁边。
//
// 装到 Program Files / /Applications 之后 exe 目录是只读的:非管理员点
// 「保存」永远失败,安装器还可能整目录重置,把接口地址和 key 一起带走。
func TestSettingsPathLivesUnderUserConfigDir(t *testing.T) {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		t.Skip("这个环境拿不到用户配置目录")
	}
	got := settingsPath()
	want := filepath.Join(dir, "ncreamer", settingsFile)
	if got != want {
		t.Fatalf("设置路径 = %q,想要 %q", got, want)
	}
	if !filepath.IsAbs(got) {
		t.Fatalf("设置路径必须是绝对路径,实际 %q", got)
	}
}

// 写盘必须是"临时文件 + rename":中途断掉只会留下旧的整份,不会留下
// 半截 JSON;而且成功之后不能把 .tmp 垃圾留在用户配置目录里。
func TestSaveSettingsIsAtomicAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "config", settingsFile)
	oldPath, oldLegacy := settingsFilePath, legacySettingsFilePath
	settingsFilePath = func() string { return dst }
	legacySettingsFilePath = func() string { return "" }
	t.Cleanup(func() { settingsFilePath, legacySettingsFilePath = oldPath, oldLegacy })

	s := defaultSettings()
	s.SplitL, s.SplitM = 311, 377
	if err := SaveSettings(s); err != nil {
		t.Fatalf("第一次写设置: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	var got Settings
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("写下去的不是完整 JSON: %v\n%s", err, b)
	}
	if got.SplitL != 311 || got.SplitM != 377 {
		t.Fatalf("写回的值不对: %v/%v", got.SplitL, got.SplitM)
	}

	// 覆盖写一次:旧的整份被换掉,读出来仍然是可解析的整份。
	s.SplitL, s.SplitM = 355, 401
	if err := SaveSettings(s); err != nil {
		t.Fatalf("覆盖写设置: %v", err)
	}
	b, err = os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("覆盖之后不是完整 JSON: %v\n%s", err, b)
	}
	if got.SplitL != 355 || got.SplitM != 401 {
		t.Fatalf("覆盖之后的值不对: %v/%v", got.SplitL, got.SplitM)
	}

	ents, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "."+settingsFile+".tmp-") {
			t.Errorf("写完之后留下了临时文件 %q:成功路径必须先 rename 再清空 tmp", e.Name())
		}
	}
}

// 第一次用新版本:新位置还没文件,设置还在 exe 旁边。老用户的接口地址、
// key、步骤和分栏宽度不能因为换了目录就全部丢掉。
func TestLoadSettingsMigratesLegacyFileOnce(t *testing.T) {
	dir := t.TempDir()
	newPath := filepath.Join(dir, "config", settingsFile)
	legacyPath := filepath.Join(dir, "install", settingsFile)
	oldPath, oldLegacy := settingsFilePath, legacySettingsFilePath
	settingsFilePath = func() string { return newPath }
	legacySettingsFilePath = func() string { return legacyPath }
	t.Cleanup(func() { settingsFilePath, legacySettingsFilePath = oldPath, oldLegacy })

	legacy := defaultSettings()
	legacy.AI.Base = "http://127.0.0.1:1234/v1"
	legacy.AI.Model = "old-model"
	legacy.SplitL, legacy.SplitM = 288, 366
	if err := writeFileAtomic(legacyPath, mustJSON(legacy)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("前提不成立:新位置已经有文件 (err=%v)", err)
	}

	got := LoadSettings()
	if got.AI.Base != legacy.AI.Base || got.AI.Model != legacy.AI.Model {
		t.Fatalf("没接回旧配置: base=%q model=%q", got.AI.Base, got.AI.Model)
	}
	if got.SplitL != 288 || got.SplitM != 366 {
		t.Fatalf("没接回旧的分栏宽度: %v/%v", got.SplitL, got.SplitM)
	}

	// 迁移要真落盘:下一次启动走新路径,不该再依赖旧文件。
	b, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatalf("迁移之后新位置没有设置文件: %v", err)
	}
	var migrated Settings
	if err := json.Unmarshal(b, &migrated); err != nil {
		t.Fatalf("迁移写下去的不是完整 JSON: %v", err)
	}
	if migrated.AI.Base != legacy.AI.Base || migrated.SplitM != 366 {
		t.Fatalf("迁移落盘的值不对: %+v", migrated.AI)
	}
	// 旧文件不删:回退到旧版本的用户还得能用。
	if _, err := os.Stat(legacyPath); err != nil {
		t.Errorf("旧设置文件不该被删掉: %v", err)
	}

	// 新位置已有文件时不再读旧的:用户在新版本里改过的值优先。
	migrated.AI.Model = "new-model"
	if err := writeFileAtomic(newPath, mustJSON(migrated)); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings(); got.AI.Model != "new-model" {
		t.Fatalf("新位置已有设置时又读了旧文件: model=%q", got.AI.Model)
	}
}

// 写不进去时必须说出来。以前是 `_ = SaveSettings(...)`:拖动分栏、钉规则、
// 折叠分组全都静默失败,用户下次启动才发现调整全没了。
func TestSaveFailureIsVisibleInStatus(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldPath := settingsFilePath
	settingsFilePath = func() string { return filepath.Join(blocker, "config", settingsFile) }
	t.Cleanup(func() { settingsFilePath = oldPath })

	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	a.splitL, a.splitM = 300, 420
	a.persistSplit()
	if !strings.Contains(a.status, "没能存下来") {
		t.Fatalf("写盘失败没有进底栏,status=%q", a.status)
	}
	if !strings.Contains(a.status, "分栏宽度") {
		t.Fatalf("失败提示没说清是什么没存下来: %q", a.status)
	}
}
