package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"ncreamer/core"
)

// Settings are everything worth keeping between runs. Designed extensible
// from day one: new fields just join the struct, and import/export keeps
// working (unknown fields in imported files are ignored by json.Unmarshal).
type Settings struct {
	AI struct {
		Base  string `json:"base,omitempty"`
		Key   string `json:"key,omitempty"`
		Model string `json:"model,omitempty"`
		// Timeout 是等待模型回复的秒数;0 表示用默认(300 秒)。
		// 本地慢模型读完长 PDF 常要一两分钟,可在此调大。
		Timeout int `json:"timeout,omitempty"`
		// Concurrency 是批量请求 AI 时同时发出的路数;0 表示用默认(4 路)。
		// 云端 API 常限流,填 1 稳妥;本地模型常是串行生成,填 1~2 也可能更快。
		Concurrency int `json:"concurrency,omitempty"`
		// Prompt 是用户保存的默认提示词,新建「AI 按内容命名」步骤时用它;
		// 空表示用内置默认。
		Prompt string `json:"prompt,omitempty"`
		// Vision 开启后会把图片本身一并发给模型(OpenAI 多模态格式)。
		// 默认关闭:纯文本模型遇到 image_url 会回 400,而视觉模型更慢、更贵。
		Vision bool `json:"vision,omitempty"`
	} `json:"ai"`
	Journal string `json:"journal,omitempty"`
	Theme   struct {
		// 跟随系统 / 浅色 / 深色
		Mode string `json:"mode,omitempty"`
		// Seed is a hex color; empty means follow the desktop accent.
		Seed string `json:"seed,omitempty"`
	} `json:"theme"`
	// Pinned 是用户钉在左栏顶端的目录条目 id,按钉的顺序排。
	//
	// 左栏按"分组 + 类别色"组织:分组是语义(筛选、转换、编号……),
	// 颜色是类别线索,两者都不能为"常用"让路——打散分组之后,用户
	// 得靠记住位置来找东西,比按重要性排更糟。所以不动分组,另开一
	// 个"常用"组放在最上面:用户自己决定哪几条进去,顺序就是他钉的
	// 顺序。
	Pinned []string `json:"pinned,omitempty"`
	// Folded 记住用户手动折叠了哪些目录分组。true = 折叠。
	// 以前折叠状态只在内存里,重启就全展开——用户每天重开一次软件,
	// 就得每天重新折一遍同样的几组。和 Pinned 一样属于"用户调过的
	// 界面偏好",该一起记住。
	Folded map[string]bool `json:"folded,omitempty"`
	// SplitL/SplitM 是三栏两条分隔线的位置(左栏宽、中栏宽)。
	//
	// 用户把左栏拖宽是因为他要看完整的规则名,把右栏拖宽是因为文件名长——
	// 这些都是"他调过一次就不想再调"的东西。原来只在内存里,重启回到
	// 220/330,于是每天开机第一件事是把两根线再拖一遍。
	SplitL float32 `json:"split_l,omitempty"`
	SplitM float32 `json:"split_m,omitempty"`
	// Steps 是上次退出时中栏排着的那串步骤。
	//
	// 步骤是用户一点点调出来的(模板、正则、编号起始值),关一次窗口就
	// 全没了等于每次开机从头排一遍。只存"和默认值不同"的参数,格式与
	// Flows 完全一致,所以读回来走的是同一条 rules() 还原路径。
	Steps []flowStep `json:"steps,omitempty"`
	// Flows 是用户自己存下来的流程(一串排好的步骤)。内置预设不进这里:
	// 它们每次从 intents 现算,升级后跟着更新,不会在设置文件里留一份
	// 旧快照。
	Flows []flow `json:"flows,omitempty"`
}

const settingsFile = "ncreamer-settings.json"

// settingsPath 把设置放进用户配置目录。
//
// 以前它放在可执行文件旁边。安装到 Program Files / /Applications 之后
// 那个目录是只读的:非管理员点「保存」永远失败,而失败只写在对话框里
// 一行小字上;更糟的是某些安装器会把整个目录重置,用户的接口地址和
// key 跟着一起没。用户配置目录是每个平台约定给"这台机器上这个用户的
// 设置"的位置,也免得两个 Windows 账户互相覆盖对方的配置。
func settingsPath() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "ncreamer", settingsFile)
	}
	// 拿不到配置目录(极少数容器/受限环境)就退到可执行文件旁边:
	// 写不进去至少读得到,而且路径是稳定的绝对路径。
	exe, err := os.Executable()
	if err != nil {
		return settingsFile
	}
	return filepath.Join(filepath.Dir(exe), settingsFile)
}

// legacySettingsPath 是旧版放设置的位置(可执行文件旁边)。
//
// 只用于"新位置还没有设置文件"时的一次性迁移。返回空串表示拿不到
// 可执行文件路径,调用方跳过迁移。
func legacySettingsPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), settingsFile)
}

// settingsFilePath is settingsPath behind a variable: the import path has to
// back up the file it is about to replace, and a test that exercised that
// against the real location would write next to the test binary.
var settingsFilePath = settingsPath

// legacySettingsFilePath 同上是 legacySettingsPath 的可替换版本:迁移逻辑
// 只能在"新位置还没有文件"时验证,而测试不能往测试二进制旁边写文件。
var legacySettingsFilePath = legacySettingsPath

// defaultJournalPath 把回滚日志放到用户配置目录。
// 以前是相对路径 .ncreamer-journal.json,跟着进程工作目录走:换个目录
// 启动,"回滚上次"就变成不可用(或者更糟——回滚到别处记录里的文件)。
func defaultJournalPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		// 拿不到配置目录就退到可执行文件旁边,至少是稳定的绝对路径
		return filepath.Join(filepath.Dir(settingsPath()), "ncreamer-journal.json")
	}
	return filepath.Join(dir, "ncreamer", "journal.json")
}

// journalFilePath 是 defaultJournalPath 的变量钩子,和 settingsFilePath
// 同一套理由:测试在 TestMain 里把两者一起重定向到临时目录,一次运行
// 既不读也不写开发机上的真实日志与设置。
//
// 以前只有 settingsFilePath 有钩子,日志路径没有,于是 defaultSettings()
// 永远指向真实日志:开发机上日志里有记录时,底栏按钮文案会变成
// "撤销上次（N 个）",而用例里精确匹配"撤销上次"的断言就红——CI 上没
// 这个文件,一直绿着,问题只在有真实使用的机器上复现。
var journalFilePath = defaultJournalPath

func defaultSettings() Settings {
	s := Settings{Journal: journalFilePath()}
	// 接口地址/模型默认留空,而不是写死 https://api.openai.com/v1。
	//
	// SetAIConfig 的 override 优先于 NCREAMER_AI_BASE/MODEL,所以默认值
	// 一写死,GUI 里这两个环境变量就彻底失效了——用户按 README 设好
	// Ollama 的地址启动 GUI,连的还是 OpenAI,而且设置面板里看不出是
	// 谁覆盖了谁。留空 = "没意见",由 core 按 环境变量 → 内置默认 的
	// 顺序决定;面板上的占位符说明内置默认是什么。
	s.Theme.Mode = "跟随系统"
	return s
}

func LoadSettings() Settings {
	s := defaultSettings()
	// 与 SaveSettings 走同一个变量。原来这里直接调 settingsPath(),
	// 于是测试重定向了写盘、读回来却是开发者本机那份——"存进去的东西
	// 读不回来"这种测试失败会指向错误的方向。
	b, err := os.ReadFile(settingsFilePath())
	if err == nil {
		json.Unmarshal(b, &s) // keep defaults for absent fields
		return s
	}
	// 第一次用新版本:设置还在旧位置(可执行文件旁边)。读它,并尽力
	// 落到新位置——迁移失败不能让设置作废,这次仍然用读到的值。
	if legacy := legacySettingsFilePath(); legacy != "" && legacy != settingsFilePath() {
		if old, readErr := os.ReadFile(legacy); readErr == nil {
			if json.Unmarshal(old, &s) == nil {
				_ = SaveSettings(s)
				return s
			}
		}
	}
	return s
}

func SaveSettings(s Settings) error {
	// 走 settingsFilePath 而不是 settingsPath:两者平时是同一个函数,
	// 但测试靠替换这个变量把写盘重定向到临时目录,绕过它就等于让测试
	// 去改真实的 ncreamer-settings.json。
	return writeFileAtomic(settingsFilePath(), mustJSON(s))
}

// writeFileAtomic 原子地写一个文件:同目录临时文件 → 写 → Sync → Rename。
//
// 直接 os.WriteFile 会在"已经截断、还没写完"的那一瞬间留下半份 JSON。
// 设置文件是启动时读的:断电或进程被杀之后,下一次启动会解析失败,然后
// 用默认值把用户的接口地址、key、步骤、分栏宽度全部盖掉。Rename 在同一
// 文件系统内是原子的,读到的永远是"旧的一整份"或"新的一整份"。
func writeFileAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	// 成功路径会把 tmp 置空;其余任何出口都把它删掉,不在用户配置
	// 目录里留一串 .tmp 垃圾。
	defer func() {
		if tmp != "" {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	tmp = ""
	return nil
}

// noteSaveError 把设置写盘失败放进底栏。
//
// 原来这些路径是 `_ = SaveSettings(...)`:拖动分栏、钉一条规则、折叠分组
// 都写不进去时,界面一切正常,用户下次启动才发现自己的调整全没了。
// 内存里的状态仍然有效(这一次能用),但必须说出来它没留下来。
func (a *app) noteSaveError(what string, err error) {
	if err == nil {
		return
	}
	a.status = fmt.Sprintf("%s没能存下来：%v", what, err)
}

// ApplySettings pushes the settings into the core (AI override) and returns
// the journal path to use.
func (a *app) ApplySettings() {
	a.assignExtColors(a.currentTheme())
	core.SetAIConfig(a.settings.AI.Base, a.settings.AI.Key, a.settings.AI.Model)
	core.SetAITimeout(a.settings.AI.Timeout)
	core.SetAIConcurrency(a.settings.AI.Concurrency)
	core.SetDefaultAIPrompt(a.settings.AI.Prompt)
	core.SetAIVision(a.settings.AI.Vision)
}

// ExportSettingsTo writes the settings as JSON to an arbitrary path.
func ExportSettingsTo(path string, s Settings) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// ImportSettingsFrom reads a settings JSON, replacing current settings.
func ImportSettingsFrom(path string) (Settings, error) {
	s := defaultSettings()
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}
