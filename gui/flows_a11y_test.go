package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// flowDialogApp 打开流程弹窗,并把设置写盘重定向到临时目录。
func flowDialogApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), settingsFile)
	oldPath := settingsFilePath
	settingsFilePath = func() string { return dst }
	t.Cleanup(func() { settingsFilePath = oldPath })
	a := flowApp(t)
	a.flowOpen = true
	tt := ui.NewTester(a.view, 1280, 900)
	tt.Frame()
	return a, tt
}

// 预设卡片必须是一颗真的按钮:能 Tab 进去、能回车按下。
//
// 以前整张卡是 Column 里套一个按钮,外层不可聚焦,真机 UIA 树里四张
// 预设全是静态「文本」,纯键盘用户根本用不了。
func TestFlowCardsAreFocusableButtons(t *testing.T) {
	a, tt := flowDialogApp(t)
	var builtin *flow
	for _, f := range a.allFlows() {
		if f.Builtin {
			f := f
			builtin = &f
			break
		}
	}
	if builtin == nil {
		t.Fatal("没有内置预设")
	}
	name := builtin.Name + "：" + flowSummary(*builtin)
	info, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("预设「%s」在无障碍树里不是按钮: %+v", builtin.Name, tt.AccessAll())
	}
	if !info.Focusable {
		t.Fatalf("预设「%s」是按钮但不可聚焦,键盘仍然进不去", builtin.Name)
	}
}

// 删用户流程要两步:第一下只挂确认,第二下才真删。
func TestFlowDeleteNeedsASecondClick(t *testing.T) {
	a, tt := flowDialogApp(t)
	a.steps = stepsFromIDs("case.lower")
	if !a.saveFlow("我的流程") {
		t.Fatal("前提不成立:流程没存进内存")
	}
	tt.Frame()

	if err := tt.Click("删除"); err != nil {
		t.Fatalf("点不到「删除」: %v", err)
	}
	tt.Frame()
	if a.confirmDeleteFlow != "我的流程" {
		t.Fatalf("第一下没有挂确认态,confirmDeleteFlow=%q", a.confirmDeleteFlow)
	}
	if len(a.settings.Flows) != 1 {
		t.Fatalf("第一下就把流程删了: %d 条", len(a.settings.Flows))
	}

	if err := tt.Click("确认删除?"); err != nil {
		t.Fatalf("点不到「确认删除?」: %v", err)
	}
	tt.Frame()
	if len(a.settings.Flows) != 0 {
		t.Fatalf("确认之后流程还在: %+v", a.settings.Flows)
	}
	if a.confirmDeleteFlow != "" {
		t.Fatalf("删完没有清掉确认态: %q", a.confirmDeleteFlow)
	}
}

// 用户流程不能占用内置预设的名字:列表里会出现两条一模一样、删得掉和
// 删不掉各一条,而用户没有任何办法分辨。
func TestSaveFlowRejectsBuiltinName(t *testing.T) {
	a := flowApp(t)
	if a.saveFlow(intents[0].label) {
		t.Fatal("用内置预设的名字存流程居然成功了")
	}
	if len(a.settings.Flows) != 0 {
		t.Fatalf("被拒绝的流程仍写进了内存: %+v", a.settings.Flows)
	}
	if !strings.Contains(a.status, "内置预设") {
		t.Fatalf("拒绝时没有说清原因,status=%q", a.status)
	}
}
