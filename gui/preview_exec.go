package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ncreamer/core"
)

// planMatches reports whether the plan installed right now is still the one
// a snapshot was taken from. Long jobs use it before writing their outcome
// back: results computed for a different file list must not be installed.
func (a *app) planMatches(snap planSnapshot) bool {
	return a.planGen == snap.gen && a.planKey == snap.key
}

// filesMatch reports whether the file list is still the one a snapshot was
// taken from, regardless of which plan is installed.
func (a *app) filesMatch(snap planSnapshot) bool {
	return a.filesGen == snap.gen && a.filesSignature() == snap.key
}

// filesSignature is a digest of the ordered path list. The plan gate compares
// it with the one a plan was computed from, so a reorder with the same count —
// or swapping one file for another — invalidates the old plan.
func (a *app) filesSignature() string {
	// 按 filesGen 缓存:planStale() 一帧里会被问好几次(底栏、主按钮、
	// 右栏),每次重算 SHA-256 在大清单下就是白白烧掉的 CPU 与分配。
	//
	// 但代际号不能是唯一凭据。filesGen 是"记得去 bump 的人"维护的,
	// 漏一次(bumpFiles 加在新路径上、或者排序换了实现)缓存就会把过期
	// 计划说成新鲜的——而这里的结论决定"执行更名"能不能按。所以除了
	// 代际号,还要比一次"首尾路径 + 长度"这个极便宜的指纹:它对重排、
	// 等量替换都敏感,代价是两次字符串比较,不碰 SHA-256。
	if a.filesSigValid && a.filesSigGen == a.filesGen && a.filesFingerprint() == a.filesSigFp {
		return a.filesSig
	}
	h := sha256.New()
	for i := range a.files {
		h.Write([]byte(a.files[i].path))
		h.Write([]byte{0})
	}
	a.filesSig = hex.EncodeToString(h.Sum(nil))
	a.filesSigGen = a.filesGen
	a.filesSigFp = a.filesFingerprint()
	a.filesSigValid = true
	return a.filesSig
}

// filesFingerprint 是清单的廉价指纹:长度 + 首路径 + 尾路径 + 中间一项。
//
// 它不追求密码学强度——真正的摘要仍然是上面那个 SHA-256。它只用来
// 判断"缓存还能不能信":重排会让首尾互换,等量替换会换掉中间那一项。
func (a *app) filesFingerprint() string {
	n := len(a.files)
	if n == 0 {
		return "0"
	}
	last := n - 1
	mid := n / 2
	return strconv.Itoa(n) + "|" + a.files[0].path + "|" + a.files[last].path + "|" + a.files[mid].path
}

// planSnapshot is what a plan belongs to: the file-list generation and digest,
// plus the step spec. It is captured when the computation starts, never when
// it finishes, so a slow AI preview cannot label its result as "current".
type planSnapshot struct {
	gen  int
	key  string
	spec string
}

func (a *app) snapshotPlan() planSnapshot {
	return planSnapshot{gen: a.filesGen, key: a.filesSignature(), spec: a.specKey()}
}

// storePlan installs a finished plan together with the snapshot it came from.
func (a *app) storePlan(ops []core.RenameOp, snap planSnapshot) {
	a.ops = ops
	a.planGen, a.planKey, a.planSpec = snap.gen, snap.key, snap.spec
}

// stepSpecs renders the task steps to CLI rule specs (with any filters).
func (a *app) stepSpecs() []string {
	var out []string
	for i := range a.steps {
		if s := a.steps[i].fullSpec(); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// specKey 是"当前这套步骤"的指纹,用来判断计划是否过期。
//
// 用 \x00 拼接而不是直接连:两步各自写成 "A|B" 与 "A" + "|B" 时,连起来
// 是同一个字符串,而它们是两条不同的管道。NUL 不会出现在规则文本里。
//
// 每一步都带上下标,空步骤也算一步。只拼 fullSpec 会漏掉"加了一条还没
// 填的步骤":它的 spec 是空串,被 stepSpecs 跳过,指纹完全不变,于是
// 标题已经是「任务步骤（2）」、底栏还写着「1 步已排好」,而且实时预览
// 也不重算——用户以为新加的那一步被吞了。加了下标之后,任何增删/重排/
// 参数改动都会换指纹。
func (a *app) specKey() string {
	parts := make([]string, len(a.steps))
	for i := range a.steps {
		parts[i] = strconv.Itoa(i) + ":" + a.steps[i].fullSpec()
	}
	return strings.Join(parts, "\x00")
}

// planStale 报"现在这份 a.ops 是不是按过期的步骤/文件清单算出来的"。
//
// 只在有 AI 步骤时可能为真:没有 AI 的改动会立刻触发 preview(),a.ops 与
// spec 天然同步;含 <AI:> 的那一路为了不联网被跳过,计划就停在旧 spec 上。
// 此时"执行更名"必须置灰——否则按下去执行的是改之前的计划,行里显示的
// 新名字也不是当前步骤的结果。
//
// 文件数也要比:含 AI 时往清单里加文件同样不重算(addPaths 只在没有 AI 步骤
// 时才 preview),计划就只覆盖老的那几个,而列表已经多出一行没有新名字的
// 文件。只比 spec 的话,这种情况会被当成"计划没问题"。
func (a *app) planStale() bool {
	return a.planStaleWhy() != ""
}

// planStaleWhy 说清"计划为什么过期",空串表示没过期。
//
// 分开报是为了底栏那句话能对着真正变了的东西说:改了模板却说"加了文件",
// 用户会去翻文件清单,而那里什么都没变。
func (a *app) planStaleWhy() string {
	// 没有要执行的变更时,"计划是否过期"没有意义:主按钮本来就是灰的。
	if !a.hasChanges() {
		return ""
	}
	// planSpec 为空 = 还没按任何步骤算过(刚加进 AI 步骤、还没点过预览)。
	// 那不是"计划过期",是"还没有计划":底栏已经写着"含 AI 步骤,点预览"。
	// 把它算成过期的话,刚排好步骤就冒出一句"计划还是旧的",而根本没有旧计划。
	if a.planSpec == "" {
		return ""
	}
	if a.planSpec != a.specKey() {
		return "步骤改了，计划还是旧的"
	}
	// 只比数量会漏掉重排和等量替换:文件数没变,但第 i 份计划已经不属于
	// 第 i 个文件了。代际号 + 有序路径摘要才能把这两种情况都挡住。
	if a.planGen != a.filesGen || a.planKey != a.filesSignature() {
		return "文件变了，计划还是旧的"
	}
	return ""
}

// previewAsync runs the pipeline off the UI thread, because AI steps block on
// the network for as long as the model takes (often tens of seconds). Doing
// this synchronously in the click handler froze the window with no feedback;
// now the UI shows a spinner while we wait. apply/undo follow the same shape.
func (a *app) previewAsync() {
	if a.busy {
		return
	}
	// 状态先在 UI 线程上立起来,再开后台。点击一返回就是忙碌态,不会出现
	// "刚点完还显示空闲"的窗口(测试与真实用户都看得见这个窗口)。
	a.busy = true
	a.busyAI = true
	a.busyStart = time.Now()
	a.status = "正在联网命名，模型思考中…"
	a.setAIProgress(0, 0)
	// 取消句柄要在起后台之前就备好:用户可能在第一个请求还没发出去时
	// 就点停止,那时候 aiCancel 必须是有效的。
	runCtx, cancel := context.WithCancel(context.Background())
	a.aiCancel = cancel
	// 快照在"开局"这一刻取:节奏慢的模型可能跑几十秒,期间步骤或文件
	// 清单都可能被改。完成时再取快照,会把一份按旧输入算的结果标成最新。
	snap := a.snapshotPlan()
	specs := a.stepSpecs()
	paths := a.paths()
	a.update()
	// Tick the UI once a second so the wait shows live elapsed seconds instead of
	// a frozen spinner. The user can tell it's working, not hung.
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				a.update()
			}
		}
	}()
	go func() {
		out := a.computePreview(runCtx, specs, paths, a.aiPrefetchHook(true))
		// 收尾整个回到 UI 线程:busy/status/ops 全是界面状态,worker 只交结果。
		a.onUI(func() {
			close(stop)
			cancel()
			a.aiCancel = nil
			a.busy = false
			a.busyAI = false
			a.setAIProgress(0, 0)
			a.commitPreview(out, snap)
			a.update()
		})
	}()
}

// aiPrefetchHook turns the prefetch progress into status-bar updates. The
// callback runs on a worker goroutine, so it must not touch the UI tree: it
// records the numbers and asks for a repaint, which is all Window.Update does
// (it posts to the main thread).
func (a *app) aiPrefetchHook(enabled bool) func(done, total int) {
	if !enabled {
		return nil
	}
	return func(done, total int) {
		a.setAIProgress(done, total)
		a.update()
	}
}

// setAIProgress records how far the AI prefetch has got. Called from whichever
// worker goroutine finished a request, so it takes the lock; the status bar
// reads it on the UI thread through aiProgress.
func (a *app) setAIProgress(done, total int) {
	a.aiMu.Lock()
	a.aiDone, a.aiTotal = done, total
	a.aiMu.Unlock()
}

// aiProgress is the prefetch progress as the status bar should show it.
func (a *app) aiProgress() (done, total int) {
	a.aiMu.Lock()
	defer a.aiMu.Unlock()
	return a.aiDone, a.aiTotal
}

func (a *app) preview() { a.previewSync(false) }

// previewNetwork 是显式「预览（AI 联网命名）」的同步入口:只有它允许
// 预览路径调用远端模型。它给测试与无窗口路径用;窗口里走 previewAsync。
func (a *app) previewNetwork(withProgress bool) {
	a.previewRun(context.Background(), true, withProgress)
}

// stopAI 是「停止」按钮:放开还没发出去的请求,并把底栏从"模型思考中"
// 换成人话。已经发出去的那几个会以取消错误返回,由 previewRun 收尾。
func (a *app) stopAI() {
	if a.aiCancel == nil {
		return
	}
	a.aiCancel()
	a.status = "已停止联网命名"
	a.update()
}

// stepForSpec maps a 1-based rule number from core.ParseRules back to the
// step it came from.
//
// 两个序号不是一回事:stepSpecs() 会跳过 spec 为空白的步骤(比如一个刚
// 加进来、还没选类型的),所以"规则 3"可能是列表里的第 5 步。core 报的
// 是规则号,用户在列表里数的是步骤号——直接把 core 的原文摆出来,他会
// 对着第 3 步发呆,而真正出问题的是第 5 步。
func (a *app) stepForSpec(n int) (int, bool) {
	if n <= 0 {
		return 0, false
	}
	seen := 0
	for i := range a.steps {
		if a.steps[i].fullSpec() == "" {
			continue
		}
		seen++
		if seen == n {
			return i, true
		}
	}
	return 0, false
}

// aiCallCount 是这次执行会发出的 AI 请求数。规则解析失败时返回 0:
// 那种情况下执行按钮本来就是灰的,不必再报一个数字。
func (a *app) aiCallCount() int {
	n, _ := a.aiCallBreakdown()
	return n
}

// aiCallBreakdown 返回 (总请求数, 已缓存数)。第二次预览一个没改过的
// 批量时,后者就是全部——界面能据此说“0 次新请求”,而不是让用户
// 看着一个永远不动的“将调用 AI 12 次”去猜它到底会不会联网。
func (a *app) aiCallBreakdown() (total, cached int) {
	key := fmt.Sprintf("%d|%s|%s", a.filesGen, a.filesSignature(), a.specKey())
	if a.aiCallsOK && a.aiCallsKey == key {
		return a.aiCalls, a.aiCallsCached
	}
	rules, err := core.ParseRules(a.stepSpecs())
	if err == nil {
		paths := make([]string, len(a.files))
		for i, f := range a.files {
			paths[i] = f.path
		}
		total = core.AICallCount(rules, paths)
		cached = total - core.AICallCountUncached(rules, paths)
	}
	// 只缓存"当前计划"的结果:计划或步骤一变,key 就不一样了。
	a.aiCalls, a.aiCallsCached, a.aiCallsKey, a.aiCallsOK = total, cached, key, true
	return total, cached
}

// specErrText 把 core 的「规则 N：…」换成「第 N 步「步骤名」：…」。
//
// 认不出规则号时原样返回——宁可少一层翻译,也不能因为解析失败把真正的
// 错误信息吞掉。
func (a *app) specErrText(msg string) string {
	i, tail, ok := a.specErrAt(msg)
	if !ok {
		return msg
	}
	label := a.steps[i].opLabel
	if label == "" {
		return fmt.Sprintf("第 %d 步：%s", i+1, tail)
	}
	// core 在错误前面还挂了一个内部规则名（如「（replace）：」）。既然
	// 下一句就要显示用户看得懂的那一步叫什么,这截内部名字只会让人
	// 去猜"replace 和「正则替换」是不是两回事"。
	if strings.HasPrefix(tail, "（") {
		if _, rest, ok := strings.Cut(tail, "）："); ok {
			tail = rest
		}
	}
	return fmt.Sprintf("第 %d 步「%s」：%s", i+1, label, tail)
}

// specErrAt 从 core 的「规则 N：…」里拆出步骤下标和错误正文。
//
// 拆出来是为了让界面能挂一个「去修这一步」:只说"第 3 步有问题",用户
// 还得自己在那条列表里数到第三行。ok=false 表示认不出规则号——那时
// 调用方原样显示,别硬编一个"第 1 步"。
func (a *app) specErrAt(msg string) (int, string, bool) {
	const prefix = "规则 "
	if !strings.HasPrefix(msg, prefix) {
		return 0, msg, false
	}
	rest := msg[len(prefix):]
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits == 0 {
		return 0, msg, false
	}
	n, err := strconv.Atoi(rest[:digits])
	if err != nil {
		return 0, msg, false
	}
	// 规则号后面紧跟的是 "：" 或 "（"。两者都从冒号之后开始接原文。
	tail := rest[digits:]
	tail = strings.TrimPrefix(tail, "：")
	tail = strings.TrimPrefix(tail, ":")
	i, ok := a.stepForSpec(n)
	if !ok {
		return 0, msg, false
	}
	return i, tail, true
}

// previewSync 是即时/同步预览:任何 UI 动作(排序、拖动、删一行、加文件)
// 都会走到这里,而它**绝不联网**。
//
// 以前"含 AI 步骤不自动重算"这条守卫只写在 view() 的实时预览判断和
// addPaths 里,于是同一批数据还有别的入口:排序、拖动重排、删单个文件
// 都直接调 preview()——选中「按大小」的一瞬间,主线程就对着几十个文件
// 发几十个模型请求,窗口卡住几十秒,而且用户只是想换个排序。守卫必须
// 下沉到预览函数本身,而不是依赖每个入口各自记得检查。
//
// withProgress=true 把 AI 预取进度接到状态栏;同步预览不会发请求,所以
// 它永远用不到——保留参数是为了 previewNetwork 与后台路径共用一个签名。
func (a *app) previewSync(withProgress bool) {
	a.previewRun(context.Background(), false, withProgress)
}

// previewOutcome 是"这一轮预览算出了什么"。它是纯数据:worker 交回来
// 的只有它,落到 a.* 上的事全在 commitPreview 里、在 UI 线程上做。
type previewOutcome struct {
	ops      []core.RenameOp
	parseErr error
	stopped  bool
}

// computePreview 只读传入的 specs/paths,不碰 app 的字段,所以可以在
// 后台 goroutine 上跑。runCtx 被取消时,联网命名那一段会尽快收手。
func (a *app) computePreview(runCtx context.Context, specs, paths []string, progress func(done, total int)) previewOutcome {
	rules, err := core.ParseRules(specs)
	if err != nil {
		return previewOutcome{parseErr: err}
	}
	ops, _ := core.RunPipelineProgressCtx(runCtx, rules, paths, progress)
	return previewOutcome{ops: ops, stopped: runCtx.Err() != nil}
}

// previewRun 是预览的唯一实现。allowAI=false 时,只要步骤里有 <AI:…>
// 就只做本地解析并保留旧计划,绝不发起远端请求。
func (a *app) previewRun(runCtx context.Context, allowAI, withProgress bool) {
	snap := a.snapshotPlan()
	specs := a.stepSpecs()
	if !allowAI && specsNeedAI(specs) {
		// 规则本身写坏了(非法正则、括号不配对)不需要联网就能判断:
		// 这一类错误要立刻显示,而不是等用户点了预览才知道。
		if _, err := core.ParseRules(specs); err != nil {
			a.commitPreview(previewOutcome{parseErr: err}, snap)
			return
		}
		a.deferAIPlan()
		return
	}
	out := a.computePreview(runCtx, specs, a.paths(), a.aiPrefetchHook(withProgress))
	a.commitPreview(out, snap)
}

// specsNeedAI reports whether any rule spec calls the model (<AI:...>).
func specsNeedAI(specs []string) bool {
	for _, s := range specs {
		if strings.Contains(s, "<AI:") {
			return true
		}
	}
	return false
}

// deferAIPlan 是"含 AI 步骤的改动没有自动重算"时界面该说的话。
//
// 旧计划保留不动:它仍然按原来的文件顺序对齐,而 planGen/planKey 已经
// 和当前清单不一致,「执行更名」会被闸门挡住——不会把新名字写到别的
// 文件上。用户点一次「预览」就能拿到新计划。
func (a *app) deferAIPlan() {
	if len(a.ops) == 0 {
		a.status = "含 AI 步骤：点「预览」联网计算新名字"
		return
	}
	a.status = "含 AI 步骤：改动没有自动重算，点「预览」联网算一遍再执行"
}

// commitPreview 把一轮预览的结果落到界面上。必须在 UI 线程上调用。
//
// snap 是这一轮开局时的快照:结果只能绑在它上面。文件清单在计算期间
// 变了的话(拖进来一个文件、删掉一行),这份 ops 的下标已经对不上
// 现在的 a.files,装上去就是"第 i 份计划改第 j 个文件"。
func (a *app) commitPreview(out previewOutcome, snap planSnapshot) {
	if out.parseErr != nil {
		// 整轮算不出来:记住原因,a.ops 置空(没有可信的新名字可用),
		// 但界面不能因此装作"没有预览这回事"——见 previewErr 的注释。
		//
		// 原因先翻译成"第几步":core 只知道规则号,而列表里可能因为
		// 空 spec 的步骤而错位(见 stepForSpec)。
		msg := a.specErrText(out.parseErr.Error())
		a.previewErr = msg
		if i, _, ok := a.specErrAt(out.parseErr.Error()); ok {
			a.previewErrStep = i
		} else {
			a.previewErrStep = -1
		}
		a.status = msg
		// 算不出来也算"按当前步骤算过一遍":计划跟上,免得界面同时
		// 喊"算不出来"和"计划已过期"两句话。
		a.storePlan(nil, snap)
		return
	}
	if !a.filesMatch(snap) {
		// 计算期间清单变了(拖放、外部打开、删行)。旧结果的下标已经
		// 不属于现在的清单,宁可作废也不能错位装上去。
		a.status = "文件清单变了，这一轮预览作废；请再点一次「预览」"
		return
	}
	a.previewErr = ""
	a.previewErrStep = -1
	a.storePlan(out.ops, snap)
	ops := out.ops
	if out.stopped {
		// 停止之后那些行都带着"已取消"的错误,但它们不是失败:用户自己
		// 按的停止。写成"12 个有问题"会把人赶去查网络,而网络一直好好的。
		// 已经算出来的新名字仍然有效,所以说清"还能接着用"。
		if n := countChanges(ops); n > 0 {
			a.status = fmt.Sprintf("已停止联网命名；已算出的 %d 个仍可执行", n)
		} else {
			// 一个都没算出来时别写"已算出的 0 个仍可执行":那像是在
			// 邀功,而实际情况是什么都没拿到。
			a.status = "已停止联网命名；还没算出任何名字"
		}
		return
	}
	// 底栏那句"0 个将更名"在三种完全不同的处境里一模一样:没文件、
	// 没步骤、有步骤但没产生变更。三者下一步该做的事完全不同,却
	// 共用一句话,读者只能一个个去猜。分开说,每句都指向下一步。
	nChanges := countChanges(ops)
	switch {
	case len(a.files) == 0 && len(a.steps) == 0:
		a.status = "还没有文件和步骤"
	case len(a.files) == 0:
		a.status = fmt.Sprintf("%d 步已排好，还没有文件", len(a.steps))
	case len(a.steps) == 0:
		a.status = fmt.Sprintf("%d 个文件已就绪，还没有步骤", len(a.files))
	case nChanges == 0:
		a.status = fmt.Sprintf("0 个将更名：当前 %d 步没有产生变更", len(a.steps))
	default:
		a.status = fmt.Sprintf("%d 个将更名", nChanges)
	}
	if n := countErrs(ops); n > 0 {
		a.status += fmt.Sprintf("，%d 个有问题", n)
		// 把第一个原因也说出来。只说"有问题"时用户要自己一行行找红字,
		// 而模板写错这类问题是所有文件同一个原因,说一次就够了。
		if msg := firstErrText(ops); msg != "" {
			a.status += ":" + msg
		}
	}
	if a.hasAIStep() && strings.Contains(strings.Join(a.stepSpecs(), ""), "<AI:") {
		a.status += " ·含 AI 步骤，点“预览”联网获取命名"
	}
	// no update() here: preview usually runs inside the view pass (live
	// preview), and updating mid-pass rebuilds the tree and loses scroll
	// positions; async callers update on their own
}

func (a *app) hasChanges() bool { return countChanges(a.ops) > 0 }

// firstErrText returns the first real error message, skipping sidecar files
// (cover.jpg next to an mp3 is not the user's problem).
func firstErrText(ops []core.RenameOp) string {
	for _, op := range ops {
		if op.Err != nil && !core.IsAICanceled(op.Err) && !core.IsSidecarFile(op.OldName) {
			return op.Err.Error()
		}
	}
	return ""
}

func countChanges(ops []core.RenameOp) (n int) {
	for _, op := range ops {
		// 已经改过的不再算"将更名":否则执行完主按钮还亮着,
		// 再点一次全部失败,用户会以为程序坏了。
		if op.Err == nil && op.OldName != op.NewName && !op.Applied {
			n++
		}
	}
	return
}

func countErrs(ops []core.RenameOp) (n int) {
	for _, op := range ops {
		// 取消不算错:它没有坏掉,只是没算。
		if op.Err != nil && !core.IsAICanceled(op.Err) && !core.IsSidecarFile(op.OldName) {
			n++
		}
	}
	return
}
