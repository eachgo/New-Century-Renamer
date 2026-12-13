package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// RenameOp is the planned rename for one file plus any pipeline error.
type RenameOp struct {
	Dir     string `json:"dir"`
	OldName string `json:"old"`
	NewName string `json:"new"`
	Err     error  `json:"-"`
	ErrText string `json:"error,omitempty"`
	Applied bool   `json:"applied,omitempty"`
	// FP is the identity of the file this rename produced. Undo compares it
	// before moving anything back; entries from older journals have none and
	// are handled more conservatively (see UndoJournalReport).
	FP *Fingerprint `json:"fp,omitempty"`
}

// absDir makes a directory absolute so a journal written by one working
// directory stays valid when undo runs from another. The journal used to keep
// whatever the caller passed; "w1" then resolved against a different CWD at
// undo time and renamed an unrelated file.
func absDir(dir string) string {
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Clean(dir)
	}
	return abs
}

// RunPipeline applies the rule chain to every file, gathering errors
// per-file instead of aborting the batch (xTools' "check before apply").
func RunPipeline(rules []Rule, files []string) (plan []RenameOp, errs []error) {
	return RunPipelineProgress(rules, files, nil)
}

// RunPipelineProgress is RunPipeline with a progress callback for the AI
// prefetch phase: progress(done, total) is called as each model request
// finishes, from whichever goroutine ran it.
//
// The callback exists because the prefetch is the only part of a preview that
// can take minutes. Without it the GUI could only say "正在联网命名…" and spin
// — the user cannot tell a slow local model from a dead gateway, and "第 3/40"
// is the difference between waiting and killing the app.
func RunPipelineProgress(rules []Rule, files []string, aiProgress func(done, total int)) (plan []RenameOp, errs []error) {
	return RunPipelineProgressCtx(context.Background(), rules, files, aiProgress)
}

// RunPipelineProgressCtx is RunPipelineProgress with a context: canceling it
// stops the AI prefetch at the next opportunity, and the requests already in
// flight are dropped instead of waiting out their own timeout.
//
// The context only governs the network phase. Rule evaluation itself is pure
// CPU work on a list the caller already has, so there is nothing to cancel —
// and half-applying a rule chain would be worse than finishing it.
func RunPipelineProgressCtx(runCtx context.Context, rules []Rule, files []string, aiProgress func(done, total int)) (plan []RenameOp, errs []error) {
	metaCache := map[string]map[string]string{}
	counters := map[string]int{} // shared across files: seq group numbering

	// AI calls block on the network, often for seconds to minutes each. Doing
	// them one file at a time inside the main loop made a batch of N files take
	// N round-trips serially — the more files, the slower it felt. Prefetch all
	// (file, instruction) pairs concurrently first, then the loop just reads
	// the cache. The cache key must match ExpandVars' lookup: self + "\x00" +
	// instruction (no "AI:" prefix), or the placeholder would never resolve.
	// 参数不能叫 ctx:下面的循环体里本来就有一个 *Ctx 叫 ctx(变量上下文),
	// 撞名之后读代码的人会以为这里传的是那个东西。
	aiCache, aiErrs := prefetchAIProgressCtx(runCtx, rules, files, aiProgress)

	for i, f := range files {
		dir, name := filepath.Split(f)
		dir = absDir(dir)
		op := RenameOp{Dir: dir, OldName: name}
		cur := name
		ctx := &Ctx{
			Seq:      i + 1,
			Active:   true,
			Counters: counters,
			Vars:     func(key string) (string, bool) { v, ok := aiCache[key]; return v, ok },
		}
		needsMeta, needsAI := analyze(rules, name)
		if needsMeta {
			if m, ok := metaCache[f]; ok {
				ctx.Meta = m
			} else {
				m := ExtractMeta(f)
				metaCache[f] = m
				ctx.Meta = m
			}
		}
		if needsAI {
			if aiErr := aiErrs[f]; aiErr != nil {
				// Mark this file as failed so the preview shows it as a problem
				// and apply skips it — never rename it to a literal "<AI:…>"
				// placeholder or an empty fragment like a bare ".md".
				op.Err = aiErr
				op.NewName = name
				op.ErrText = op.Err.Error()
				errs = append(errs, aiErr)
				plan = append(plan, op)
				continue
			}
		}
		for ri, rule := range rules {
			next, err := applyRule(ctx, dir, cur, rule)
			if err != nil {
				op.Err = fmt.Errorf("规则 %d（%T）：%w", ri+1, rule, err)
				break
			}
			cur = next
		}
		if op.Err == nil && cur == "" {
			op.Err = fmt.Errorf("结果文件名为空")
		}
		if op.Err == nil && cur == name {
			cur = name
		}
		op.NewName = cur
		if op.Err != nil {
			op.ErrText = op.Err.Error()
			errs = append(errs, fmt.Errorf("%s: %w", f, op.Err))
		}
		plan = append(plan, op)
	}
	preflight(plan)
	return plan, errs
}

// aiConcurrency is how many model requests run at once during a batch. Local
// servers usually handle a few in parallel; too many can thrash a small model,
// so keep it modest and overridable.
// DefaultAIConcurrency 是"并发路数"留空时真正生效的值,理由同
// DefaultAITimeoutSeconds:设置面板的提示必须和实际行为同源。
const DefaultAIConcurrency = 4

const defaultAIConcurrency = DefaultAIConcurrency

// prefetchAI runs every needed AI request for the whole batch concurrently and
// returns the cache (key = self + "\x00" + instruction) plus per-file errors.
// A file is keyed by its path in aiErrs so the main loop can mark it failed.
func prefetchAI(rules []Rule, files []string) (cache map[string]string, aiErrs map[string]error) {
	return prefetchAIProgress(rules, files, nil)
}

// AICallCount reports how many model requests a run over these files would
// make, without making any. The GUI shows it before the user commits: a batch
// that turns into 300 round-trips should say so up front, not after ten
// minutes of waiting with no idea how long is left.
//
// It mirrors the job-building loop in prefetchAIProgress exactly, including
// the duplicate-key reservation — a file mentioned twice (same path, same
// instruction) is one request, and the estimate has to agree with the run or
// the number in the dialog is worse than no number.
func AICallCount(rules []Rule, files []string) int {
	return aiCallCount(rules, files, false)
}

// AICallCountUncached is AICallCount minus the questions whose answers are
// already memoized. The GUI shows “将调用 AI N 次（已缓存 M 次）”: the
// second number is the one that explains why a re-preview of an unchanged
// batch comes back instantly.
func AICallCountUncached(rules []Rule, files []string) int {
	return aiCallCount(rules, files, true)
}

func aiCallCount(rules []Rule, files []string, skipCached bool) int {
	base, _, model, _ := aiConfig()
	system := aiSystemPrompt()
	vision := aiVisionEnabled()
	seen := map[string]bool{}
	n := 0
	for _, f := range files {
		dir, name := filepath.Split(f)
		dir = absDir(dir)
		if _, needsAI := analyze(rules, name); !needsAI {
			continue
		}
		self := filepath.Join(dir, name)
		for _, instr := range aiInstructions(rules, name) {
			key := self + "\x00" + instr
			if seen[key] {
				continue
			}
			seen[key] = true
			if skipCached {
				if _, ok := aiCacheGet(aiCacheKey(self, instr, base, model, system, vision)); ok {
					continue
				}
			}
			n++
		}
	}
	return n
}

// prefetchAIProgress is prefetchAI with progress reporting: progress(done,
// total) runs once per finished request, total being the number of distinct
// (file, instruction) pairs queued.
//
// done is incremented even for skipped and failed requests: the point is "how
// much of the batch is behind us", not "how many succeeded" — a progress bar
// that stalls on a failing request is worse than no bar.
func prefetchAIProgress(rules []Rule, files []string, progress func(done, total int)) (cache map[string]string, aiErrs map[string]error) {
	return prefetchAIProgressCtx(context.Background(), rules, files, progress)
}

func prefetchAIProgressCtx(runCtx context.Context, rules []Rule, files []string, progress func(done, total int)) (cache map[string]string, aiErrs map[string]error) {
	cache = map[string]string{}
	aiErrs = map[string]error{}

	type job struct {
		file, instr, key string
	}
	var jobs []job
	for _, f := range files {
		dir, name := filepath.Split(f)
		dir = absDir(dir)
		if _, needsAI := analyze(rules, name); !needsAI {
			continue
		}
		self := filepath.Join(dir, name)
		for _, instr := range aiInstructions(rules, name) {
			key := self + "\x00" + instr
			if _, dup := cache[key]; dup {
				continue
			}
			cache[key] = "" // reserve so a duplicate key isn't queued twice
			jobs = append(jobs, job{file: f, instr: instr, key: key})
		}
	}
	if len(jobs) == 0 {
		return cache, aiErrs
	}

	conc := AIConcurrency()
	if conc < 1 {
		conc = 1
	}
	if conc > len(jobs) {
		conc = len(jobs)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, conc)
	total, done := len(jobs), 0
	// report must be called with mu held: it reads and advances done.
	report := func() {
		if progress == nil {
			return
		}
		done++
		progress(done, total)
	}
	// 缓存命中在同一个锁下直接回填:它不阻塞网络,没有理由排队等一个
	// 信号量名额。命中不进 aiErrs,也不删 cache 的预约值。
	base, _, model, _ := aiConfig()
	system := aiSystemPrompt()
	vision := aiVisionEnabled()
	var pending []job
	for _, j := range jobs {
		if v, ok := aiCacheGet(aiCacheKey(j.file, j.instr, base, model, system, vision)); ok {
			cache[j.key] = v
			mu.Lock()
			report()
			mu.Unlock()
			continue
		}
		pending = append(pending, j)
	}
	jobs = pending
	if len(jobs) == 0 {
		return cache, aiErrs
	}
	// Circuit breaker: once the server proves it's down (fatal error), stop
	// starting new requests. Without this a batch of N files waits on N doomed
	// round-trips to the same dead gateway — which is exactly the "server 502
	// but the app keeps waiting" symptom.
	var aborted int32
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			if atomic.LoadInt32(&aborted) != 0 {
				mu.Lock()
				aiErrs[j.file] = fmt.Errorf("%s：AI 已跳过（服务器无响应，批量已中止）", j.file)
				delete(cache, j.key)
				report()
				mu.Unlock()
				return
			}
			// 用户点了「停止」:还在排队的活直接放手,不用等网络。
			// 已经发出去的请求由 ctx 自己中断(aiGenerateCtx 用的是
			// NewRequestWithContext),这里只负责不再发新的。
			if runCtx.Err() != nil {
				mu.Lock()
				aiErrs[j.file] = fmt.Errorf("%s: AI: %w", j.file, errAICanceled)
				delete(cache, j.key)
				report()
				mu.Unlock()
				return
			}
			v, err := aiGenerateCtx(runCtx, j.file, j.instr)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				aiErrs[j.file] = fmt.Errorf("%s: AI: %w", j.file, err)
				delete(cache, j.key) // don't leave a false empty hit
				if isFatalAIError(err) {
					atomic.StoreInt32(&aborted, 1)
				}
				report()
				return
			}
			cache[j.key] = v
			report()
		}(j)
	}
	wg.Wait()
	return cache, aiErrs
}

// AIConcurrency is the batch concurrency; the GUI override wins, then
// NCREAMER_AI_CONCURRENCY, then the default. Cloud APIs rate-limit hard (use 1);
// a local model often serializes anyway, so 1~2 may beat a wide fan-out.
func AIConcurrency() int {
	if n := aiConcurrencySetting(); n > 0 {
		return n
	}
	if s := os.Getenv("NCREAMER_AI_CONCURRENCY"); s != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
			return n
		}
	}
	return defaultAIConcurrency
}

// applyRule runs one rule for one file, honoring the pipeline state: state
// steps (filter/scope) always run; other rules pass inactive files through
// and, with a scope set, act on the stem or the extension alone.
func applyRule(ctx *Ctx, dir, name string, rule Rule) (string, error) {
	if _, isState := rule.(stateRuleMarker); isState {
		return rule.Apply(ctx, dir, name)
	}
	if !ctx.Active {
		return name, nil
	}
	switch ctx.Scope {
	case "name":
		stem, ext := splitExt(name)
		s, err := rule.Apply(ctx, dir, stem)
		return s + ext, err
	case "ext":
		stem, ext := splitExt(name)
		e, err := rule.Apply(ctx, dir, strings.TrimPrefix(ext, "."))
		if err != nil {
			return name, err
		}
		if e == "" {
			return stem, nil
		}
		return stem + "." + e, nil
	}
	return rule.Apply(ctx, dir, name)
}

// preflight marks ops that would fail at apply time, so the user sees it
// in the preview instead of after a half-done batch: several files landing
// on the same new name, or an existing file already occupying the target.
func preflight(plan []RenameOp) {
	type target struct{ count, first int }
	targets := map[[2]string]target{}
	// 本批会腾出来的旧名字。目标恰好是其中之一时,冲突来自批内顺序,
	// 不是磁盘上真的有个外部同名文件。
	vacated := map[[2]string]bool{}
	for i := range plan {
		op := &plan[i]
		if op.Err != nil || op.OldName == op.NewName {
			continue
		}
		vacated[targetKey(op.Dir, op.OldName)] = true
		k := targetKey(op.Dir, op.NewName)
		t := targets[k]
		if t.count == 0 {
			t.first = i
		}
		t.count++
		targets[k] = t
	}
	for i := range plan {
		op := &plan[i]
		if op.Err != nil || op.OldName == op.NewName {
			continue
		}
		k := targetKey(op.Dir, op.NewName)
		if targets[k].count > 1 {
			op.Err = fmt.Errorf("新名字与其他 %d 个文件相同，批量执行会互相覆盖", targets[k].count-1)
			op.ErrText = op.Err.Error()
			continue
		}
		// "大小写/全角半角"这类改名在 Windows、macOS 上目标是同一个文件:
		// 只要目标路径指向源文件本身就不算冲突
		if samePathAsSource(op.Dir, op.OldName, op.NewName) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(op.Dir, op.NewName)); err == nil {
			if vacated[targetKey(op.Dir, op.NewName)] {
				// a→b、b→c 这种链:a→b 会看到 b 还在,但那正是本批另一条
				// 要腾出来的名字。报"目标已存在"会让人以为外面有同名文件。
				op.Err = fmt.Errorf("批内顺序冲突：%s 是本批另一条待更名文件的原名，请分批执行或调整步骤顺序", op.NewName)
			} else {
				op.Err = fmt.Errorf("目标已存在同名文件")
			}
			op.ErrText = op.Err.Error()
		}
	}
	// 名字本身是否合法(Windows 保留字符、结尾空格/点、保留设备名、控制
	// 字符、路径分隔符)。这些以前一条都没查:预览里绿油油一片,执行时
	// 要么在 Windows 上直接失败,要么更糟——被系统静默改名,于是日志里
	// 记的名字和磁盘上的对不上,撤销也退不回去。
	for i := range plan {
		op := &plan[i]
		if op.Err != nil || op.OldName == op.NewName {
			continue
		}
		if msg := CheckName(op.NewName); msg != "" {
			op.Err = errors.New(msg)
			op.ErrText = msg
			continue
		}
		if msg := fullPathError(op.Dir, op.NewName); msg != "" {
			op.Err = errors.New(msg)
			op.ErrText = msg
		}
	}
}

// targetKey is how preflight decides two planned paths are "the same file".
// Windows and macOS fold letter case, so one.txt→Same.txt and two.txt→same.txt
// land on one file there: comparing the raw strings marked both rows green and
// only apply noticed the collision. Case-only renames of a file onto itself are
// still allowed — samePathAsSource runs before the existence check.
func targetKey(dir, name string) [2]string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return [2]string{strings.ToLower(dir), strings.ToLower(name)}
	}
	return [2]string{dir, name}
}

// fullPathError reports why dir/name cannot be used as a path, or "".
//
// 单个名字合法不代表能落地:目录本身可能就有 300 个字符。Windows 的经典
// MAX_PATH 是 260 个字符(含结尾 NUL),没启用长路径支持时超出的改名要到
// os.Rename 才失败——预览全绿、执行才炸。这里提前拦下,并说清是"目录太深"
// 而不是名字非法。
func fullPathError(dir, name string) string {
	p := filepath.Join(dir, name)
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if runtime.GOOS == "windows" {
		if n := utf16Units(p); n > 259 {
			return fmt.Sprintf("整条路径太长（%d 个字符，Windows 经典上限 259）：请缩短目录层级，或启用系统长路径支持后再试", n)
		}
		return ""
	}
	limit := 4096
	if runtime.GOOS == "darwin" {
		limit = 1024 // macOS 的 PATH_MAX,比 Linux 小得多
	}
	if len(p) > limit {
		return fmt.Sprintf("整条路径太长（%d 字节，超过文件系统上限 %d）", len(p), limit)
	}
	return ""
}

// utf16Units counts UTF-16 code units, the unit Windows' path limit uses.
// 一个 BMP 之外的字符(emoji、部分生僻字)占两个单元,按 rune 数会低估。
func utf16Units(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func analyze(rules []Rule, _ string) (needsMeta, needsAI bool) {
	for _, r := range rules {
		if t, ok := r.(templateRule); ok {
			s := string(t)
			if containsVarPrefix(s, "META:") {
				needsMeta = true
			}
			if containsVarPrefix(s, "AI:") {
				needsAI = true
			}
		}
		if nr, ok := r.(nfoRule); ok {
			// nfoRule reads the folder's NFO itself, but if its template also
			// asks for <META:…> we still need the container metadata.
			if containsVarPrefix(nr.tpl, "META:") {
				needsMeta = true
			}
		}
		if rr, ok := r.(*replaceRule); ok {
			if containsVarPrefix(rr.new, "META:") {
				needsMeta = true
			}
			if containsVarPrefix(rr.new, "AI:") {
				needsAI = true
			}
		}
	}
	return
}

func containsVarPrefix(s, prefix string) bool {
	return len(s) >= len("<"+prefix+">")-2 &&
		(indexAny(s, "<"+prefix) >= 0)
}

func indexAny(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// aiInstructions extracts the distinct <AI:...> instructions used by rules.
func aiInstructions(rules []Rule, _ string) []string {
	seen := map[string]bool{}
	var out []string
	collect := func(s string) {
		rest := s
		for {
			i := indexAny(rest, "<AI:")
			if i < 0 {
				return
			}
			rest = rest[i+4:]
			j := indexByte(rest, '>')
			if j < 0 {
				return
			}
			instr := rest[:j]
			if !seen[instr] {
				seen[instr] = true
				out = append(out, instr)
			}
			rest = rest[j:]
		}
	}
	for _, r := range rules {
		if t, ok := r.(templateRule); ok {
			collect(string(t))
		}
		if rr, ok := r.(*replaceRule); ok {
			collect(rr.new)
		}
	}
	return out
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

// ApplyPlan performs the renames and writes an undo journal.
func ApplyPlan(plan []RenameOp, journal string) error {
	return ApplyPlanProgress(plan, journal, nil)
}

// ApplyReport 是"这一轮执行真的发生了什么"的计数,由执行函数自己在
// os.Rename 成功的那一刻数出来。
//
// 界面以前是回头遍历 plan 看 op.Applied 来统计的。那是个可变状态:
// 只要有任何一条路径在不清零的情况下把 Applied 留下来(重入、外部改
// plan、将来新加的提前 return),底栏就会把没改的文件算进成功,而行里
// 写着失败——同一次批量既成功又失败。计数交给执行者当场数,物理上
// 不可能和磁盘上发生的事不一致。
type ApplyReport struct {
	Renamed   int // 这一轮 os.Rename 真的成功了
	Failed    int // 这一轮试过但失败了(目标已存在、rename 报错)
	Skipped   int // 进来就带着上一轮的错误,这一轮没试
	Unchanged int // 新旧名字一样,不需要动
	// Ops 是这一轮真正改成的那些更名,按执行顺序。
	//
	// core 不再往 stdout 打印"* old => new":那是 CLI 的界面,不是
	// 改名引擎的输出。GUI 把 stdout 当垃圾、CLI 的 -json 得把它静音,
	// 两边都在为一句进度行打补丁。现在由调用方决定怎么呈现——CLI 拿
	// 这份 Ops 打文本,GUI 不看它。
	Ops []RenameOp
}

// ApplyPlanProgress is ApplyPlan with a progress callback: it is called once
// per file, with done counting every file looked at and total the length of
// the plan, so a UI can show how far along a long batch is. A nil progress
// behaves exactly like ApplyPlan.
func ApplyPlanProgress(plan []RenameOp, journal string, progress func(done, total int)) error {
	_, err := ApplyPlanReport(plan, journal, progress)
	return err
}

// ApplyPlanReport is ApplyPlanProgress that also returns the per-outcome
// counts measured at the point of the rename, for UIs that must report
// exactly what happened.
func ApplyPlanReport(plan []RenameOp, journal string, progress func(done, total int)) (ApplyReport, error) {
	var rep ApplyReport
	var ops []RenameOp
	journaling := journal != ""
	// 目录改名必须从深到浅:先把 a/b/c 改成 a/b/z,再把 a/b 改成 a/y,
	// 否则第二条用的是已经失效的旧路径。文件之间没有这种依赖,但按同一
	// 规则排一次不会改变它们的语义(同一目录下的相对顺序保持稳定)。
	order := planOrder(plan)
	for k, i := range order {
		if progress != nil {
			progress(k, len(plan))
		}
		op := &plan[i]
		// 目录写成绝对路径:撤销时从哪个工作目录启动都还原到同一个地方。
		// 旧版日志里的相对 dir 仍按老办法解析(见 UndoJournalReport)。
		op.Dir = absDir(op.Dir)
		// Applied 说的是"这一轮真的把它改了",不是"以前改过"。不清的话,
		// 上一轮成功、这一轮被跳过或失败的项会同时带着 Applied=true 和
		// Err!=nil,界面按 Applied 优先统计就把它算进"成功",而行里写着
		// "失败"——同一个文件,一处说成功、一处说失败。
		op.Applied = false
		if op.Err != nil {
			rep.Skipped++
			continue
		}
		if op.OldName == op.NewName {
			rep.Unchanged++
			continue
		}
		// 第二道校验:preflight 已经查过一遍,但执行是真正动磁盘的那一步,
		// 不能指望调用方一定先跑过 preflight。plan 可以是手搓的(CLI 的
		// --dry-run 之外还有测试、脚本),漏掉这一层就等于把 Windows 的
		// 静默改名直接交给用户。
		if msg := CheckName(op.NewName); msg != "" {
			op.Err = errors.New(msg)
			op.ErrText = msg
			rep.Failed++
			continue
		}
		old := filepath.Join(op.Dir, op.OldName)
		new := filepath.Join(op.Dir, op.NewName)
		self := samePathAsSource(op.Dir, op.OldName, op.NewName)
		if !self {
			if _, err := os.Lstat(new); err == nil {
				// 只报文件名,不报绝对路径:界面上一行放不下整条路径,
				// 省略号会从右边吃掉——被截掉的恰好是文件名本身,
				// 于是错误等于没写。
				op.Err = fmt.Errorf("目标已存在同名文件：%s", op.NewName)
				op.ErrText = op.Err.Error()
				rep.Failed++
				continue
			}
		}
		if err := rename(old, new, self); err != nil {
			op.Err = err
			op.ErrText = err.Error()
			rep.Failed++
			continue
		}
		if fp, err := fingerprintFile(new); err == nil {
			op.FP = &fp
		}
		op.Applied = true
		rep.Renamed++
		ops = append(ops, *op)
		// 每成功一个就先写一条增量日志。整批日志要到循环结束才写,程序
		// 中途被杀时这几个文件否则就再没有可撤销的记录了。
		if journaling {
			if err := appendJournalOp(journal, *op); err != nil {
				op.Err = fmt.Errorf("撤销日志写不进去，已停止后续更名：%w", err)
				op.ErrText = op.Err.Error()
				return rep, op.Err
			}
		}
	}
	if progress != nil {
		progress(len(plan), len(plan))
	}
	// 调用方要的那份"到底改了哪几个"在每一条出口上都得在。
	rep.Ops = ops
	// 只有真的改了东西才写日志。全失败时照常写会覆盖上一批的撤销记录,
	// 用户既被"成功 0 失败 7"之外什么也没发生安抚,又失去了唯一的退路。
	if len(ops) == 0 {
		return rep, nil
	}
	if !journaling {
		return rep, nil
	}
	if err := WriteJournal(journal, ops); err != nil {
		return rep, err
	}
	// 整批日志已经完整落盘,增量记录可以退了。删不掉也不影响正确性:
	// readTopJournal 会发现它是主日志的子集,直接忽略并清理。
	_ = os.Remove(journalPartialPath(journal))
	return rep, nil
}

// planOrder returns the indexes of plan in the order they must be applied:
// deeper paths first, so renaming a parent never invalidates a child's path
// that is still to be renamed.
//
// 稳定排序:同一深度的项保持调用方给的顺序。批量更名的结果要可复现,
// 而"同一深度的两个文件谁先谁后"没有语义差别——那就别让排序把它打乱。
func planOrder(plan []RenameOp) []int {
	idx := make([]int, len(plan))
	for i := range idx {
		idx[i] = i
	}
	depth := func(i int) int {
		return strings.Count(filepath.Clean(filepath.Join(plan[i].Dir, plan[i].OldName)), string(filepath.Separator))
	}
	sort.SliceStable(idx, func(x, y int) bool {
		return depth(idx[x]) > depth(idx[y])
	})
	return idx
}

// IsDirPath reports whether p is a directory on disk. Used to keep a folder
// rename from being mixed into a batch of file renames: a folder and its
// files share a path prefix, and renaming the folder mid-batch breaks every
// file path computed after it.
func IsDirPath(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// samePathAsSource reports whether dir/newName is the very file at
// dir/oldName, which happens when a rename only changes letter case or
// other characters a case-insensitive volume folds together.
func samePathAsSource(dir, oldName, newName string) bool {
	if oldName == newName {
		return true
	}
	a, err1 := os.Stat(filepath.Join(dir, oldName))
	b, err2 := os.Stat(filepath.Join(dir, newName))
	if err1 != nil || err2 != nil {
		return false
	}
	return os.SameFile(a, b)
}

// rename moves old to new; when they are the same file spelled differently
// (case-only rename on a case-insensitive volume) it goes through a
// temporary name, as the two names collide for the OS otherwise.
func rename(old, new string, self bool) error {
	if !self {
		return os.Rename(old, new)
	}
	// 不再无条件覆盖 new+".ncreamer-tmp":那个名字可能正好是用户的文件。
	// 换成一个确定不存在的名字;全都撞上就报错,让调用方看到而不是悄悄
	// 吃掉别人的文件。
	tmp, err := freeTempName(new)
	if err != nil {
		return err
	}
	if err := os.Rename(old, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, new); err != nil {
		// 尽量还原。但要还原到 old 也得先确认它此刻是空的:否则另一次
		// 改名(或用户)刚占了它,这里再覆盖一次就是第二个数据丢失点。
		if _, statErr := os.Lstat(old); statErr != nil {
			os.Rename(tmp, old)
		} else {
			return fmt.Errorf("%w（文件现在叫 %s）", err, tmp)
		}
		return err
	}
	return nil
}

// freeTempName returns a name next to target that does not exist yet. The
// suffix is ours, but the directory is the user's: any candidate can already
// be a real file.
func freeTempName(target string) (string, error) {
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("%s.ncreamer-tmp-%d", target, i)
		if _, err := os.Lstat(name); os.IsNotExist(err) {
			return name, nil
		}
	}
	return "", fmt.Errorf("找不到可用的中转文件名（%s.ncreamer-tmp-* 都已被占用）", target)
}
