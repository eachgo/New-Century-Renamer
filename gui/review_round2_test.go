package main

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"ncreamer/core"

	"github.com/egoist/mygo/ui"
)

// ---- A1 / P-302:留空的日志路径必须回填默认值 ----
//
// 占位符与变更摘要都说"留空用默认",但保存时没回填,于是
// a.settings.Journal == "" → ApplyPlanReport 跳过写日志,而底栏
// 仍说"可用撤销上次退回"。承诺一条不存在的退路比不承诺更糟。
func TestSavingBlankJournalFillsDefault(t *testing.T) {
	a := &app{stepSel: -1, settings: defaultSettings(), settingsDraft: defaultSettings()}
	a.settingsDraft.Journal = "   "
	a.openSettings()
	a.settingsDraft.Journal = "   " // openSettings 会重新灌一次草稿
	a.commitSettings()
	if strings.TrimSpace(a.settings.Journal) == "" {
		t.Fatal("留空保存后 Journal 仍是空的:底栏会承诺一条不存在的撤销路径")
	}
	// 比的是生产代码真正用的那个钩子(TestMain 会把它重定向到临时目录),
	// 不是 defaultJournalPath 这个"真实路径"实现。
	if a.settings.Journal != journalFilePath() {
		t.Fatalf("应回填默认日志路径,实际 %q 期望 %q", a.settings.Journal, journalFilePath())
	}
}

// ---- A1 / P-302:没写日志就不能说"可用撤销上次" ----
func TestApplyStatusOnlyPromisesUndoWhenJournalWritten(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.settings.Journal = "" // 用户把日志关掉了(旧配置里可能就是这样)
	a.addPaths([]string{newTestFile(t, "a.txt")})
	a.preview()
	s, ok := a.beginApply()
	if !ok {
		t.Fatal("应能开始执行")
	}
	rep := core.ApplyReport{Renamed: 1, Ops: []core.RenameOp{{Applied: true}}}
	a.finishApply(s, rep, nil)
	if strings.Contains(a.status, "可用") {
		t.Fatalf("没写日志却承诺可撤销: %q", a.status)
	}
	if !strings.Contains(a.status, "无法") {
		t.Fatalf("应说明无法撤销,实际 %q", a.status)
	}
}

// ---- A2 / P-301:撤销清空不能把旧计划标成"当前最新" ----
//
// 清空 → 改步骤 → 撤销清空。此时 a.ops 是按清空前的旧规则算的,
// 若快照取当前的 specKey(),planStale() 会误判为新鲜,执行按钮亮着,
// 按下去就是"用旧规则改新清单"。
func TestUndoClearKeepsOldPlanSpecSoStaleIsDetected(t *testing.T) {
	dir := t.TempDir()
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.settings.Journal = dir + "/journal.json"
	a.addPaths([]string{newTestFile(t, "a.txt"), newTestFile(t, "b.txt")})
	r1 := baseRule("template") // kind 关键字
	r1.opID = "tpl"            // catalog 里的 id
	r1.tpl = "renamed_<NAME><.EXT>"
	r1.opUID = 1
	a.steps = []guiRule{r1}
	a.preview()
	if a.planStale() {
		t.Fatal("前置条件:刚算完的计划不该是过期的")
	}
	oldSpec := a.planSpec
	a.clearedFiles, a.clearedOps = a.files, a.ops
	a.clearedPlanSpec = a.planSpec
	a.clearedOrder = a.nextOrder
	a.files, a.ops = nil, nil
	a.bumpFiles()

	// 清空之后用户改了步骤
	r2 := baseRule("template")
	r2.opID = "tpl"
	r2.tpl = "other_<NAME><.EXT>"
	r2.opUID = 2
	a.steps = []guiRule{r2}

	a.undoClear()
	if len(a.files) != 2 {
		t.Fatalf("应恢复 2 个文件,实际 %d", len(a.files))
	}
	if a.planSpec != oldSpec {
		t.Fatalf("恢复的计划应带着清空前的 spec,实际 %q 期望 %q", a.planSpec, oldSpec)
	}
	if !a.planStale() {
		t.Fatal("步骤已改过,旧计划必须被判成过期——否则执行按钮亮着,改的是新清单配旧规则")
	}
}

// 步骤没变时,撤销清空之后计划必须仍然新鲜(不能一律标过期)。
func TestUndoClearStaysFreshWhenStepsUnchanged(t *testing.T) {
	dir := t.TempDir()
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.settings.Journal = dir + "/journal.json"
	a.addPaths([]string{newTestFile(t, "a.txt")})
	r1 := baseRule("template") // kind 关键字
	r1.opID = "tpl"            // catalog 里的 id
	r1.tpl = "renamed_<NAME><.EXT>"
	r1.opUID = 1
	a.steps = []guiRule{r1}
	a.preview()
	a.clearedFiles, a.clearedOps = a.files, a.ops
	a.clearedPlanSpec = a.planSpec
	a.clearedOrder = a.nextOrder
	a.files, a.ops = nil, nil
	a.bumpFiles()

	a.undoClear()
	if a.planStale() {
		t.Fatalf("步骤没变,恢复的计划不该过期(%s)", a.planStaleWhy())
	}
}

// ---- A3 / N-111:restoreSteps 必须给每条步骤分配唯一 opUID ----
//
// 全是 0 时 stepList.Key 每行返回同一个值:严格模式的 ui.Tester 会
// panic,生产里则是行状态串扰。
func TestRestoreStepsAssignsUniqueOpUID(t *testing.T) {
	s := defaultSettings()
	s.Steps = []flowStep{
		{ID: "tpl", Args: map[string]string{"tpl": "renamed_<NAME><.EXT>"}},
		{ID: "replace", Args: map[string]string{"oldStr": "a", "newStr": "b"}},
	}
	a := &app{stepSel: -1, fileSel: -1, settings: s}
	a.restoreSteps()
	if len(a.steps) != 2 {
		t.Fatalf("应恢复 2 条步骤,实际 %d", len(a.steps))
	}
	seen := map[int]bool{}
	for i, st := range a.steps {
		if st.opUID == 0 {
			t.Errorf("第 %d 条步骤的 opUID 是 0:列表行会共用同一个 Key", i)
		}
		if seen[st.opUID] {
			t.Errorf("第 %d 条步骤的 opUID=%d 与前面重复", i, st.opUID)
		}
		seen[st.opUID] = true
	}
}

// ---- A4 / C-103:#N 的 Tooltip 不能把 <N> 说成模板变量 ----
func TestSeqTooltipMentionsSeqNotN(t *testing.T) {
	src := mustReadFile(t, "view_files.go")
	if strings.Contains(src, "模板里的 <N> 取这个值") {
		t.Fatal("Tooltip 仍把 <N> 说成模板变量:模板只认 <SEQ>")
	}
	if !strings.Contains(src, "<SEQ>") {
		t.Fatal("Tooltip 应说明模板里用 <SEQ>")
	}
}

// ---- A5 / P-101:取消对话框不能把底栏变成"还没有文件" ----
func TestCancelDialogKeepsStatusWhenFilesLoaded(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.addPaths([]string{newTestFile(t, "a.txt"), newTestFile(t, "b.txt")})
	a.status = "已加载 2 个文件"
	a.statusBeforeDialog = a.status
	// 用户在系统对话框里点了取消
	a.restoreStatusAfterCancel()
	if a.status != "已加载 2 个文件" {
		t.Fatalf("取消后状态应放回原样,实际 %q", a.status)
	}
}

// 有文件但状态为空时,底栏不能写"还没有文件"。
func TestStatusBarDoesNotClaimEmptyWhenFilesLoaded(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.addPaths([]string{newTestFile(t, "a.txt")})
	a.status = ""
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if tt.HasText("还没有文件") {
		t.Fatal("清单里有 1 个文件,底栏却说'还没有文件'")
	}
	if !tt.HasText("已加载 1 个文件") {
		t.Fatal("应给出中性摘要'已加载 1 个文件'")
	}
}

// 真没有文件时才说"还没有文件"。
func TestStatusBarSaysEmptyWhenNoFiles(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.status = ""
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("还没有文件") {
		t.Fatal("清单为空时应显示'还没有文件'")
	}
}

// ---- A6 / N-303:重开撤销历史要回到顶部 ----
func TestOpenUndoHistoryResetsScroll(t *testing.T) {
	dir := t.TempDir()
	journal := dir + "/journal.json"
	// 真的写两批进日志:只有列表非空时才会走到"打开弹窗"那一支,
	// 否则测的是"没有记录"的提前返回,滚动位置根本没被用到。
	for i := 0; i < 2; i++ {
		old := dir + "/f" + strconv.Itoa(i) + ".txt"
		if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		plan := []core.RenameOp{{Dir: dir, OldName: "f" + strconv.Itoa(i) + ".txt", NewName: "g" + strconv.Itoa(i) + ".txt"}}
		if _, err := core.ApplyPlanReport(plan, journal, nil); err != nil {
			t.Fatal(err)
		}
	}

	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.settings.Journal = journal
	a.undoScroll = ui.ScrollState{Y: 137}
	a.openUndoHistory()
	if !a.undoOpen {
		t.Fatal("有 2 批记录,弹窗应打开")
	}
	if a.undoScroll.Y != 0 {
		t.Fatalf("重开历史弹窗应回到顶部,实际 Y=%v", a.undoScroll.Y)
	}

	// 关掉再开:用户上次滚到了中间,重新点开必须回到最新那批。
	a.undoOpen = false
	a.undoScroll = ui.ScrollState{Y: 88}
	a.openUndoHistory()
	if a.undoScroll.Y != 0 {
		t.Fatalf("关闭再打开应回到顶部,实际 Y=%v", a.undoScroll.Y)
	}
}

// ---- B7 / V-202:文件名主干截断后要有完整悬停提示 ----
func TestTruncatedStemHasTooltip(t *testing.T) {
	src := mustReadFile(t, "view_files.go")
	if !strings.Contains(src, "Tooltip(stem + ext)") {
		t.Fatal("主干截断后没有完整文件名的 Tooltip:窄栏里认不出是哪个文件")
	}
}

// ---- B8 / P-205 + P-206:查找输入框对齐 + 报错不裁切 ----
func TestFindColumnFillsWidthAndErrorWraps(t *testing.T) {
	src := mustReadFile(t, "rules_editor.go")
	if !strings.Contains(src, "ui.Column(c).FillWidth().Gap(4)") {
		t.Fatal("「查找」这一列缺 FillWidth:与下方「替换为」右缘对不齐")
	}
	// 红色报错那句不能带 SingleLine,否则后半句被裁掉。
	for _, line := range strings.Split(src, "\n") {
		if strings.Contains(line, "查找内容不能为空") && strings.Contains(line, "SingleLine()") {
			t.Fatalf("红色报错带 SingleLine,后半句会被裁切: %s", strings.TrimSpace(line))
		}
	}
}

// ---- B9 / P-202:窄屏设置分支也要有 Label ----
func TestNarrowSettingsAIInputsHaveLabels(t *testing.T) {
	src := mustReadFile(t, "settings_ui.go")
	// 两个分支各两处 Label("接口地址") / Label("模型")
	if n := strings.Count(src, `Label("接口地址")`); n < 2 {
		t.Fatalf("「接口地址」的 Label 只出现 %d 次,窄屏分支漏了", n)
	}
	if n := strings.Count(src, `Label("模型")`); n < 2 {
		t.Fatalf("「模型」的 Label 只出现 %d 次,窄屏分支漏了", n)
	}
}

// ---- C10 / V-301:filesSignature 按代际号缓存 ----
func TestFilesSignatureIsCachedByGeneration(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings()}
	a.addPaths([]string{newTestFile(t, "a.txt"), newTestFile(t, "b.txt")})
	first := a.filesSignature()
	if !a.filesSigValid || a.filesSigGen != a.filesGen {
		t.Fatal("算过一次之后应留下缓存")
	}
	if again := a.filesSignature(); again != first {
		t.Fatalf("同一代际下两次摘要应一致: %q vs %q", first, again)
	}
	// 篡改缓存,验证第二次真的走了缓存(而不是又算了一遍)
	a.filesSig = "cached-marker"
	if got := a.filesSignature(); got != "cached-marker" {
		t.Fatal("同代际下没有读缓存:每帧仍在重算 SHA-256")
	}
	// 清单变了,缓存必须失效
	a.bumpFiles()
	if got := a.filesSignature(); got == "cached-marker" {
		t.Fatal("清单变了,摘要缓存却没失效")
	}

	// 忘了 bump 也不能给出错的答案:代际号没动、内容却换了(重排或
	// 等量替换),缓存必须靠廉价指纹自己发现。这条守的是"漏一次
	// bumpFiles 就把过期计划说成新鲜"——那会让执行按钮亮着。
	_ = a.filesSignature()
	marker := a.filesSignature()
	a.files[0], a.files[1] = a.files[1], a.files[0] // 故意不 bumpFiles
	if got := a.filesSignature(); got == marker {
		t.Fatal("清单重排后摘要没变:缓存只信代际号,漏 bump 就会失效")
	}
}

// ---- C11 / P-304 + N-301:token 扫描覆盖所有界面文件 ----
func TestUIFilesIncludeUndoHistoryAndFlows(t *testing.T) {
	have := make(map[string]bool, len(uiFiles))
	for _, f := range uiFiles {
		have[f] = true
	}
	for _, want := range []string{
		"undo_history.go", "flows.go", "control_look.go", "dialog_style.go",
		"flowchart.go", "theme.go", "illustration.go",
	} {
		if !have[want] {
			t.Errorf("%s 没被 token 扫描覆盖:它画界面,取值必须落在阶梯上", want)
		}
	}
}

// ---- 测试辅助 ----

func mustReadFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("读不到 %s: %v", name, err)
	}
	return string(b)
}
