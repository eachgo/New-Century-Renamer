package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ncreamer/core"
)

// openHelp 每次从顶部开始,并且流程图重新收起:点 ? 的人是来对变量和快捷键
// 的,不该因为上次展开过就被一张大图顶到下面去。
func (a *app) openHelp() {
	a.helpScroll.Y = 0
	a.helpShowFlows = false
	a.helpOpen = true
}

// openFlows 打开流程弹窗。每次从顶部开始,并清掉上次没存下来的名字。
func (a *app) openFlows() {
	a.flowScroll.Y = 0
	a.flowName = ""
	a.flowOpen = true
}

// openSettings starts editing on a copy of the current settings. Every widget
// in the dialog writes to the draft, so「取消」/Esc just drop it — the table
// no longer has two behaviours where some fields revert and some don't.
// Theme mode and seed read through liveSettings() so changing them still
// previews live while the dialog is open.
func (a *app) openSettings() {
	a.settingsDraft = a.settings
	a.saveErr = ""
	a.pickOpen = false
	a.syncSeedUI()
	a.settingsOpen = true
}

// closeSettings ends the dialog. commit=true adopts the draft (only after a
// successful save); false throws it away, leaving a.settings untouched.
func (a *app) closeSettings(commit bool) {
	if commit {
		a.settings = a.settingsDraft
		a.ApplySettings()
	} else {
		a.settingsDraft = a.settings
	}
	a.syncSeedUI()
	a.pickOpen = false
	a.settingsOpen = false
}

// commitSettings 是「保存」按钮背后的全部动作。
//
// 从视图构建里抽出来,是因为这里有一条"留空必须回填"的规则,而视图
// 函数没法被测试调用——规则留在闭包里就只能靠人眼守。
func (a *app) commitSettings() {
	a.commitAITimeout()
	a.commitAIConcurrency()
	a.commitAIPrompt()
	// 占位符与变更摘要都说"留空用默认",那就必须真的回填默认。
	// 留空保存会让 a.settings.Journal == "",ApplyPlanReport 于是跳过
	// 写日志,而底栏仍会说"可用撤销上次退回"——承诺一条不存在的退路。
	if strings.TrimSpace(a.settingsDraft.Journal) == "" {
		a.settingsDraft.Journal = defaultJournalPath()
	}
	if a.seedFollow {
		a.settingsDraft.Theme.Seed = ""
	} else {
		a.settingsDraft.Theme.Seed = colorHex(a.seedPick)
	}
	if err := SaveSettings(a.settingsDraft); err != nil {
		// 让弹窗开着:错误要出现在用户正看着的地方,而不是被遮住的窗口后面
		a.saveErr = "保存失败：" + err.Error()
		return
	}
	a.status = "设置已保存（" + settingsPath() + ")"
	a.saveErr = ""
	a.closeSettings(true)
}

// settingsDialog is the settings modal: AI endpoint, journal file, theme,
// and import/export of the whole settings as JSON — extensible from here.
//
// Layout follows the four principles (写给大家看的设计书): related fields
// grouped into tinted cards (亲密性), every row the same label-left form on
// one axis (对齐/重复), one primary action right-aligned (对比). Rows are
// compact so the dialog rarely needs to scroll; it still fits the window
// and scrolls what overflows.
// settingsLabelW 是设置面板里标签列的宽度。
//
// 最长的标签「默认提示词」在 12px 下只有 60 DIP,留 16 DIP 给行内边距就是
// 76;取 84 是给将来更长的标签留一点余地。原来是 120——比最长标签还宽一倍,
// 那 36 DIP 是从控件身上白拿走的,而这个面板里控件越宽越好用(接口地址、
// 日志路径都很长,窄一格就只剩开头几个字符)。
const settingsLabelW = float32(84)

func (a *app) settingsDialog(c *ui.Context) {
	t := c.Theme()
	dt := a.currentTheme()
	cardBg := dt.cardBgFor(a.isDark())
	labelW := settingsLabelW

	ui.Modal(c, &a.settingsOpen, func() {
		w, h := c.Size()
		// 宽窗口用两栏:AI 接口那张卡一个人就有 400 多高,单栏排下来
		// 1280×720 下「主题」「设置文件」必然在视口之外——不是"滚一下
		// 就能看到"的问题,是用户以为这些功能不存在。两栏把总高从
		// 890 压到 500 左右,默认窗口下不用滚。窄窗口退回单栏滚动。
		wide := w >= 980
		dw := float32(520)
		if wide {
			dw = 880
		}
		if w-48 < dw {
			dw = w - 48
		}
		dh := h - 48

		// row is the repeated unit: fixed-width label, control fills.
		// StartAlign keeps the label at the top when the control is multi-line
		// (e.g. the prompt TextArea) instead of floating it to the middle.
		row := func(label string, ctl func()) {
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				// FontSize(12) 必须显式写:默认是 14px,「默认提示词」在
				// 14px 下量出来 70 DIP,而标签列只剩 84-16=68,于是它折成
				// 两行、「词」孤零零挂在第二行。12px 下同一串只有 60。
				ui.Text(c, label).FontSize(12).Width(labelW).Padding(0, 8)
				ctl()
			})
		}
		card := func(title string, fields func()) {
			ui.Column(c).Fill().Gap(8).Padding(12, 12).Radius(10).
				Background(cardBg).Children(func() {
				ui.Text(c, title).FontSize(12).Bold().TextColor(t.TextMuted)
				fields()
			})
		}

		dialogPanel(c, dw, dh).Children(func() {
			ui.Text(c, "设置").Bold().FontSize(18)

			// 表单在宽裕的窗口里贴着内容(不留被拉伸的空白),在矮窗口里滚动,
			// 按钮始终可见。这里必须用 Grow(1) 而不是写死 dh-190:硬编码在
			// 1280×720 下会把「主题」「设置文件」两张卡整个裁掉,而且裁得
			// 一点痕迹都没有——用户以为功能不存在。
			// 记下滚动视口的位置:淡出遮罩要盖在它底边上,测试也要能量。
			// Handle.Bounds 只在两帧之间可查(要有 *Context),所以存在这里。
			a.setBodyRect = a.setBody.Bounds(c)
			ui.Scroll(c).Grow(1).TrackScroll(&a.setScroll).Bind(&a.setBody).Children(func() {
				ui.Column(c).Gap(12).Padding(2, 4).Children(func() {
					if wide {
						ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
							ui.Column(c).Grow(1).FillHeight().Gap(12).Children(func() {
								card("AI 接口（OpenAI 兼容）", func() {
									row("接口地址", func() {
										ui.TextInput(c, &a.settingsDraft.AI.Base).Placeholder(core.DefaultAIBase + "（留空用这个）").Fill().
											Label("接口地址")
									})
									row("模型", func() {
										ui.TextInput(c, &a.settingsDraft.AI.Model).Placeholder(core.DefaultAIModel + "（留空用这个）").Fill().
											Label("模型")
									})
									row("API Key", func() {
										ui.Row(c).Gap(8).Children(func() {
											// 掩码默认开着:设置面板经常被人从背后看到,而 key 是这里唯一
											// 不能给旁人看的东西。要看原文得主动点「显示」。
											// 占位符只说"还有哪条路":整句 "sk-…（留空用环境变量
											// NCREAMER_AI_KEY）" 在半栏宽度里被截成 "…NCREAME",用户
											// 永远看不到完整的变量名,等于没写。
											in := ui.TextInput(c, &a.settingsDraft.AI.Key).
												Placeholder("或环境变量 NCREAMER_AI_KEY").Grow(1).Label("API Key")
											if !a.keyShown {
												in.Password()
											}
											label := "显示"
											if a.keyShown {
												label = "隐藏"
											}
											if softButton(c, label, true).Radius(6).Tooltip("切换 API Key 的显示").Clicked() {
												a.keyShown = !a.keyShown
											}
										})
									})
									row("等待秒数", func() {
										ui.Row(c).Gap(10).Children(func() {
											intField(c, "等待秒数", &a.aiTimeoutText, 10, 3600, core.DefaultAITimeoutSeconds, 150)
											// 范围必须和 intField 的边界、commit 时的夹紧同源:
											// 只写"留空用默认"时,填 5 既不报错也不走默认,
											// 悄悄存进一个 UI 从未承诺过的秒数。
											proseIn(c, fmt.Sprintf("秒，10–3600；留空用默认 %d", core.DefaultAITimeoutSeconds), t.TextMuted).Grow(1)
										})
									})
									row("并发路数", func() {
										ui.Row(c).Gap(10).Children(func() {
											intField(c, "并发路数", &a.aiConcurrencyText, 1, 32, core.DefaultAIConcurrency, 150)
											proseIn(c, fmt.Sprintf("路，1–32；留空用默认 %d；云端 API 常限流，填 1 稳妥", core.DefaultAIConcurrency), t.TextMuted).Grow(1)
										})
									})
									row("默认提示词", func() {
										ui.Column(c).Gap(4).Fill().Children(func() {
											ui.TextArea(c, &a.aiPromptText).Lines(2, 4).Fill().
												Placeholder("留空用内置默认：根据文件内容起一个简短的名字").
												Label("默认提示词")
											prose(c, "新建「AI 按内容命名」步骤时用它；只写要求，不必重复\"只输出文件名\"这类约束（程序会自动带上）。")
										})
									})
									row("图片输入", func() {
										ui.Column(c).Gap(4).Fill().Children(func() {
											ui.Checkbox(c, &a.settingsDraft.AI.Vision, "把图片本身发给模型（视觉）")
											prose(c, "仅在使用支持视觉的模型时开启：纯文本模型收到图片会返回 400。图片会等比缩到长边 1024 像素，解不开的图自动退回纯文字。")
										})
									})
								})
							})
							ui.Column(c).Grow(1).FillHeight().Gap(12).Children(func() {
								card("文件", func() {
									row("操作日志", func() {
										// 完整路径通常比这一行宽,输入框里只看得到开头;
										// Tooltip 给出完整值,不必把光标拖到末尾去读。
										ui.TextInput(c, &a.settingsDraft.Journal).Placeholder(defaultJournalPath()).Fill().
											Label("操作日志路径").Tooltip(defaultJournalPath())
									})
								})
								card("主题", func() {
									row("外观模式", func() {
										ui.Select(c, &a.settingsDraft.Theme.Mode, []string{"跟随系统", "浅色", "深色"}).Width(160).
											Label("外观模式")
									})
									row("主色来源", func() {
										ui.Row(c).Gap(8).Children(func() {
											ui.Switch(c, &a.seedFollow).Label("跟随系统强调色")
											ui.Text(c, "跟随系统强调色").TextColor(t.TextMuted)
										})
									})
									row("主色", func() {
										// 平时只显示当前色块 + 更改按钮(主色不是高频操作,
										// 展开的色彩面板会把整个对话框挤满)
										ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
											sw := ui.Box(c).Size(22, 22).Radius(6).Background(a.seedPick)
											sw.Border(1, neutralStroke(t))
											ui.Text(c, colorHex(a.seedPick)).FontSize(12).TextColor(t.TextMuted)
											label := "更改…"
											if a.pickOpen {
												label = "收起"
											}
											if softButton(c, label, !a.seedFollow).Clicked() {
												a.pickOpen = !a.pickOpen
											}
										})
									})
									if a.pickOpen && !a.seedFollow {
										ui.Row(c).Children(func() {
											ui.ColorPicker(c, &a.seedPick).Label("主色")
										})
									}
									row("配色预览", func() {
										// 由主色自动生成的三栏"海拔"色板:不是纯灰,都带一点
										// 主色倾向;亮/暗两套各有自己的三阶层次。
										pt := themeFor(a.seedPick).panes(a.isDark())
										swatch := func(name string, col ui.Color) {
											ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
												b := ui.Box(c).Size(16, 16).Radius(6).Background(col)
												b.Border(1, neutralStroke(t))
												ui.Text(c, name).FontSize(12).TextColor(t.TextMuted)
											})
										}
										ui.Row(c).Gap(12).Wrap().Children(func() {
											swatch("左栏", pt.left)
											swatch("中栏", pt.mid)
											swatch("右栏", pt.right)
											swatch("卡片", pt.card)
										})
									})
								})
								card("设置文件", func() {
									prose(c, "设置保存在 "+settingsPath()+"，可导出后在其他机器导入。")
									ui.Row(c).Gap(8).Children(func() {
										if softButton(c, "导出设置…", true).Radius(6).Clicked() {
											a.startExportSettings()
										}
										if softButton(c, "导入设置…", true).Radius(6).Clicked() {
											a.startImportSettings()
										}
									})
								})
							})
						})
					} else {
						card("AI 接口（OpenAI 兼容）", func() {
							row("接口地址", func() {
								// Label 是给读屏与表单导航用的:窄屏分支以前漏了,
								// 于是同一个输入框在宽屏有名字、窄屏只剩占位符。
								ui.TextInput(c, &a.settingsDraft.AI.Base).Placeholder(core.DefaultAIBase + "（留空用这个）").Fill().
									Label("接口地址")
							})
							row("模型", func() {
								ui.TextInput(c, &a.settingsDraft.AI.Model).Placeholder(core.DefaultAIModel + "（留空用这个）").Fill().
									Label("模型")
							})
							row("API Key", func() {
								ui.Row(c).Gap(8).Children(func() {
									// 掩码默认开着:设置面板经常被人从背后看到,而 key 是这里唯一
									// 不能给旁人看的东西。要看原文得主动点「显示」。
									in := ui.TextInput(c, &a.settingsDraft.AI.Key).
										Placeholder("或环境变量 NCREAMER_AI_KEY").Grow(1).Label("API Key")
									if !a.keyShown {
										in.Password()
									}
									label := "显示"
									if a.keyShown {
										label = "隐藏"
									}
									if softButton(c, label, true).Radius(6).Tooltip("切换 API Key 的显示").Clicked() {
										a.keyShown = !a.keyShown
									}
								})
							})
							row("等待秒数", func() {
								ui.Row(c).Gap(10).Children(func() {
									intField(c, "等待秒数", &a.aiTimeoutText, 10, 3600, core.DefaultAITimeoutSeconds, 150)
									proseIn(c, fmt.Sprintf("秒，10–3600；留空用默认 %d", core.DefaultAITimeoutSeconds), t.TextMuted).Grow(1)
								})
							})
							row("并发路数", func() {
								ui.Row(c).Gap(10).Children(func() {
									intField(c, "并发路数", &a.aiConcurrencyText, 1, 32, core.DefaultAIConcurrency, 150)
									proseIn(c, fmt.Sprintf("路，1–32；留空用默认 %d；云端 API 常限流，填 1 稳妥", core.DefaultAIConcurrency), t.TextMuted).Grow(1)
								})
							})
							row("默认提示词", func() {
								ui.Column(c).Gap(4).Fill().Children(func() {
									ui.TextArea(c, &a.aiPromptText).Lines(2, 4).Fill().
										Placeholder("留空用内置默认：根据文件内容起一个简短的名字").
										Label("默认提示词")
									prose(c, "新建「AI 按内容命名」步骤时用它；只写要求，不必重复\"只输出文件名\"这类约束（程序会自动带上）。")
								})
							})
							row("图片输入", func() {
								ui.Column(c).Gap(4).Fill().Children(func() {
									ui.Checkbox(c, &a.settingsDraft.AI.Vision, "把图片本身发给模型（视觉）")
									prose(c, "仅在使用支持视觉的模型时开启：纯文本模型收到图片会返回 400。图片会等比缩到长边 1024 像素，解不开的图自动退回纯文字。")
								})
							})
						})
						card("文件", func() {
							row("操作日志", func() {
								ui.TextInput(c, &a.settingsDraft.Journal).Placeholder(defaultJournalPath()).Fill().
									Label("操作日志路径").Tooltip(defaultJournalPath())
							})
						})
						card("主题", func() {
							row("外观模式", func() {
								ui.Select(c, &a.settingsDraft.Theme.Mode, []string{"跟随系统", "浅色", "深色"}).Width(160).
									Label("外观模式")
							})
							row("主色来源", func() {
								ui.Row(c).Gap(8).Children(func() {
									ui.Switch(c, &a.seedFollow).Label("跟随系统强调色")
									ui.Text(c, "跟随系统强调色").TextColor(t.TextMuted)
								})
							})
							row("主色", func() {
								// 平时只显示当前色块 + 更改按钮(主色不是高频操作,
								// 展开的色彩面板会把整个对话框挤满)
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									sw := ui.Box(c).Size(22, 22).Radius(6).Background(a.seedPick)
									sw.Border(1, neutralStroke(t))
									ui.Text(c, colorHex(a.seedPick)).FontSize(12).TextColor(t.TextMuted)
									label := "更改…"
									if a.pickOpen {
										label = "收起"
									}
									if softButton(c, label, !a.seedFollow).Clicked() {
										a.pickOpen = !a.pickOpen
									}
								})
							})
							if a.pickOpen && !a.seedFollow {
								ui.Row(c).Children(func() {
									ui.ColorPicker(c, &a.seedPick).Label("主色")
								})
							}
							row("配色预览", func() {
								// 由主色自动生成的三栏"海拔"色板:不是纯灰,都带一点
								// 主色倾向;亮/暗两套各有自己的三阶层次。
								pt := themeFor(a.seedPick).panes(a.isDark())
								swatch := func(name string, col ui.Color) {
									ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
										b := ui.Box(c).Size(16, 16).Radius(6).Background(col)
										b.Border(1, neutralStroke(t))
										ui.Text(c, name).FontSize(12).TextColor(t.TextMuted)
									})
								}
								ui.Row(c).Gap(12).Wrap().Children(func() {
									swatch("左栏", pt.left)
									swatch("中栏", pt.mid)
									swatch("右栏", pt.right)
									swatch("卡片", pt.card)
								})
							})
						})
						card("设置文件", func() {
							prose(c, "设置保存在 "+settingsPath()+"，可导出后在其他机器导入。")
							ui.Row(c).Gap(8).Children(func() {
								if softButton(c, "导出设置…", true).Radius(6).Clicked() {
									a.startExportSettings()
								}
								if softButton(c, "导入设置…", true).Radius(6).Clicked() {
									a.startImportSettings()
								}
							})
						})
					}
				})
			})

			// 窄窗口下表单会溢出滚动区,底边也要淡出:否则"主题"那半张
			// 卡被硬切在一条直线上,看起来像对话框坏了而不是"还能往下滚"。
			if a.setScroll.MaxY > 0 && a.setScroll.Y < a.setScroll.MaxY-1 {
				a.fadeEdge(c, a.setBody, t.Surface)
			}

			// one primary action, right-aligned, apart from the rest (对比)。
			// 用 outline 而不是 Divider(它画的是 Theme.Border,那是输入框
			// 的边框色,比装饰线该有的深度深一档)。
			ui.Box(c).FillWidth().Height(1).Background(a.currentTheme().panes(a.isDark()).outline)
			if a.saveErr != "" {
				ui.Text(c, a.saveErr).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if softButton(c, "取消", true).Radius(6).Clicked() {
					a.closeSettings(false)
				}
				if ui.PrimaryButton(c, "保存").Radius(6).Clicked() {
					a.commitSettings()
				}
			})
		})
	})
}

func (a *app) exportSettings() {
	a.busy = true
	a.update()
	out, err := a.saveDialog(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       "导出设置",
		DefaultPath: "ncreamer-settings.json",
	})
	a.finishExportSettings(out, err)
}

func (a *app) startExportSettings() {
	if a.busy {
		return
	}
	a.busy = true
	a.update()
	go func() {
		out, err := a.saveDialog(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       "导出设置",
			DefaultPath: "ncreamer-settings.json",
		})
		a.onUI(func() { a.finishExportSettings(out, err) })
	}()
}

func (a *app) finishExportSettings(out string, err error) {
	a.busy = false
	if err != nil {
		a.status = "导出设置失败：" + err.Error()
		a.update()
		return
	}
	if out == "" {
		a.update()
		return
	}
	if err := ExportSettingsTo(out, a.settings); err != nil {
		a.status = "导出设置失败：" + err.Error()
	} else {
		a.status = "设置已导出到 " + out
	}
	a.update()
}

func (a *app) importSettings() {
	a.busy = true
	a.update()
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Parent: a.win,
		Title:  "导入设置",
	})
	a.finishImportSettings(paths, err)
}

func (a *app) startImportSettings() {
	if a.busy {
		return
	}
	a.busy = true
	a.update()
	go func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  "导入设置",
		})
		a.onUI(func() { a.finishImportSettings(paths, err) })
	}()
}

func (a *app) finishImportSettings(paths []string, err error) {
	a.busy = false
	if err != nil {
		a.status = "导入设置失败：" + err.Error()
		a.update()
		return
	}
	if len(paths) == 0 {
		a.update()
		return
	}
	s, err := ImportSettingsFrom(paths[0])
	if err != nil {
		a.status = fmt.Sprintf("导入设置失败：%v", err)
		a.update()
		return
	}
	// 不在这里落盘。导入是整份替换:文件里没写的字段会回到默认值,
	// API Key 会被清空,操作日志路径会被改到别处——这些后果一个都不
	// 该在点下"导入设置…"的那一下发生,而以前就是这样:选完文件直接
	// 覆盖,连"刚才那份长什么样"都看不到了。
	a.importPending, a.importPath = &s, paths[0]
	a.importOpen = true
	a.status = "导入前请确认要替换的内容"
	a.update()
}

// backupAndWriteSettings 备份现有设置再写入新的,返回给用户看的那句话。
// 备份失败就不写:一份覆盖掉找不回来的配置,比一次没导成功严重得多。
// ok=false 表示整件事没成,界面不该把新设置当成生效了。
func backupAndWriteSettings(s Settings) (msg string, ok bool) {
	dst := settingsFilePath()
	if old, err := os.ReadFile(dst); err == nil {
		bak := dst + ".bak"
		if err := os.WriteFile(bak, old, 0o644); err != nil {
			return "导入已取消：备份原设置失败（" + err.Error() + "）", false
		}
	}
	// 原子写:导入是整个设置文件的替换,写到一半崩掉就只剩半份 JSON。
	if err := writeFileAtomic(dst, mustJSON(s)); err != nil {
		return "设置已生效，但写盘失败：" + err.Error(), true
	}
	return "设置已导入并保存（原设置备份为 " + filepath.Base(dst) + ".bak）", true
}

// commitImport 备份现有设置再写入新的,给测试与无窗口路径用。
func (a *app) commitImport() {
	if a.importPending == nil {
		return
	}
	s := *a.importPending
	msg, ok := backupAndWriteSettings(s)
	a.finishCommitImport(s, msg, ok)
}

// startCommitImport 是窗口里的入口:备份与写盘在后台,状态回 UI 线程改。
func (a *app) startCommitImport() {
	if a.importPending == nil || a.busy {
		return
	}
	s := *a.importPending
	a.busy = true
	a.update()
	go func() {
		msg, ok := backupAndWriteSettings(s)
		a.onUI(func() {
			a.busy = false
			a.finishCommitImport(s, msg, ok)
		})
	}()
}

// finishCommitImport 把导入结果落到界面上。只在 UI 线程上跑。
func (a *app) finishCommitImport(s Settings, msg string, ok bool) {
	a.status = msg
	if !ok {
		a.importPending, a.importPath, a.importOpen = nil, "", false
		a.update()
		return
	}
	a.settings = s
	// 设置面板可能还开着(导入是从它里面点的)。草稿必须跟着换,
	// 否则用户接着点「保存」,会把面板里那份旧的草稿又写回去——
	// 导入看起来成功了,实际一保存就被覆盖。
	if a.settingsOpen {
		a.settingsDraft = s
	}
	a.syncSeedUI()
	a.ApplySettings()
	a.importPending, a.importPath, a.importOpen = nil, "", false
	a.update()
}

// settingsDiff 列出"这份文件会改掉哪些东西",按人话写,不列 JSON 字段名。
// 导入确认要回答的只有一个问题:换完之后我的程序会变成什么样。
func settingsDiff(cur, next Settings) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if cur.AI.Base != next.AI.Base {
		add("接口地址：%s → %s", orDefault(cur.AI.Base, "（空）"), orDefault(next.AI.Base, "（空）"))
	}
	if cur.AI.Model != next.AI.Model {
		add("模型：%s → %s", orDefault(cur.AI.Model, "（空）"), orDefault(next.AI.Model, "（空）"))
	}
	switch {
	case cur.AI.Key != next.AI.Key && next.AI.Key == "":
		add("API Key：会被清空（之后改用环境变量或重新填）")
	case cur.AI.Key != next.AI.Key && cur.AI.Key == "":
		add("API Key：文件里带了一个，会覆盖当前的空值")
	case cur.AI.Key != next.AI.Key:
		add("API Key：会被替换成文件里的那个")
	}
	if cur.Journal != next.Journal {
		add("操作日志：%s → %s", orDefault(cur.Journal, "（默认）"), orDefault(next.Journal, "（默认）"))
	}
	if cur.Theme.Mode != next.Theme.Mode {
		add("外观模式：%s → %s", cur.Theme.Mode, next.Theme.Mode)
	}
	if cur.Theme.Seed != next.Theme.Seed {
		add("主色：%s → %s", orDefault(cur.Theme.Seed, "跟随系统"), orDefault(next.Theme.Seed, "跟随系统"))
	}
	if cur.AI.Timeout != next.AI.Timeout {
		add("等待秒数：%d → %d", cur.AI.Timeout, next.AI.Timeout)
	}
	if cur.AI.Concurrency != next.AI.Concurrency {
		add("并发路数：%d → %d", cur.AI.Concurrency, next.AI.Concurrency)
	}
	if cur.AI.Prompt != next.AI.Prompt {
		add("默认提示词：%s", summarizeText(next.AI.Prompt))
	}
	if cur.AI.Vision != next.AI.Vision {
		add("图片输入：%s → %s", onOff(cur.AI.Vision), onOff(next.AI.Vision))
	}
	return out
}

func onOff(b bool) string {
	if b {
		return "开启"
	}
	return "关闭"
}

func orDefault(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// summarizeText 把可能很长的文本压成一句能放进一行的摘要。
func summarizeText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "会被清空"
	}
	r := []rune(s)
	if len(r) > 24 {
		return string(r[:24]) + "…"
	}
	return "换成 " + s
}

// importDialog 是导入前的确认框:列出会被改掉的项,并说明原设置会备份。
func (a *app) importDialog(c *ui.Context) {
	if a.importPending == nil {
		a.importOpen = false
		return
	}
	// Modal 自己也认 Esc(它会把 *open 置 false)。那条路径绕过了 view()
	// 里的逃生键,所以在这里补一次收尾——否则确认态关掉了,待导入的
	// 设置还挂在 app 上,下次一打开对话框就又是那一份。
	if !a.importOpen {
		a.importPending, a.importPath = nil, ""
		return
	}
	t := c.Theme()
	ui.Modal(c, &a.importOpen, func() {
		w, h := c.Size()
		dw := float32(520)
		if w-48 < dw {
			dw = w - 48
		}
		dh := h - 48
		diffs := settingsDiff(a.settings, *a.importPending)
		dialogPanel(c, dw, dh).Children(func() {
			ui.Text(c, "导入设置？").Bold().FontSize(18)
			prose(c, "将用 "+filepath.Base(a.importPath)+" 整份替换当前设置。")
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					if len(diffs) == 0 {
						prose(c, "这份文件和当前设置完全一样，导入不会有任何变化。")
						return
					}
					for _, d := range diffs {
						ui.Text(c, "· "+d).FontSize(12).TextColor(t.Text)
					}
					prose(c, "原设置会先备份成 "+filepath.Base(settingsPath())+".bak，可以随时换回来。")
				})
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if softButton(c, "取消", true).Radius(6).Clicked() {
					a.importPending, a.importPath = nil, ""
					a.importOpen = false
					a.status = "已取消导入，设置没有变化"
				}
				confirm := ui.PrimaryButton(c, "导入并保存").Radius(6)
				if confirm.Clicked() {
					a.startCommitImport()
				}
			})
		})
	})
}

func mustJSON(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return append(b, 10) // newline
}
