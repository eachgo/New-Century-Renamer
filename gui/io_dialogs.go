package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"ncreamer/core"
)

// revealInFileManager 在系统文件管理器里定位这个文件。
// mygo 没有跨平台的"显示文件"接口(只有 OpenURL),所以各平台各叫各的。
func revealInFileManager(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		// explorer 的 /select 后面直接跟路径,中间不能有空格
		cmd = exec.Command("explorer", "/select,"+path)
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	_ = cmd.Start() // 打不开就算了:这不是改名流程的一环
}

// ---- right pane: file table with drop zone ----

// restoreStatusAfterCancel 收尾"用户在系统对话框里点了取消"。
//
// 以前这里把 a.status 清成空串,而底栏在空状态时渲染的是硬编码的
// "还没有文件"——清单里明明有文件,底栏却说你还没有文件。取消不是
// 一次状态变更,它该做的是把状态**放回原样**,不是抹掉。
func (a *app) restoreStatusAfterCancel() {
	a.status = a.statusBeforeDialog
	a.update()
}

// addPaths adds loose files (and the direct children of dropped folders).
func (a *app) addPaths(paths []string) {
	// 清单里已经有文件夹时不能往里加文件:一批里混两种改名对象,
	// 目录改名会让文件的路径失效。
	if msg := listModeMismatch(a.files, false); msg != "" {
		a.status = msg
		return
	}
	seen := map[string]bool{}
	for i := range a.files {
		seen[a.files[i].path] = true
	}
	// Each entry remembers which folder group it belongs to. A dropped
	// folder contributes all its (loose) files under that folder's name; a
	// dropped file is a group of its own (empty → no header).
	type entry struct{ path, group string }
	var expanded []entry
	// 跳过的东西要数出来。以前子文件夹、读不到的目录、stat 失败的路径
	// 都是 continue 掉,状态行只说"已添加，共 N 个文件"——拖进去一个装
	// 着 300 个文件的文件夹,只加进来 2 个,界面却像什么都没发生。
	subDirs, unreadable := 0, 0
	for _, p := range paths {
		p = filepath.Clean(p)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			// a dropped folder adds the files directly inside it (one level)
			ents, err := os.ReadDir(p)
			if err != nil {
				unreadable++
				continue
			}
			group := filepath.Base(p)
			for _, e := range ents {
				if !e.IsDir() {
					expanded = append(expanded, entry{filepath.Join(p, e.Name()), group})
				} else {
					subDirs++
				}
			}
			continue
		}
		expanded = append(expanded, entry{p, ""})
	}
	missing := 0
	before := len(a.files)
	for _, en := range expanded {
		p := en.path
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			missing++
			continue
		}
		if !seen[p] {
			seen[p] = true
			fi := statFile(p)
			fi.group = en.group
			a.nextOrder++
			fi.order = a.nextOrder
			a.files = append(a.files, fi)
		}
	}
	// 清单变长/换人:旧计划不再属于这份清单,代际号往前推一格。
	if len(a.files) > before {
		a.bumpFiles()
	}
	a.assignExtColors(a.currentTheme())
	note := addPathsNote(subDirs, unreadable, missing)
	a.confirmClear = false
	// 清单变了,旧的"刚清空"快照就不是上一个状态了:这时点撤回会把用户
	// 刚加进来的文件整批盖掉。
	if len(a.files) > 0 {
		a.dropClearUndo()
	}
	a.applied, a.appliedAt, a.appliedCount = false, time.Time{}, 0
	// AI 步骤不能在这里自动预览:preview() 是同步的,一旦含 <AI:…> 就会在
	// 主线程里联网阻塞几十秒,加入文件的瞬间 UI 卡死。AI 只走显式"预览"按钮。
	// 这与 view() 里的实时预览判断保持一致;否则清空列表后再加文件会立刻
	// 重新触发一轮查询并卡死。
	if !a.hasAIStep() {
		a.preview()
	}
	// 提示必须写在 preview() 之后:preview() 会重设 a.status(「N 个将更名」
	// 或「还没有步骤」),先写就被它整句覆盖——用户拖进一个带子文件夹的
	// 目录,看到的仍是那句常规状态,永远不知道少加了几个。
	a.status = fmt.Sprintf("已添加，共 %d 个文件", len(a.files)) + note
	// 预览刚刚失败(规则写错了)时,"已添加 N 个文件"不能把它盖掉:
	// 用户拖进文件后看到的最后一句必须是"算不出来 + 原因",否则
	// 加文件成功这件事会把真正要修的东西顶出屏幕。
	if a.previewErr != "" {
		a.status += "；预览算不出来：" + a.previewErr
	}
	a.update() // addPaths runs off the view pass (dialogs, drops)
}

// addPathsNote 把"没加进来的那些"补在状态行后面。
//
// 单独一个函数是为了能测:状态行是拼出来的字符串,而"哪些该说、哪些
// 不值得占地方"是这里的判断。子文件夹是设计选择(只加一层),必须说,
// 否则用户会以为坏了;读不到的目录和找不到的路径是真问题,更要报。
func addPathsNote(subDirs, unreadable, missing int) string {
	var parts []string
	if subDirs > 0 {
		parts = append(parts, fmt.Sprintf("跳过 %d 个子文件夹（只加文件夹里的文件）", subDirs))
	}
	if unreadable > 0 {
		parts = append(parts, fmt.Sprintf("%d 个文件夹读不到", unreadable))
	}
	if missing > 0 {
		parts = append(parts, fmt.Sprintf("%d 个路径不存在", missing))
	}
	if len(parts) == 0 {
		return ""
	}
	return "；" + strings.Join(parts, "，")
}

// dialogs are injectable so tests drive the whole flow without a window:
// nil means the real mygo dialogs.
type dialogHooks struct {
	open func(mygo.OpenDialogOptions) ([]string, error)
	save func(mygo.SaveDialogOptions) (string, error)
}

func (a *app) openDialog(opts mygo.OpenDialogOptions) ([]string, error) {
	// 记住打开对话框之前的那句话:用户点取消时底栏要放回它,而不是
	// 被抹成空串(空串在底栏的渲染里等于"还没有文件")。
	a.statusBeforeDialog = a.status
	if a.dialogs.open != nil {
		return a.dialogs.open(opts)
	}
	return mygo.Dialog.Open(opts)
}

func (a *app) saveDialog(opts mygo.SaveDialogOptions) (string, error) {
	a.statusBeforeDialog = a.status
	if a.dialogs.save != nil {
		return a.dialogs.save(opts)
	}
	return mygo.Dialog.Save(opts)
}

func (a *app) addFilesDialog() {
	a.pickAndAdd(mygo.OpenDialogOptions{
		Parent:   a.win,
		Title:    "选择要改名的文件",
		Multiple: true,
	})
}

// startAddFilesDialog 是窗口里的入口:对话框在后台开,状态回 UI 线程改。
func (a *app) startAddFilesDialog() {
	a.startPickAndAdd(mygo.OpenDialogOptions{
		Parent:   a.win,
		Title:    "选择要改名的文件",
		Multiple: true,
	})
}

// addFolderDialog 挑一个文件夹,把它直接里面的文件都加进来(按文件夹分组)。
// 拖文件夹早就支持,可"挑"这条路以前只能挑文件——同一个能力两种入口,
// 一种有、一种没有,用户只会觉得后者坏了。
// addDirsDialog 让用户挑一个文件夹,把它的**子目录**加进清单。
//
// 和「添加文件夹…」是两件不同的事:那个是把文件夹里的文件加进来,
// 这个是把文件夹本身当成改名对象。混在一起会让"改目录名"变成"改里面
// 的文件名",而目录改名会让里面每一条路径失效——所以两者必须分开。
func (a *app) addDirsDialog() {
	a.busy = true
	a.update()
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Parent:    a.win,
		Title:     "选择文件夹（把它的子文件夹当改名对象）",
		Directory: true,
	})
	a.finishPickAndAddDirs(paths, err)
}

func (a *app) startAddDirsDialog() {
	if a.busy {
		return
	}
	a.busy = true
	a.update()
	go func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Parent:    a.win,
			Title:     "选择文件夹（把它的子文件夹当改名对象）",
			Directory: true,
		})
		a.onUI(func() { a.finishPickAndAddDirs(paths, err) })
	}()
}

// finishPickAndAddDirs 是目录模式的选择器收尾。和 finishPickAndAdd 分开
// 而不是加一个布尔参数:两条路对"路径"的解释完全不同(一个展开文件、
// 一个取子目录),合用一个函数迟早会有人漏掉那个参数。
func (a *app) finishPickAndAddDirs(paths []string, err error) {
	a.busy = false
	if err != nil {
		a.status = "选择文件夹失败：" + err.Error()
		a.update()
		return
	}
	if len(paths) == 0 {
		a.restoreStatusAfterCancel()
		return
	}
	a.addDirPaths(paths)
}

// addDirPaths 把给定文件夹的子目录加进清单。
func (a *app) addDirPaths(roots []string) {
	if msg := listModeMismatch(a.files, true); msg != "" {
		a.status = msg
		return
	}
	seen := map[string]bool{}
	for i := range a.files {
		seen[a.files[i].path] = true
	}
	before := len(a.files)
	skipped := 0
	for _, root := range roots {
		root = filepath.Clean(root)
		ents, err := os.ReadDir(root)
		if err != nil {
			skipped++
			continue
		}
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(root, e.Name())
			if seen[p] {
				continue
			}
			seen[p] = true
			fi := statDirInfo(p)
			a.nextOrder++
			fi.order = a.nextOrder
			a.files = append(a.files, fi)
		}
	}
	if len(a.files) > before {
		a.bumpFiles()
	}
	a.confirmClear = false
	if len(a.files) > 0 {
		a.dropClearUndo()
	}
	a.applied, a.appliedAt, a.appliedCount = false, time.Time{}, 0
	if !a.hasAIStep() {
		a.preview()
	}
	a.status = fmt.Sprintf("已添加 %d 个文件夹", len(a.files)-before)
	if skipped > 0 {
		a.status += fmt.Sprintf("，%d 个目录读不到", skipped)
	}
}

func (a *app) addFolderDialog() {
	a.pickAndAdd(mygo.OpenDialogOptions{
		Parent:    a.win,
		Title:     "选择文件夹（加它直接里面的文件）",
		Directory: true,
	})
}

func (a *app) startAddFolderDialog() {
	a.startPickAndAdd(mygo.OpenDialogOptions{
		Parent:    a.win,
		Title:     "选择文件夹（加它直接里面的文件）",
		Directory: true,
	})
}

// pickAndAdd 是上面两个对话框的共同后半段:开对话框、加文件、收尾。
func (a *app) pickAndAdd(opts mygo.OpenDialogOptions) {
	a.busy = true
	a.update()
	paths, err := a.openDialog(opts)
	a.finishPickAndAdd(paths, err)
}

// startPickAndAdd 把对话框挪到后台:原生对话框自己会泵消息,
// 但 a.busy/a.status/a.files 只能在 UI 线程上写。
func (a *app) startPickAndAdd(opts mygo.OpenDialogOptions) {
	if a.busy {
		return
	}
	a.busy = true
	a.update()
	go func() {
		paths, err := a.openDialog(opts)
		a.onUI(func() { a.finishPickAndAdd(paths, err) })
	}()
}

func (a *app) finishPickAndAdd(paths []string, err error) {
	a.busy = false
	if err != nil {
		// 真错误和"用户按了取消"不是一回事:取消该安静收场,而选择器
		// 打不开/权限不足必须说出来——以前两者都落到 status="" 上,
		// 用户点了「添加文件…」什么都没发生,也不知道为什么。
		a.status = "选择文件失败：" + err.Error()
		a.update()
		return
	}
	if len(paths) == 0 {
		a.restoreStatusAfterCancel()
		return
	}
	a.addPaths(paths)
}

// exportCSV writes the sha256/dir/name/new_name list for external editing.
func (a *app) exportCSV() {
	a.busy = true
	a.update()
	out, err := a.saveDialog(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       "导出清单（CSV）",
		DefaultPath: "ncreamer-list.csv",
	})
	a.finishExportCSV(out, err)
}

func (a *app) startExportCSV() {
	if a.busy {
		return
	}
	a.busy = true
	a.update()
	go func() {
		out, err := a.saveDialog(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       "导出清单（CSV）",
			DefaultPath: "ncreamer-list.csv",
		})
		a.onUI(func() { a.finishExportCSV(out, err) })
	}()
}

func (a *app) finishExportCSV(out string, err error) {
	a.busy = false
	if err != nil {
		a.status = "导出清单失败：" + err.Error()
		a.update()
		return
	}
	if out == "" {
		a.restoreStatusAfterCancel()
		return
	}
	a.exportTo(out)
}

// exportTo writes the list CSV to path (the dialog's part stays above).
func (a *app) exportTo(path string) error {
	f, err := os.Create(path)
	if err != nil {
		a.status = "导出失败：" + err.Error()
		a.update()
		return err
	}
	defer f.Close()
	paths := make([]string, len(a.files))
	for i := range a.files {
		paths[i] = a.files[i].path
	}
	if err := core.ExportCSV(f, paths); err != nil {
		a.status = "导出失败：" + err.Error()
		a.update()
		return err
	}
	a.status = fmt.Sprintf("已导出 %d 行清单到 %s；改 new_name 列，再点「导入清单」", len(a.files), path)
	a.update()
	return nil
}

// importCSV reads an edited list back: files are located by sha256, and
// the table becomes the imported rename plan.
func (a *app) importCSV() {
	a.busy = true
	a.update()
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Parent: a.win,
		Title:  "导入清单（CSV）",
	})
	a.finishImportCSV(paths, err)
}

func (a *app) startImportCSV() {
	if a.busy {
		return
	}
	a.busy = true
	a.update()
	go func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  "导入清单（CSV）",
		})
		a.onUI(func() { a.finishImportCSV(paths, err) })
	}()
}

func (a *app) finishImportCSV(paths []string, err error) {
	a.busy = false
	if err != nil {
		a.status = "导入清单失败：" + err.Error()
		a.update()
		return
	}
	if len(paths) == 0 {
		a.restoreStatusAfterCancel()
		return
	}
	a.importFrom(paths[0])
}

// importFrom loads a list CSV as the current batch (dialog's part above).
func (a *app) importFrom(path string) (plan []core.RenameOp, errs []error) {
	plan, errs = core.ImportCSV(path)
	a.assignExtColors(a.currentTheme())
	a.ops = plan
	a.files = a.files[:0]
	// Imported rows lose their original folder grouping: group by directory
	// so a multi-directory list still reads as a tree.
	for _, op := range plan {
		fi := statFile(filepath.Join(op.Dir, op.OldName))
		fi.group = filepath.Base(op.Dir)
		a.nextOrder++
		fi.order = a.nextOrder
		a.files = append(a.files, fi)
	}
	// 导入的计划不是按步骤算出来的,而是表格里写好的:它就是当前计划,
	// 不该被判成"过期"——否则含 AI 步骤时导入完就点不了执行。
	// 必须写在重建 a.files 之后:快照记的是"这份计划属于哪份清单",
	// 拿导入前的清单记,一进来就被判成过期。
	a.bumpFiles()
	a.storePlan(plan, a.snapshotPlan())
	a.applied, a.appliedAt, a.appliedCount = false, time.Time{}, 0
	// 导入换掉的是整份清单:此时"撤回清空"会把用户刚导入的东西整批盖掉。
	a.dropClearUndo()
	a.status = fmt.Sprintf("已导入 %d 行，%d 个将更名", len(plan), countChanges(plan))
	if len(errs) > 0 {
		a.status += fmt.Sprintf("，%d 个有问题", len(errs))
	}
	a.update()
	return plan, errs
}
