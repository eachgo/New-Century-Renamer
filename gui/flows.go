package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 流程(flow)= 一串排好的步骤,能存下来、能再套上去。
//
// 为什么要有这个:新手引导原来只在"任务步骤为空"时出现——四张意图卡
// 摆在空的中栏里。可用户排到一半想换个做法时,那四张卡已经不在屏幕上了,
// 左栏三十二条规则又答不上"我想做的是歌手-歌名"这种问题。于是流程把
// 意图卡从"空态的一部分"变成"随时能打开的入口":同一份预设,既能当
// 第一次的起点,也能当第五次的中途换道。
//
// 存的是参数而不是 spec 字符串:spec 是给 core 引擎的,读回来只能得到
// 一条规则,丢掉"这一步叫什么、属于哪个分组、界面怎么展开"。按 opID +
// 参数字典存,重建时先 stepFrom(opID) 拿到带默认值的完整步骤,再逐个
// 覆写用户改过的字段——这样以后给某个 opDef 加参数,老流程仍然能打开。
type flow struct {
	Name string `json:"name"`
	// Steps 按执行顺序;每项是 opID + 该步骤被改过的参数。
	Steps []flowStep `json:"steps"`
	// Builtin 标记内置预设(不可删、不可改名)。内置的不写进设置文件,
	// 每次从 intents 现算,这样升级后预设跟着更新,不会留一份旧快照。
	Builtin bool `json:"-"`
}

type flowStep struct {
	ID   string            `json:"id"`
	Args map[string]string `json:"args,omitempty"`
}

// flowFromRules 把当前步骤列表抓成一条流程。参数只存"和默认值不同"的,
// 让存下来的东西尽量小、也尽量能读。
func flowFromRules(name string, rules []guiRule) flow {
	f := flow{Name: name}
	for i := range rules {
		r := &rules[i]
		fs := flowStep{ID: r.opID, Args: map[string]string{}}
		if d, ok := opByID(r.opID); ok {
			def := d.make()
			putIfDiff(fs.Args, "oldStr", r.oldStr, def.oldStr)
			putIfDiff(fs.Args, "newStr", r.newStr, def.newStr)
			putIfDiff(fs.Args, "tpl", r.tpl, def.tpl)
			putIfDiff(fs.Args, "caseMode", r.caseMode, def.caseMode)
			putIfDiff(fs.Args, "text", r.text, def.text)
			putIfDiff(fs.Args, "newExt", r.newExt, def.newExt)
			putIfDiff(fs.Args, "numBase", r.numBase, def.numBase)
			putIfDiff(fs.Args, "numCase", r.numCase, def.numCase)
			putIfDiff(fs.Args, "numGroup", r.numGroup, def.numGroup)
			putIfDiff(fs.Args, "numTpl", r.numTpl, def.numTpl)
			putIfDiff(fs.Args, "nfoFile", r.nfoFile, def.nfoFile)
			putIfDiff(fs.Args, "insMode", r.insMode, def.insMode)
			putIfDiff(fs.Args, "pattern", r.pattern, def.pattern)
			putIfDiff(fs.Args, "scopeSel", r.scopeSel, def.scopeSel)
			putIfDiff(fs.Args, "ccSel", r.ccSel, def.ccSel)
			putIfNum(fs.Args, "pos", r.pos, def.pos)
			putIfNum(fs.Args, "count", r.count, def.count)
			putIfNum(fs.Args, "maxLen", r.maxLen, def.maxLen)
			putIfNum(fs.Args, "seqStart", r.seqStart, def.seqStart)
			putIfNum(fs.Args, "seqWidth", r.seqWidth, def.seqWidth)
			putIfNum(fs.Args, "seqStep", r.seqStep, def.seqStep)
			if r.regex != def.regex {
				fs.Args["regex"] = fmt.Sprint(r.regex)
			}
			if r.invert != def.invert {
				fs.Args["invert"] = fmt.Sprint(r.invert)
			}
			if r.oldTouched != def.oldTouched {
				fs.Args["oldTouched"] = fmt.Sprint(r.oldTouched)
			}
		}
		if len(fs.Args) == 0 {
			fs.Args = nil
		}
		f.Steps = append(f.Steps, fs)
	}
	return f
}

func putIfDiff(m map[string]string, key, got, def string) {
	if got != def {
		m[key] = got
	}
}

func putIfNum(m map[string]string, key string, got, def float64) {
	if got != def {
		m[key] = fmt.Sprint(got)
	}
}

// rules 把流程还原成步骤列表。找不到的 opID 直接跳过而不是报错:流程是
// 用户存下来的,程序升级后某个条目改名不该让整条流程作废。
func (f flow) rules() []guiRule {
	out := make([]guiRule, 0, len(f.Steps))
	for _, fs := range f.Steps {
		r, ok := stepFrom(fs.ID)
		if !ok {
			continue
		}
		for k, v := range fs.Args {
			r.setArg(k, v)
		}
		out = append(out, r)
	}
	return out
}

// setArg 按名字写一个参数。用字典而不是给每个字段写一遍 switch:新增
// 参数时只要在 flowFromRules 里加一行,这里不用动。
func (r *guiRule) setArg(k, v string) {
	num := func() float64 {
		var f float64
		fmt.Sscan(v, &f)
		return f
	}
	boolean := func() bool { return v == "true" }
	switch k {
	case "oldStr":
		r.oldStr = v
	case "newStr":
		r.newStr = v
	case "tpl":
		r.tpl = v
	case "caseMode":
		r.caseMode = v
	case "text":
		r.text = v
	case "newExt":
		r.newExt = v
	case "numBase":
		r.numBase = v
	case "numCase":
		r.numCase = v
	case "numGroup":
		r.numGroup = v
	case "numTpl":
		r.numTpl = v
	case "nfoFile":
		r.nfoFile = v
	case "insMode":
		r.insMode = v
	case "pattern":
		r.pattern = v
	case "scopeSel":
		r.scopeSel = v
	case "ccSel":
		r.ccSel = v
	case "pos":
		r.pos = num()
	case "count":
		r.count = num()
	case "maxLen":
		r.maxLen = num()
	case "seqStart":
		r.seqStart = num()
	case "seqWidth":
		r.seqWidth = num()
	case "seqStep":
		r.seqStep = num()
	case "regex":
		r.regex = boolean()
	case "invert":
		r.invert = boolean()
	case "oldTouched":
		r.oldTouched = boolean()
	}
}

// builtinFlows 把内置意图转成流程。它们不进设置文件,每次现算。
func builtinFlows() []flow {
	out := make([]flow, 0, len(intents))
	for _, in := range intents {
		f := flowFromRules(in.label, in.build())
		f.Builtin = true
		out = append(out, f)
	}
	return out
}

// allFlows 是"内置预设 + 用户存的",用户的在前(自己存的更常用)。
func (a *app) allFlows() []flow {
	out := make([]flow, 0, len(a.settings.Flows)+len(intents))
	out = append(out, a.settings.Flows...)
	out = append(out, builtinFlows()...)
	return out
}

// saveFlow 把当前步骤存成一条命名流程。同名的直接覆盖——用户点了
// "保存",期望的是"这个位置就是我现在这样",不是攒出十个同名条目。
//
// 内置预设的名字不许占用:预设每次从 intents 现算,用户流程却存在
// 设置文件里。同名之后列表上会出现两条一模一样的「歌手 - 歌名」,
// 一条删不掉、一条删得掉,而用户没有任何办法分辨。宁可当场拒绝。
//
// 只改内存,不写盘:调用方负责落盘并在失败时回滚(见 flowDialog)。
func (a *app) saveFlow(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || len(a.steps) == 0 {
		return false
	}
	if a.isBuiltinFlowName(name) {
		a.status = fmt.Sprintf("「%s」是内置预设的名字，换一个名字再存", name)
		return false
	}
	f := flowFromRules(name, a.steps)
	for i := range a.settings.Flows {
		if a.settings.Flows[i].Name == name {
			a.settings.Flows[i] = f
			return true
		}
	}
	a.settings.Flows = append(a.settings.Flows, f)
	return true
}

// isBuiltinFlowName reports whether name is one of the presets that are
// rebuilt from intents on every launch.
func (a *app) isBuiltinFlowName(name string) bool {
	for _, in := range intents {
		if in.label == name {
			return true
		}
	}
	return false
}

// deleteFlow 删一条用户流程。内置的不在这里(它们不在 settings 里)。
func (a *app) deleteFlow(name string) {
	out := a.settings.Flows[:0]
	for _, f := range a.settings.Flows {
		if f.Name != name {
			out = append(out, f)
		}
	}
	a.settings.Flows = out
}

// applyFlow 把流程的步骤接到现有列表后面(替换还是追加由 replace 决定)。
func (a *app) applyFlow(f flow, replace bool) {
	steps := f.rules()
	if len(steps) == 0 {
		return
	}
	// 替换会一次性扔掉用户排好的每一步。这是全应用唯一"一次点击毁掉
	// 已完成工作"的入口,而它原来没有任何确认、也没有恢复通道。
	// 两步:第一次点击只把流程挂起、弹确认;确认之后才真替换,并把
	// 旧步骤存进 recoveredSteps 供撤回。
	if replace && len(a.steps) > 0 && !a.confirmFlow {
		a.pendingFlow = f
		a.confirmFlow = true
		a.confirmAt = time.Now()
		go func(at time.Time) {
			time.Sleep(3*time.Second + 100*time.Millisecond)
			// 只排重画:是否过期由这一帧的 confirmStale 在 UI 线程上判断,
			// 后台读 a.confirmAt 就是一条 DATA RACE。
			a.update()
		}(a.confirmAt)
		a.update()
		return
	}
	a.confirmFlow = false
	for i := range steps {
		a.stepUID++
		steps[i].opUID = a.stepUID
	}
	if replace {
		if len(a.steps) > 0 {
			a.recoveredSteps = append([]guiRule(nil), a.steps...)
			a.recoveredAt = time.Now()
			a.status = fmt.Sprintf("已替换原来的 %d 步，可以撤回", len(a.recoveredSteps))
		}
		a.steps = steps
		a.stepSel = 0
	} else {
		a.stepSel = len(a.steps)
		a.steps = append(a.steps, steps...)
	}
	// 步骤整批换掉了,旧的多选集合指向的 uid 已经不存在。留着它会让
	// "已选 3 步"一直挂着,而列表里一条勾都没有。
	a.chosen.Clear()
	a.stepScrollTo = a.stepSel
	a.revealLeft = 8
	a.flowOpen = false
	a.update()
}

// undoFlowReplace 把被流程套用替换掉的旧步骤整批放回来。
func (a *app) undoFlowReplace() {
	if len(a.recoveredSteps) == 0 {
		return
	}
	a.steps = append([]guiRule(nil), a.recoveredSteps...)
	a.stepSel = 0
	a.chosen.Clear()
	a.stepScrollTo = 0
	a.status = fmt.Sprintf("已放回原来的 %d 步", len(a.recoveredSteps))
	a.recoveredSteps = nil
	a.recoveredAt = time.Time{}
	a.update()
}

// armDeleteFlow 是自定义流程删除的两步确认。
//
// 单步删除有撤回栈,流程删除却没有:一条用户存了半天的流程,点错一下
// 就没了,而对话框里那颗「删除」和旁边的卡片只隔 8 DIP。和清空列表
// 同一条纪律——会真的丢东西的动作,先挂确认态。
func (a *app) armDeleteFlow(name string) {
	a.confirmDeleteFlow = name
	a.confirmAt = time.Now()
	go func() {
		time.Sleep(3*time.Second + 100*time.Millisecond)
		// 只排重画:过期与否由那一帧的 confirmStale 在 UI 线程上判断。
		a.update()
	}()
}

// flowReplaceExpired 表示"已替换"那条撤回条该收起了(和删单步同一个时限)。
func (a *app) flowReplaceExpired() bool {
	return !a.recoveredAt.IsZero() && time.Since(a.recoveredAt) > undoDeleteWindow
}

// flowDialog 是流程入口:随时能打开,列出用户存的与内置的预设。
//
// 它取代了原来只在空态出现的四张卡。卡片仍然在(空态时它们是最好的
// 起点),但"想换个做法"这件事不再依赖"列表恰好是空的"这个前提。
func (a *app) flowDialog(c *ui.Context) {
	t := c.Theme()

	ui.Modal(c, &a.flowOpen, func() {
		w, h := c.Size()
		dw := float32(620)
		if w-48 < dw {
			dw = w - 48
		}
		dh := h - 48

		dialogPanel(c, dw, dh).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "流程").Bold().FontSize(18)
				ui.Spacer(c)
				if softButton(c, "关闭", true).Radius(6).Clicked() {
					a.flowOpen = false
				}
			})
			prose(c, "一串排好的步骤。套上去之后每一步都还能改——它是起点，不是模式。")
			// 二次确认:套用会替换现有步骤时,先在这里把后果说清楚。
			if a.confirmFlow {
				if a.confirmStale() {
					a.dropConfirm()
				} else {
					ui.Column(c).FillWidth().Gap(6).Padding(10, 12).Radius(10).
						Background(t.Danger.Alpha(0.10)).Border(1, t.Danger.Alpha(0.45)).Children(func() {
						ui.Text(c, fmt.Sprintf("将用「%s」替换现有的 %d 步", a.pendingFlow.Name, len(a.steps))).
							FontSize(12).Bold().TextColor(t.Danger).SingleLine().Ellipsis("…")
						prose(c, "被替换的步骤会留一条撤回入口，几秒内可以整批放回来。")
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ok := ui.ButtonBase(c).Radius(6).Padding(8, 12).
								Background(t.Danger).TextColor(ui.RGB(255, 255, 255))
							ok.Children(func() { ui.Text(c, "替换").SingleLine() })
							if ok.Clicked() {
								f := a.pendingFlow
								a.dropConfirm()
								a.applyFlow(f, true)
							}
							if softButton(c, "取消", true).Radius(6).Clicked() {
								a.dropConfirm()
							}
						})
					})
				}
			}
			// 流程多起来(内置预设 + 用户存的)会超出一屏,滚动条常显,
			// 否则"还有别的流程"这件事没有任何提示。
			ui.Scroll(c).Grow(1).TrackScroll(&a.flowScroll).KeepScrollbars(true).Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					// 当前步骤能存成流程:这才是"用户可保存"的部分。
					if len(a.steps) > 0 {
						ui.Column(c).FillWidth().Gap(6).Padding(10, 12).Radius(10).
							Background(t.Accent.Alpha(0.08)).Children(func() {
							ui.Text(c, "把现在的步骤存成流程").FontSize(12).Bold().TextColor(t.Accent)
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.TextInput(c, &a.flowName).Placeholder("给这条流程起个名字").
									Grow(1).Radius(6).Label("流程名称")
								if softButton(c, "保存", strings.TrimSpace(a.flowName) != "").Clicked() {
									// 先记住旧列表:写盘失败时必须把内存改回去,
									// 否则界面显示"已保存"、磁盘上却没有,下次
									// 启动这条流程就凭空消失。
									prev := append([]flow(nil), a.settings.Flows...)
									if a.saveFlow(a.flowName) {
										if err := SaveSettings(a.settings); err != nil {
											a.settings.Flows = prev
											a.status = "流程没能存下来：" + err.Error()
										} else {
											a.flowName = ""
											a.status = "流程已保存"
										}
									}
								}
							})
						})
					}
					rows := a.allFlows()
					if len(rows) == 0 {
						prose(c, "还没有流程。排好步骤之后，上面那个框可以把它存下来。")
						return
					}
					// 删除确认挂太久就当用户改主意了。
					if a.confirmDeleteFlow != "" && a.confirmStale() {
						a.confirmDeleteFlow = ""
					}
					for _, f := range rows {
						// 和空态那四张预设卡同一个处方:抬高一层的底、不带
						// 按钮式描边,读成"一块瓦片"而不是"一颗大按钮"。
						// 弹窗里的底就是 Surface,所以这里比底再亮一档
						// (cardBgFor)——卡片不能和它坐的底同色。
						ground := a.currentTheme().cardBgFor(a.isDark())
						row := ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center)
						row.Children(func() {
							// 主卡片是**一颗**按钮,删除是它旁边的一颗独立按钮。
							//
							// 以前整张卡是 Column,里面再放一个 dangerButton:外层
							// 不可聚焦、不可回车,真机 UIA 树里四张预设全是静态
							// 「文本」,键盘用户按 Tab 根本进不去;而把按钮套按钮
							// 又会让外层被判成叶子 RoleButton,读屏只剩一个名字。
							card := ui.ButtonBase(c).Grow(1).Gap(4).Padding(8, 12).Radius(10).
								Background(ground).Border(1, cardBorder(t))
							if card.Hovered() {
								card = card.Border(1, cardBorderHover(t))
							}
							// 卡片里有两段文字,默认可访问名只取第一段;把两段
							// 一起写进 Label,读屏念的是"歌手 - 歌名：查找替换 → …"。
							card.Label(f.Name + "：" + flowSummary(f))
							card.Children(func() {
								ui.Text(c, f.Name).FontSize(14).TextColor(t.Text).FillWidth().
									SingleLine().Ellipsis("…")
								ui.Text(c, flowSummary(f)).FontSize(12).TextColor(t.TextMuted).
									FillWidth().SingleLine().Ellipsis("…")
							})
							if card.Clicked() {
								a.applyFlow(f, true)
							}
							// 导出成 CLI 预设:同一串步骤在 GUI 里排好、在命令行里重跑。
							// 内置预设也允许导出——用户想把它当模板改一改是常事。
							if softButton(c, "导出", true).Radius(6).Shrink(0).
								Tooltip("导出成 CLI 预设 JSON，ncreamer -p 可直接用").Clicked() {
								a.startExportFlow(f.Name)
							}
							// 删除是卡片的兄弟,不是子节点。预设没有删除按钮
							// (删了下次还会回来,所以根本不该有这条路)。
							if f.Builtin {
								ui.Text(c, "预设").FontSize(12).TextColor(t.TextMuted).Shrink(0)
							} else if a.confirmDeleteFlow == f.Name && !a.confirmStale() {
								confirm := ui.ButtonBase(c).Radius(6).Padding(8, 12).Shrink(0).
									Background(t.Danger).TextColor(ui.RGB(255, 255, 255))
								confirm.Label("确认删除流程 " + f.Name)
								confirm.Children(func() { ui.Text(c, "确认删除?").SingleLine() })
								if confirm.Clicked() {
									prev := append([]flow(nil), a.settings.Flows...)
									a.confirmDeleteFlow = ""
									a.deleteFlow(f.Name)
									if err := SaveSettings(a.settings); err != nil {
										a.settings.Flows = prev
										a.status = "流程没能删掉：" + err.Error()
									} else {
										a.status = "已删除流程「" + f.Name + "」"
									}
								}
							} else if dangerButton(c, "删除", true).Radius(6).Shrink(0).Clicked() {
								a.armDeleteFlow(f.Name)
							}
						})
					}
				})
			})
			prose(c, "点一条就套用，会替换当前步骤；想保留现在这版，先存成流程。")
		})
	})
}

// flowSummary 是流程的一行摘要:步骤名按顺序连起来,太长就截断。
func flowSummary(f flow) string {
	names := make([]string, 0, len(f.Steps))
	for _, s := range f.Steps {
		if d, ok := opByID(s.ID); ok {
			names = append(names, d.label)
		}
	}
	if len(names) == 0 {
		return "（空流程）"
	}
	return strings.Join(names, " → ")
}

// flowPresetRules 把一条流程渲染成 CLI 规则 spec 列表。
//
// 这是 GUI 与 CLI 之间唯一的约定:CLI 的 -p 只认 {"rules": [...]}。
// 不导 "opID + 参数字典" 那套(设置文件里的格式),因为它只有本程序
// 能读;规则 spec 是两边共用的一份语言,导出之后 `ncreamer -p` 立刻能用。
func flowPresetRules(f flow) []string {
	out := make([]string, 0, len(f.Steps))
	for _, r := range f.rules() {
		if s := r.fullSpec(); strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// flowPresetJSON 是 -p 认的形状。单独定义成结构体而不是 map,是为了
// 导出时的键顺序稳定(用户会把它放进 git)。
type flowPresetJSON struct {
	Rules []string `json:"rules"`
}

// startExportFlow 把一条流程导出成 CLI 预设文件。
func (a *app) startExportFlow(name string) {
	if a.busy {
		return
	}
	var target *flow
	for _, f := range a.allFlows() {
		if f.Name == name {
			ff := f
			target = &ff
			break
		}
	}
	if target == nil {
		a.status = "找不到流程「" + name + "」"
		return
	}
	rules := flowPresetRules(*target)
	if len(rules) == 0 {
		a.status = "这条流程没有可导出的步骤"
		return
	}
	a.busy = true
	a.update()
	go func() {
		out, err := a.saveDialog(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       "导出为 CLI 预设",
			DefaultPath: presetFileName(name),
		})
		a.onUI(func() { a.finishExportFlow(out, err, rules) })
	}()
}

// presetFileName 把流程名变成安全的文件名:预设是给命令行用的,
// 名字里带 / 或 : 会让它落在意料之外的目录里。
func presetFileName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' ||
			r == '"' || r == '<' || r == '>' || r == '|' || r < 0x20:
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" {
		s = "preset"
	}
	return s + ".json"
}

func (a *app) finishExportFlow(out string, err error, rules []string) {
	a.busy = false
	if err != nil {
		a.status = "导出预设失败：" + err.Error()
		a.update()
		return
	}
	if out == "" {
		a.update()
		return
	}
	b, mErr := json.MarshalIndent(flowPresetJSON{Rules: rules}, "", "  ")
	if mErr != nil {
		a.status = "导出预设失败：" + mErr.Error()
		a.update()
		return
	}
	if err := os.WriteFile(out, append(b, '\n'), 0o644); err != nil {
		a.status = "导出预设失败：" + err.Error()
		a.update()
		return
	}
	a.status = fmt.Sprintf("已导出预设 %s（ncreamer -p 可直接用）", out)
	a.update()
}
