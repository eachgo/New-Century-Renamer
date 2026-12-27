package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ncreamer/core"
)

// fileInfo is one file in the list, with the facts the table shows.
type fileInfo struct {
	path     string
	size     int64
	modTime  time.Time
	typ      string // by extension
	realType string // sniffed from content; differs → warning chip
	// group keys the file to a tree node when it was dragged in as part of a
	// folder; the tree header shows the folder's name. Empty = a loose file
	// added on its own (shown without a group header).
	group string
	// order is the position the file had when it entered the list. It outlives
	// sorting and dragging, which is what makes "按添加顺序" a way back instead
	// of a one-way trip: after sorting by size there is nothing else left to
	// reconstruct the order the user built the batch in.
	order int
	// isDir marks a folder that is itself the rename target. Folders and
	// files cannot share a batch: renaming a folder invalidates every path
	// under it, so a mixed list would silently rename the wrong things (or
	// fail halfway). The list refuses to mix them.
	isDir bool
}

// statDirInfo 是目录版本的 statFile。目录没有"类型/内容嗅探",那些列
// 留空;大小与修改时间照常读——用户排序时看的就是它们。
func statDirInfo(p string) fileInfo {
	fi := fileInfo{path: p, isDir: true, typ: "文件夹"}
	if st, err := os.Stat(p); err == nil {
		fi.size, fi.modTime = st.Size(), st.ModTime()
	}
	return fi
}

// listModeMismatch reports why adding entries of isDir would mix folder
// renames with file renames, or "" when the list is (still) consistent.
func listModeMismatch(existing []fileInfo, isDir bool) string {
	for i := range existing {
		if existing[i].isDir != isDir {
			if isDir {
				return "清单里已经有文件了。文件夹和文件不能在同一批里改名——目录改名会让里面每一条路径失效。先清空列表，或单独排一批文件夹。"
			}
			return "清单里已经有文件夹了。文件夹和文件不能在同一批里改名。先清空列表，或单独排一批文件。"
		}
	}
	return ""
}

// filepathSplitName splits a bare file name into stem and ".ext", sharing
// core.SplitExt so the extension pill in the file list always matches what
// scope=ext and scope=name act on.
func filepathSplitName(name string) (stem, ext string) {
	return core.SplitExt(name)
}

func statFile(p string) fileInfo {
	fi := fileInfo{path: p}
	if st, err := os.Stat(p); err == nil {
		fi.size, fi.modTime = st.Size(), st.ModTime()
	}
	fi.typ = detectType(p)
	fi.realType = sniffMagic(p)
	return fi
}

// listRow is one row of the file list. A group header is its own row, so a
// group of n files takes n+1 rows; this is what keeps the sticky header from
// covering the first file of its group.
type listRow struct {
	header bool
	file   int    // index into a.files, valid when !header
	group  string // group name, valid when header
	count  int    // files in this group, valid when header
}

// buildRows expands a.files into header rows plus file rows.
func buildRows(files []fileInfo) []listRow {
	rows := make([]listRow, 0, len(files)+4)
	for i := range files {
		g := files[i].group
		if g != "" && (i == 0 || files[i-1].group != g) {
			n := 0
			for j := range files {
				if files[j].group == g {
					n++
				}
			}
			rows = append(rows, listRow{header: true, group: g, count: n})
		}
		rows = append(rows, listRow{file: i})
	}
	return rows
}

// sortLabel is what the toolbar's sort button says. The order the files were
// added in has no key to name, so it reads as "添加顺序" rather than "不排序":
// "不排序" suggests the list has no order, when in fact it has the one the
// user built by adding files.
func sortLabel(by string, desc bool) string {
	var s string
	switch by {
	case "name":
		s = "按名称"
	case "date":
		s = "按修改时间"
	case "size":
		s = "按大小"
	default:
		return "添加顺序"
	}
	if desc {
		s += " ↓"
	}
	return s
}

// rowFileIndex turns a list row index into an index into a.files. Header rows
// have no file, so they report false — a drag that starts on a header is not a
// drag of anything.
func rowFileIndex(rows []listRow, ri int) (int, bool) {
	if ri < 0 || ri >= len(rows) || rows[ri].header {
		return 0, false
	}
	return rows[ri].file, true
}

// reorderTarget decides whether a drag means anything, and what it means:
// from is the a.files index being moved, dest the index it goes before.
//
// The list hands over row indexes (headers included) and a drop point that may
// sit on a header; neither is a file index, and both can name a place the move
// must not happen. Rather than compute a maybe-correct move in the callback,
// the whole decision lives here so it can be tested without a pointer: refuse
// multi-row drags (the number is one file's identity), refuse drops onto a
// header (that is another folder's territory), and refuse moves that leave the
// file's own group — the group header only appears where the group changes, so
// crossing groups interleaves two folders and grows a header per file.
func reorderTarget(files []fileInfo, rows []listRow, moved []int, to int) (from, dest int, ok bool) {
	if len(moved) != 1 {
		return 0, 0, false
	}
	from, ok = rowFileIndex(rows, moved[0])
	if !ok {
		return 0, 0, false
	}
	dest = len(files)
	if to >= 0 && to < len(rows) {
		if rows[to].header {
			return 0, 0, false
		}
		dest = rows[to].file
	}
	lo, hi := groupSpan(files, from)
	if dest < lo || dest > hi {
		return 0, 0, false
	}
	if dest == from || dest == from+1 {
		return 0, 0, false
	}
	return from, dest, true
}

// groupSpan is the range of a.files that holds one contiguous run of the same
// group, the run that index i belongs to. Files added on their own (no group)
// are each their own run: dragging one loose file past another would otherwise
// silently reshuffle a block the user never grouped.
func groupSpan(files []fileInfo, i int) (lo, hi int) {
	if i < 0 || i >= len(files) {
		return 0, 0
	}
	g := files[i].group
	if g == "" {
		return i, i + 1
	}
	lo = i
	for lo > 0 && files[lo-1].group == g {
		lo--
	}
	hi = i + 1
	for hi < len(files) && files[hi].group == g {
		hi++
	}
	return lo, hi
}

// naturalLess compares two names the way a person reads them: "第2话" before
// "第10话". A byte comparison puts "10" before "2", which on a list of numbered
// episodes looks like the sort did nothing.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		ad, bd := isDigit(a[0]), isDigit(b[0])
		if ad && bd {
			// Compare the whole digit runs as numbers: strip leading zeros,
			// then the longer run is the larger number.
			an, bn := a, b
			for len(an) > 0 && isDigit(an[0]) {
				an = an[1:]
			}
			for len(bn) > 0 && isDigit(bn[0]) {
				bn = bn[1:]
			}
			ar, br := a[:len(a)-len(an)], b[:len(b)-len(bn)]
			at, bt := strings.TrimLeft(ar, "0"), strings.TrimLeft(br, "0")
			if len(at) != len(bt) {
				return len(at) < len(bt)
			}
			if at != bt {
				return at < bt
			}
			a, b = an, bn
			continue
		}
		// Case-insensitive at the byte level is wrong for non-ASCII, so only
		// fold ASCII letters; everything else compares as-is.
		ac, bc := a[0], b[0]
		if 'A' <= ac && ac <= 'Z' {
			ac += 'a' - 'A'
		}
		if 'A' <= bc && bc <= 'Z' {
			bc += 'a' - 'A'
		}
		if ac != bc {
			return ac < bc
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// sortFiles orders the list by by ("name"/"date"/"size"), or restores the
// order the files were added in when by is "".
//
// Sorting happens *within* each run of the same group, not across the whole
// list: the group headers only appear where the group changes, so a global
// sort would interleave two folders and grow a header for every file. What the
// user asked for is "the files in this folder, by name", and that is what this
// does.
func sortFiles(files []fileInfo, by string, desc bool) {
	// Every branch falls back to order, so equal keys keep a stable, meaningful
	// sequence instead of whatever the sort happened to do with them.
	less := func(x, y fileInfo) bool {
		switch by {
		case "name":
			nx, ny := filepath.Base(x.path), filepath.Base(y.path)
			if nx == ny {
				return x.order < y.order
			}
			if desc {
				return naturalLess(ny, nx)
			}
			return naturalLess(nx, ny)
		case "date":
			if x.modTime.Equal(y.modTime) {
				return x.order < y.order
			}
			if desc {
				return y.modTime.Before(x.modTime)
			}
			return x.modTime.Before(y.modTime)
		case "size":
			if x.size == y.size {
				return x.order < y.order
			}
			if desc {
				return y.size < x.size
			}
			return x.size < y.size
		}
		return x.order < y.order
	}
	// Walk the contiguous runs of one group and sort each on its own.
	for start := 0; start < len(files); {
		g := files[start].group
		end := start + 1
		for end < len(files) && files[end].group == g {
			end++
		}
		block := files[start:end]
		sort.SliceStable(block, func(i, j int) bool { return less(block[i], block[j]) })
		start = end
	}
}

// moveFile moves the file at index from so it sits just before index before
// (len(files) = to the end), keeping the moved file's neighbours in order.
func moveFile(files []fileInfo, from, before int) []fileInfo {
	if from < 0 || from >= len(files) || before < 0 || before > len(files) || from == before || from+1 == before {
		return files
	}
	f := files[from]
	rest := make([]fileInfo, 0, len(files))
	rest = append(rest, files[:from]...)
	rest = append(rest, files[from+1:]...)
	if before > from {
		before--
	}
	rest = append(rest, fileInfo{})
	copy(rest[before+1:], rest[before:])
	rest[before] = f
	return rest
}

// statFileKeepGroup 与 statFile 相同,但保留原分组。
// 执行/回滚后重建 fileInfo 时如果丢掉 group,列表会进入"有的文件有组名、
// 有的没有"的混合状态,而分组头判定是"组名非空且与上一行不同"——
// 于是空组名与组名的交界处凭空多出一个组头,每个组头还会吞掉一行。
func statFileKeepGroup(p, group string) fileInfo {
	fi := statFile(p)
	fi.group = group
	return fi
}

// detectType gives the 识别类型 column: the format by extension, plus a
// note when we can read metadata out of it.
//
// 以前这里自带一份 labels map,和 sniffMagic 的大写英文、extCategory 的
// 中文类别各说各话:同一个 .m4a 在标签里叫「MP4 音频」、在嗅探里叫
// 「MP4」,加一种格式要改三处。现在标签全部来自 formatTable,
// 这里只负责"扩展名 → 标签 + 元数据后缀"。
func detectType(path string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return "无扩展名"
	}
	label := formatLabel(ext)
	if m := core.ExtractMeta(path); m != nil {
		if _, has := m["title"]; has {
			label += " ·含元数据"
		}
	}
	return label
}

func humanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	f := float64(n)
	for _, u := range units {
		f /= 1024
		if f < 1024 {
			return fmt.Sprintf("%.1f %s", math.Round(f*10)/10, u)
		}
	}
	return fmt.Sprintf("%.1f PB", f/1024)
}

// removeFile 把第 i 个文件从清单里拿掉。这是"清空列表"的单文件版本:
// 拖进 200 个文件、只有 3 个不想改时,以前唯一的办法是整表清空重来。
//
// a.files 与 a.ops 是按下标对齐的两个切片(ops[i] 永远是 files[i] 的预览
// 结果),所以两边必须一起删,否则预览会整体错位一行——那比不删更糟。
func (a *app) removeFile(i int) {
	if i < 0 || i >= len(a.files) {
		return
	}
	a.files = append(a.files[:i], a.files[i+1:]...)
	if i < len(a.ops) {
		a.ops = append(a.ops[:i], a.ops[i+1:]...)
	}
	// 少了一行,后面每一行的座位都往前挪了:旧计划从这里开始整体错位。
	a.bumpFiles()
	// 选中位置跟着收缩,别指到不存在的行上
	if n := len(buildRows(a.files)); a.fileSel >= n {
		a.fileSel = n - 1
	}
	a.applied, a.appliedAt, a.appliedCount = false, time.Time{}, 0
	if len(a.files) == 0 {
		a.ops = nil
		a.storePlan(nil, a.snapshotPlan())
		a.status = ""
		return
	}
	// 删完重算:新名字可能依赖序号、分组计数这类"上下文",
	// 只删一行也可能让后面每一行的预览都变。
	a.preview()
}

// removeChosenFiles 移除当前选中的文件(Delete 键与右键菜单都走这里)。
func (a *app) removeChosenFiles() {
	if a.fileSel < 0 {
		return
	}
	a.removeFile(a.rowFile(a.fileSel))
}

// rowFile 把列表行下标换成 a.files 下标。列表里除了文件卡还有分组头,
// 两者混在同一个 rows 序列里,所以行号不能直接当文件号用。
func (a *app) rowFile(ri int) int {
	rows := buildRows(a.files)
	if ri < 0 || ri >= len(rows) || rows[ri].header {
		return -1
	}
	return rows[ri].file
}

// newNameFor 返回第 i 个文件的预览新名字;没有预览结果时返回空串
// (右键菜单用它判断"复制新名字"要不要可点)。
func newNameFor(a *app, i int) string {
	if i < 0 || i >= len(a.ops) {
		return ""
	}
	return a.ops[i].NewName
}
