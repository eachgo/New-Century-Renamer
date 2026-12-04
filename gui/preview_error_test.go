package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 预览算不出来时,界面要能直接把人送到出问题的那一步。
//
// 原来只有一句「第 3 步「正则替换」：…」——用户读完还得回列表里数到
// 第三行,再点开它。步骤多的时候这一步比读报错还费劲。
func TestPreviewErrorOffersToJumpToTheStep(t *testing.T) {
	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings()}
	a.steps = []guiRule{step("case.lower"), step("replace.re"), step("case.upper")}
	a.steps[1].oldStr = "[a-z"
	a.steps[1].regex = true
	a.stepSel = 2 // 故意停在别处:跳转才有意义
	// 红条长在右栏文件区里,所以得有一个文件才看得见。
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	writeTestFile(t, src, "x")
	a.addPaths([]string{src})

	tt := ui.NewTester(a.view, 1400, 900)
	tt.Frame()
	a.preview()
	tt.Frame()

	if a.previewErr == "" {
		t.Fatal("坏正则应当让整轮预览算不出来")
	}
	if a.previewErrStep != 1 {
		t.Fatalf("出错步骤应是第 2 步(下标 1),实际 %d", a.previewErrStep)
	}
	// 报错要指到具体那一步,而不是只说"规则 2"。
	if !tt.HasText("第 2 步") {
		t.Fatalf("报错里应指出是第 2 步,屏幕上只有: %v", tt.Texts())
	}
	if !tt.HasText("去修这一步") {
		t.Fatal("认得出是哪一步时,该给一个「去修这一步」的入口")
	}

	if err := tt.Click("去修这一步"); err != nil {
		t.Fatalf("点不到「去修这一步」: %v", err)
	}
	tt.Frame()
	if a.stepSel != 1 {
		t.Fatalf("点完应当选中出问题的那一步(下标 1),实际 %d", a.stepSel)
	}
}

// 认不出是哪一步时不许瞎猜:不给跳转按钮,报错原样显示。
func TestPreviewErrorWithoutAStepStillShowsText(t *testing.T) {
	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	a.steps = []guiRule{step("case.lower")}
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	writeTestFile(t, src, "x")
	a.addPaths([]string{src})
	tt := ui.NewTester(a.view, 1400, 900)
	tt.Frame()

	a.previewErr = "规则 9：未知规则 \"nope\""
	a.previewErrStep = -1
	tt.Frame()

	if !tt.HasText("预览算不出来") {
		t.Fatal("整轮算不出来时该有红条")
	}
	if tt.HasText("去修这一步") {
		t.Fatal("认不出是哪一步时不该给跳转按钮")
	}
}

// 一条文件都没有的时候,坏正则同样要当场看见。
//
// 红条原来长在"有文件"那一支里:刚打开软件、还没拖文件,把正则写错
// 输入框不红、编辑区不报错,唯一的一句话藏在左下角灰字里。用户以为
// 是清单为空所以不预览,实际上规则本身已经坏了。
func TestPreviewErrorShowsEvenWithNoFiles(t *testing.T) {
	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	a.steps = []guiRule{step("replace.re")}
	a.steps[0].oldStr = "[unclosed"
	a.steps[0].regex = true
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	a.preview()
	tt.Frame()
	if a.previewErr == "" {
		t.Fatal("前提不成立:坏正则没有让预览失败")
	}
	if !tt.HasText("预览算不出来") {
		t.Fatalf("空文件列表下看不到红条,屏幕文本: %v", tt.Texts())
	}
	if !tt.HasText("去修这一步") {
		t.Fatal("空文件列表下也该给「去修这一步」")
	}
	th := a.currentTheme().light
	if got := a.statusColor(th); got != th.Danger {
		t.Fatalf("预览失败时底栏仍是普通色 %v:用户扫过去不会停在这句话上", got)
	}
}

// 出错的那一步,输入框本身要标红并带上原因,而不是只在外层红条里说一句。
func TestBrokenStepFieldIsMarkedInvalid(t *testing.T) {
	a := &app{stepSel: 0, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	a.steps = []guiRule{step("replace.re")}
	a.steps[0].oldStr = "[unclosed"
	a.steps[0].regex = true
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	writeTestFile(t, src, "x")
	a.addPaths([]string{src})
	tt := ui.NewTester(a.view, 1400, 900)
	tt.Frame()
	a.preview()
	tt.Frame()

	field, ok := tt.AccessByRole(ui.RoleTextField, "查找")
	if !ok {
		t.Fatalf("找不到「查找」输入框,现有控件: %+v", tt.AccessAll())
	}
	if !field.Invalid {
		t.Fatal("坏正则所在的输入框没有 aria-invalid:读屏和视觉都收不到这个信号")
	}
	if field.Description == "" && len(field.ErrorMessage) == 0 {
		t.Fatal("输入框没有带错误说明")
	}
}

// 标题写「任务步骤（2）」,底栏不能还停在「1 步已排好」。
//
// specKey 以前只拼每个步骤的 spec:新加的空步骤 spec 是空串,指纹不变,
// 实时预览不重算,底栏就停在上一句。下标必须算进步骤指纹。
func TestEmptyStepCountsInStatus(t *testing.T) {
	a := &app{stepSel: -1, fileSel: -1, settings: defaultSettings(), previewErrStep: -1}
	a.settings.Journal = filepath.Join(t.TempDir(), "j.json")
	a.steps = []guiRule{step("seq.prefix")}
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("1 步已排好") {
		t.Fatalf("起步时底栏应当是 1 步,文本: %v", tt.Texts())
	}

	// 再加一条还没选类型的步骤:标题会立刻变成 2,底栏必须跟着变。
	a.stepUID++
	a.steps = append(a.steps, guiRule{opUID: a.stepUID})
	tt.Frame()
	tt.Frame()
	if !tt.HasText("任务步骤（2）") {
		t.Fatalf("标题没有变成 2 步,文本: %v", tt.Texts())
	}
	if !tt.HasText("2 步已排好") {
		t.Fatalf("底栏还停在旧步数,文本: %v", tt.Texts())
	}
}
