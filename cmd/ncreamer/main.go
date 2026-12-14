// ncreamer (跨向更名器 / New Century Renamer) - a modern cross-platform
// batch renamer, inheriting the design philosophy of the classic xTools
// renamer: multi-step rule pipeline, metadata variables, pinyin conversion,
// careful preview & undo.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"ncreamer/core"
)

// version 为变量以便 build.ps1 用 -ldflags -X 注入
var version = "0.1.12"

func usage() {
	fmt.Print(`ncreamer ` + version + ` - 跨向更名器 New Century Renamer

用法:
  ncreamer [选项] 文件或目录...
  ncreamer undo -journal 重新命名日志.json

规则(按 -r 顺序依次应用, 可重复):
  template=T     模板重建文件名, T 中可用变量(见下)
  replace=OLD,NEW[,regex]   替换; regex 时 OLD 为正则, NEW 可含 $1
  pinyin         汉字转拼音(全角字母数字转半角, 保留非汉字)
  sanitize       Windows 保留字符转全角, 去控制符/首尾空格/结尾点
  case=upper|lower|title
  insert=POS,TEXT       在文件名 POS 处插入
  delete=POS,LEN        删除文件名从 POS 起 LEN 个字符(负数 POS 表示倒数)
  truncate=MAXLEN       截断文件名(不含扩展名)到 MAXLEN 字符
  ext=NEWEXT            改扩展名(不含点, 空则删除扩展名)
  seq=START[,WIDTH[,STEP]]  追加序号
  nfo[=T][,file=P]  读 .nfo, 按文件开头的编号(01)或 SxxExx 取该集标题命名;
                默认读同文件夹, file=P 可指定某个 NFO; 编号找不到就报错跳过, 绝不猜

模板/替换可用变量:
  <NAME> <EXT> <.EXT> <DIR> <CRC32> <Pinyin:NAME> <SEQ>
  <META:title|author|album|...>   来自 EPUB/MP3/FLAC/OGG/MP4/MKV/PDF 的元数据
  <META:date|datetime|camera|make|model|year|month|day>   图片 EXIF（拍摄日/机型等）
  <AI:指示>                       调用 OpenAI 兼容接口按指示生成名字片段
  NFO 规则专用: <NFO:title> <NFO:showtitle> <NFO:year> <NFO:season> <NFO:episode> <NFOName>

选项:
  -r rule        一条规则，可重复
  -p preset.json 从 JSON 文件读规则(格式: {"rules":["pinyin", ...]})
  -apply         实际执行(默认只预览)
  -journal F     指定日志文件(默认 .ncreamer-journal.json; 仅 -apply 时写入)
  -recursive     目录参数时递归列举
  -dirs          改名给定目录下的子目录（传入目录本身不动，不展开内部文件；与 -recursive 互斥）
  -json          输出结构化 JSON（applied / plan / summary / errors），便于脚本解析
  -v             版本

子命令:
  ncreamer undo  [-journal F] [-list] [-steps N]
                 退掉最新一批更名；-list 列出可撤销的批次，-steps N 连退 N 批
  ncreamer export [-o list.csv] 文件...   导出 CSV 清单
  ncreamer import [-apply] [-json] list.csv  读回清单并改名

选项可以写在文件路径之前或之后；文件名本身以 - 开头时，用 -- 结束选项。
例如: ncreamer a.txt -r case=upper
      ncreamer -r case=upper -- -以横线开头的文件.txt

AI 配置(环境变量): NCREAMER_AI_BASE / NCREAMER_AI_KEY / NCREAMER_AI_MODEL
                   NCREAMER_AI_TIMEOUT(秒, 默认 300; 本地慢模型可调大)
                   NCREAMER_AI_CONCURRENCY(批量并发数, 默认 4)
`)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "export" {
		fs := flag.NewFlagSet("export", flag.ExitOnError)
		out := fs.String("o", "", "输出 CSV 文件（默认 stdout）")
		parseFlags(fs, os.Args[2:])
		if fs.NArg() == 0 {
			fatal(fmt.Errorf("用法：ncreamer export [-o list.csv] 文件..."))
		}
		files, err := expandInputs(fs.Args(), false, "")
		if err != nil {
			fatal(err)
		}
		var w io.Writer = os.Stdout
		if *out != "" {
			f, err := os.Create(*out)
			if err != nil {
				fatal(err)
			}
			defer f.Close()
			w = f
		}
		if err := core.ExportCSV(w, files); err != nil {
			fatal(err)
		}
		if *out != "" {
			fmt.Printf("已导出 %d 个文件到 %s（new_name 列编辑后用 ncreamer import 导回）\n", len(files), *out)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "import" {
		fs := flag.NewFlagSet("import", flag.ExitOnError)
		apply := fs.Bool("apply", false, "实际执行")
		journal := fs.String("journal", ".ncreamer-journal.json", "日志文件")
		asJSON := fs.Bool("json", false, "输出结构化 JSON（便于脚本解析）")
		parseFlags(fs, os.Args[2:])
		if fs.NArg() != 1 {
			fatal(fmt.Errorf("用法：ncreamer import [-apply] [-json] list.csv"))
		}
		plan, errs := core.ImportCSV(fs.Arg(0))
		if *asJSON {
			if !*apply {
				emitJSON(buildResult(false, plan, nil, errs))
				return
			}
			rep, applyErr := core.ApplyPlanReport(plan, *journal, nil)
			emitJSON(buildResult(true, plan, &rep, append(errs, applyErr)))
			os.Exit(exitCodeFor(rep, applyErr))
		}
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, "问题：", e)
		}
		n := 0
		for _, op := range plan {
			mark := " "
			switch {
			case op.Err != nil:
				mark = "!"
			case op.OldName != op.NewName:
				mark = "*"
				n++
			}
			fmt.Printf("%s %s => %s\n", mark, filepath.Join(op.Dir, op.OldName), op.NewName)
		}
		fmt.Printf("%d 行，%d 个将更名\n", len(plan), n)
		if !*apply {
			fmt.Println("（预览模式，加 -apply 执行）")
			return
		}
		os.Exit(applyAndReport(plan, *journal))
	}
	if len(os.Args) > 1 && os.Args[1] == "undo" {
		fs := flag.NewFlagSet("undo", flag.ExitOnError)
		journal := fs.String("journal", ".ncreamer-journal.json", "日志文件")
		list := fs.Bool("list", false, "列出可撤销的批次，不改动任何文件")
		steps := fs.Int("steps", 1, "连续回退多少批（默认 1）")
		parseFlags(fs, os.Args[2:])
		if *list {
			batches := core.ListJournalBatches(*journal)
			if len(batches) == 0 {
				fmt.Println("没有可撤销的记录")
				return
			}
			for _, b := range batches {
				when := "时间未知"
				if !b.Time.IsZero() {
					when = b.Time.Format("2006-01-02 15:04:05")
				}
				fmt.Printf("%d\t%s\t%d 个文件\n", b.Index, when, b.Count)
			}
			return
		}
		rep, err := core.UndoJournalSteps(*journal, *steps)
		if err != nil {
			fatal(err)
		}
		for _, op := range rep.Ops {
			fmt.Printf("* %s => %s\n", filepath.Join(op.Dir, op.NewName), op.OldName)
		}
		if len(rep.Restored) > 0 && len(rep.Failed) == 0 {
			fmt.Printf("已撤销 %d 个更名\n", len(rep.Restored))
		}
		if len(rep.Failed) > 0 {
			// 部分失败:退回去的那几个已经退了,失败的要逐条说清楚。
			// 退出码非零,脚本不会被"撤销完成"骗过去。
			for _, f := range rep.Failed {
				fmt.Fprintln(os.Stderr, "未撤销：", f)
			}
			os.Exit(1)
		}
		return
	}

	var (
		ruleArgs  multiFlag
		preset    string
		apply     bool
		journal   string
		recursive bool
		dirs      bool
		showVer   bool
		asJSON    bool
	)
	fs := flag.NewFlagSet("ncreamer", flag.ExitOnError)
	fs.Var(&ruleArgs, "r", "规则，可重复")
	fs.StringVar(&preset, "p", "", "预设 JSON 文件")
	fs.BoolVar(&apply, "apply", false, "实际执行")
	fs.StringVar(&journal, "journal", ".ncreamer-journal.json", "日志文件")
	fs.BoolVar(&recursive, "recursive", false, "递归")
	fs.BoolVar(&dirs, "dirs", false, "改名给定目录下的子目录（传入目录本身不动，不展开内部文件；与 -recursive 互斥）")
	fs.BoolVar(&showVer, "v", false, "版本")
	fs.BoolVar(&asJSON, "json", false, "输出结构化 JSON（便于脚本解析）")
	fs.Usage = func() { usage() }
	parseFlags(fs, os.Args[1:])
	if showVer {
		fmt.Println("ncreamer", version)
		return
	}

	if preset != "" {
		b, err := os.ReadFile(preset)
		if err != nil {
			fatal(err)
		}
		var p struct {
			Rules []string `json:"rules"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			fatal(fmt.Errorf("预设文件 %s：%w", preset, err))
		}
		ruleArgs = append(ruleArgs, p.Rules...)
	}

	// 互斥先于 usage:两个开关同时给是用法错误,给一整屏帮助不如直接
	// 说清它们为什么不能并存。
	if dirs && recursive {
		fatal(fmt.Errorf("-dirs 与 -recursive 互斥：一个要改名子目录本身，一个要展开里面的文件"))
	}

	rules, err := core.ParseRules(ruleArgs)
	if err != nil {
		fatal(err)
	}
	if len(rules) == 0 {
		usage()
		return
	}

	patterns := fs.Args()
	if len(patterns) == 0 {
		usage()
		return
	}
	var files []string
	if dirs {
		files, err = expandDirs(patterns)
	} else {
		files, err = expandInputs(patterns, recursive, journal)
	}
	if err != nil {
		fatal(err)
	}

	plan, runErrs := core.RunPipeline(rules, files)

	if asJSON {
		if !apply {
			emitJSON(buildResult(false, plan, nil, runErrs))
			return
		}
		rep, applyErr := core.ApplyPlanReport(plan, journal, nil)
		emitJSON(buildResult(true, plan, &rep, append(runErrs, applyErr)))
		os.Exit(exitCodeFor(rep, applyErr))
	}

	// preview
	changed := 0
	for _, op := range plan {
		mark := " "
		if op.Err != nil {
			mark = "!"
		} else if op.OldName != op.NewName {
			mark = "*"
			changed++
		}
		fmt.Printf("%s %s  =>  %s\n", mark, filepath.Join(op.Dir, op.OldName), op.NewName)
		if op.Err != nil {
			fmt.Printf("    错误：%v\n", op.Err)
		}
	}
	fmt.Printf("%d 个文件，%d 个将更名，%d 个有问题\n", len(plan), countOK(plan), countErr(plan))

	if !apply {
		fmt.Println("（预览模式，加 -apply 执行）")
		return
	}
	os.Exit(applyAndReport(plan, journal))
}

// applyAndReport 执行计划并如实汇报"磁盘上到底发生了什么"。
// 只要这批更名没有完整完成(有执行失败,或有因计划错误被跳过的文件),
// 退出码就是非零,脚本和批处理不会被一句"已执行"骗过去。
// 一个文件都没改成时,不写日志,也绝不说"日志写入"。
func applyAndReport(plan []core.RenameOp, journal string) int {
	rep, err := core.ApplyPlanReport(plan, journal, nil)
	if err != nil {
		// 日志写失败时磁盘上可能已经改了一部分:core 每成功一个就先追加
		// .partial,之后的增量或整批写盘才失败。这时只说一句"错误",用户
		// 会以为一个文件都没动,转头再跑一遍就会撞上"目标已存在"。
		if rep.Renamed > 0 {
			fmt.Printf("已执行：%s\n", summarizeApply(rep))
			fmt.Fprintf(os.Stderr, "错误：撤销日志写入失败：%v\n", err)
			fmt.Fprintf(os.Stderr, "日志路径：%s\n", journal)
			if _, statErr := os.Stat(journal + ".partial"); statErr == nil {
				fmt.Printf("已更名的 %d 个文件在增量日志 %s 里有记录，可用 `ncreamer undo -journal %s` 撤销\n",
					rep.Renamed, journal+".partial", journal)
			} else {
				fmt.Println("警告：这批更名没有留下任何撤销记录，`ncreamer undo` 无法还原")
			}
			return 1
		}
		fmt.Fprintln(os.Stderr, "错误：", err)
		return 1
	}
	incomplete := rep.Failed > 0 || rep.Skipped > 0
	if rep.Renamed == 0 {
		fmt.Printf("未执行任何更名（未写入撤销日志）：%s\n", summarizeApply(rep))
		if incomplete {
			return 1
		}
		return 0
	}
	// core 不再自己往 stdout 打进度行:它只回一份 Ops。这里是 CLI 的
	// 界面,进度行归它打——GUI 把 stdout 当垃圾,core 替它打等于替一个
	// 不存在的用户写日志。
	for _, op := range rep.Ops {
		fmt.Printf("* %s => %s\n", filepath.Join(op.Dir, op.OldName), op.NewName)
	}
	fmt.Printf("已执行：%s\n", summarizeApply(rep))
	fmt.Printf("日志写入 %s；可用 `ncreamer undo -journal %s` 撤销\n", journal, journal)
	if incomplete {
		return 1
	}
	return 0
}

func summarizeApply(rep core.ApplyReport) string {
	parts := []string{fmt.Sprintf("成功 %d 个", rep.Renamed)}
	if rep.Failed > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d 个", rep.Failed))
	}
	if rep.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("因计划问题跳过 %d 个", rep.Skipped))
	}
	if rep.Unchanged > 0 {
		parts = append(parts, fmt.Sprintf("未变 %d 个", rep.Unchanged))
	}
	return strings.Join(parts, "，")
}

// parseFlags 在交给 flag 之前把选项挪到位置参数前面。
//
// Go 的 flag 包在遇到第一个位置参数时停止解析,于是
// `ncreamer a.txt -r case=upper` 会把 -r 及其值当成文件名静默忽略,
// 还照样 exit 0。这里按 FlagSet 已注册的选项逐个识别(布尔选项不吞值,
// 其余选项连下一个参数一起前移),`--` 之后的参数一律按文件名处理。
// 未知选项直接报错,不再当成文件路径硬塞给后续流程。
func parseFlags(fs *flag.FlagSet, args []string) {
	norm, err := normalizeArgs(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		fs.Usage()
		os.Exit(2)
	}
	// ExitOnError:解析失败时 flag 已打印原因并以非零码退出。
	_ = fs.Parse(norm)
}

func normalizeArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var opts, positional []string
	afterDashDash := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if afterDashDash {
			positional = append(positional, a)
			continue
		}
		if a == "--" {
			afterDashDash = true
			continue
		}
		if len(a) < 2 || a[0] != '-' {
			positional = append(positional, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		hasValue := false
		if k := strings.IndexByte(name, '='); k >= 0 {
			name, hasValue = name[:k], true
		}
		f := fs.Lookup(name)
		if f == nil {
			if name == "h" || name == "help" {
				opts = append(opts, a)
				continue
			}
			return nil, fmt.Errorf("未知选项 %s（选项可写在文件路径前后；文件名以 - 开头时用 -- 结束选项）", a)
		}
		if hasValue {
			opts = append(opts, a)
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			opts = append(opts, a)
			continue
		}
		if i+1 >= len(args) {
			// 缺少参数:原样交给 flag 报错(非零退出)。
			opts = append(opts, a)
			continue
		}
		i++
		opts = append(opts, a, args[i])
	}
	// 位置参数若以 - 开头(只可能来自 -- 之后),必须再用 -- 保护,
	// 否则 flag 会把它们重新当成选项。
	if len(positional) > 0 {
		opts = append(opts, "--")
		opts = append(opts, positional...)
	}
	return opts, nil
}

func countOK(plan []core.RenameOp) (n int) {
	for _, op := range plan {
		if op.Err == nil && op.OldName != op.NewName {
			n++
		}
	}
	return
}

func countErr(plan []core.RenameOp) (n int) {
	for _, op := range plan {
		if op.Err != nil && !core.IsSidecarFile(op.OldName) {
			n++
		}
	}
	return
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "错误：", err)
	os.Exit(1)
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, "; ") }
func (m *multiFlag) Set(s string) error { *m = append(*m, s); return nil }

// expandDirs lists the subdirectories of the given folders, never the
// folders themselves and never a file.
//
// 语义和默认模式对齐:`ncreamer -r case=lower 某目录/` 改的是"这个目录
// 里的文件",所以 `-dirs` 改的是"这个目录里的子目录"。传进去的那个目录
// 本身不动——它常常是用户的相册/剧集根目录,把它一起改掉会让人措手不及。
// 想改它,就传它的父目录。
//
// 改名目录和改名文件是两件事:目录改名会让里面每一条路径失效,所以一次
// 只能动目录本身。把它和文件混在一批里,先改目录之后那些文件路径全部
// 指向不存在的位置——这正是这个开关要挡住的。
func expandDirs(patterns []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	addChildren := func(dir string) error {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if e.IsDir() {
				add(filepath.Join(dir, e.Name()))
			}
		}
		return nil
	}
	for _, pat := range patterns {
		if st, err := os.Stat(pat); err == nil {
			if !st.IsDir() {
				return nil, fmt.Errorf("-dirs 只接受目录，%s 是文件（改名文件请去掉 -dirs）", pat)
			}
			if err := addChildren(pat); err != nil {
				return nil, err
			}
			continue
		}
		matches, err := filepath.Glob(pat)
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			if st, err := os.Stat(m); err == nil && st.IsDir() {
				if err := addChildren(m); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("-dirs 没有找到可改名的子目录")
	}
	return out, nil
}

// defaultJournalName 是 -journal 的默认值,也是"目录扫描时要跳过谁"的
// 依据:默认日志 + 增量日志(.partial)在同一个目录里。
const defaultJournalName = ".ncreamer-journal.json"

// journalPathsToSkip 是"扫目录时不能当文件加进来"的那几个路径。
//
// 撤销日志就躺在被改名的目录里(CLI 默认写在当前目录)。`ncreamer -apply
// -r 'template=<CRC32>' .` 这种命令会把它自己也当成待改名文件:改完之后
// 日志跟着改名,下一次 `undo` 就找不到它,整批再也退不回去。
//
// 默认名字要按"被扫描的每个目录"各算一份:-journal 的默认值是相对路径
// `.ncreamer-journal.json`,它的意思一直是"进程工作目录下的那一本",
// 但用户扫描的目录往往不是工作目录。只按工作目录算,`ncreamer -r … 某目录/`
// 扫出来的 `某目录/.ncreamer-journal.json` 就漏过去了。
func journalPathsToSkip(journal string, dirs []string) map[string]bool {
	skip := map[string]bool{}
	add := func(p string) {
		if p == "" {
			return
		}
		skip[absClean(p)] = true
	}
	names := []string{journal}
	if names[0] == "" {
		names = nil
	}
	if !filepath.IsAbs(journal) && journal != "" {
		// 相对路径:工作目录下那一本,加上每个被扫描目录下的同名文件。
		for _, d := range dirs {
			names = append(names, filepath.Join(d, journal))
		}
	}
	// 默认名字永远跳过:即使这一轮用的是别的 -journal,那个默认文件
	// 也是别人的撤销记录,同样不该被顺手改掉。
	for _, d := range dirs {
		names = append(names, filepath.Join(d, defaultJournalName))
	}
	names = append(names, defaultJournalName)
	for _, n := range names {
		add(n)
		add(n + ".partial")
	}
	return skip
}

// absClean 把路径规整成"可以拿来比较"的绝对路径。失败时退回 Clean:
// 比不出结果总好过 panic,而且这一步只是用来跳过日志文件。
func absClean(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

// expandInputs lists the files a run should consider. journal names the log
// this run will write, so the scan can leave it (and its .partial) alone.
//
// 显式写在命令行上的文件不拦:用户点名要改某个文件,那是他的决定。
// 只有"扫目录"这条路会跳过——那条路是程序自己在猜"这里有哪些文件",
// 猜进来的日志不是用户的意图。
func expandInputs(patterns []string, recursive bool, journal string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	// 先收集"这一轮会扫哪些目录",日志跳过表要按它们各算一份。
	// 递归时要连子目录一起收:一个深两层的目录里也可能躺着一本日志。
	var scanDirs []string
	collect := func(d string) {
		scanDirs = append(scanDirs, d)
		if !recursive {
			return
		}
		filepath.WalkDir(d, func(p string, de os.DirEntry, err error) error {
			if err == nil && de.IsDir() && p != d {
				scanDirs = append(scanDirs, p)
			}
			return nil
		})
	}
	for _, pat := range patterns {
		if st, err := os.Stat(pat); err == nil && st.IsDir() {
			collect(pat)
		}
	}
	skip := journalPathsToSkip(journal, scanDirs)
	// add 不带过滤:显式写在命令行上的文件是用户的决定,不能被"猜"掉。
	add := func(p string) {
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	// addScanned 是"扫目录"那条路:它跳过撤销日志。
	//
	// skip 里存的是绝对路径(日志路径可能是相对的,也可能是绝对的,而扫
	// 出来的 p 跟着调用方的工作目录走)。比较前统一成绝对路径,否则
	// `ncreamer -r … .` 扫出来的 "./.ncreamer-journal.json" 与 skip 里的
	// 绝对路径永远对不上。
	addScanned := func(p string) {
		if skip[absClean(p)] {
			return
		}
		add(p)
	}
	for _, pat := range patterns {
		// a literal existing path wins over glob interpretation, so
		// filenames that happen to contain [ ] ? * are still usable
		if _, err := os.Stat(pat); err == nil {
			info, _ := os.Stat(pat)
			if info.IsDir() {
				if recursive {
					filepath.WalkDir(pat, func(p string, d os.DirEntry, err error) error {
						if err == nil && !d.IsDir() {
							addScanned(p)
						}
						return err
					})
				} else {
					ents, err := os.ReadDir(pat)
					if err != nil {
						return nil, err
					}
					for _, e := range ents {
						if !e.IsDir() {
							addScanned(filepath.Join(pat, e.Name()))
						}
					}
				}
				continue
			}
			add(pat)
			continue
		}
		// not a literal path: treat as glob pattern
		matches, err := filepath.Glob(pat)
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			add(m)
		}
	}
	return out, nil
}
