package core

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode"
)

// Rule is one step of the rename pipeline. Rules are applied in order to
// each file's current name, like xTools' multi-step renaming.
type Rule interface {
	// Apply transforms the name. ctx provides sequence number, variables
	// and per-file metadata. dir is the file's directory (unchanged).
	Apply(ctx *Ctx, dir, name string) (string, error)
}

type Ctx struct {
	Seq      int // 1-based index within the batch
	Meta     map[string]string
	Vars     func(name string) (string, bool) // extra variable source (AI cache)
	Final    func(dir, name string) string    // hook used by template var lookup
	Counters map[string]int                   // per-rule group counters (seq/num)
	Active   bool                             // set by filter steps; false = step over this file
	Scope    string                           // "", "name" or "ext": what later rules act on
}

// stateRule marks rules that change pipeline state (filter / scope) instead
// of transforming the name. They run even for inactive files.
type stateRuleMarker interface{ isStateRule() }

// ParseRules turns "name=args" strings into Rule values. A spec may be
// prefixed with "if:PATTERN>>" to restrict the rule to files whose current
// name matches the wildcard pattern (case-insensitive), e.g.
// "if:*.mp3>>pinyin"; other files pass through unchanged.
func ParseRules(specs []string) ([]Rule, error) {
	var rules []Rule
	for i, spec := range specs {
		filter := ""
		if rest, ok := strings.CutPrefix(spec, "if:"); ok {
			pat, inner, ok := strings.Cut(rest, ">>")
			if !ok {
				return nil, fmt.Errorf("规则 %d：if 前缀缺少 >> 分隔符", i+1)
			}
			if pat == "" {
				return nil, fmt.Errorf("规则 %d：if 前缀的通配符不能为空", i+1)
			}
			if err := checkPattern(pat); err != nil {
				return nil, fmt.Errorf("规则 %d：if 前缀的%s", i+1, err)
			}
			filter, spec = pat, inner
		}
		name, argstr, _ := strings.Cut(spec, "=")
		args := splitArgs(argstr)
		var r Rule
		var err error
		switch name {
		case "template":
			if len(args) < 1 {
				return nil, fmt.Errorf("规则 %d：template 需要模板参数", i+1)
			}
			r = templateRule(spec[strings.Index(spec, "=")+1:])
		case "replace":
			r, err = newReplaceRule(args)
		case "pinyin":
			r = pinyinRule{}
		case "sanitize":
			r = sanitizeRule{}
		case "case":
			r, err = newCaseRule(args)
		case "insert":
			r, err = newInsertRule(args)
		case "delete":
			r, err = newDeleteRule(args)
		case "truncate":
			r, err = newTruncateRule(args)
		case "ext":
			r = extRule(val(args, 0))
		case "seq", "num":
			r, err = newSeqRule(argstr)
		case "filter":
			pat, flags, _ := strings.Cut(argstr, ",")
			if pat == "" {
				return nil, fmt.Errorf("规则 %d：filter 需要通配符模式（如 *.mp3）", i+1)
			}
			if err := checkPattern(pat); err != nil {
				return nil, fmt.Errorf("规则 %d：filter %s", i+1, err)
			}
			r = filterStep{pattern: pat, invert: strings.Contains(flags, "invert")}
		case "unfilter":
			r = unfilterStep{}
		case "cc":
			if argstr != "s2t" && argstr != "t2s" {
				return nil, fmt.Errorf("规则 %d：cc 需要 s2t 或 t2s", i+1)
			}
			r = ccRule(argstr)
		case "romaji":
			r = romajiRule{}
		case "scope":
			r = scopeStep(argstr)
		case "nfo":
			// nfo[=TEMPLATE][file=<path>]: rename by an NFO, keyed on the
			// file's leading number (or SxxExx). TEMPLATE may use
			// <NFO:title> / <NFOName> / <NFO:showtitle> / <NFO:year> /
			// <NFO:episode> …; file= points at a specific NFO instead of the
			// folder's own.
			r, err = newNFORule(argstr)
		default:
			return nil, fmt.Errorf("规则 %d：未知规则 %q", i+1, name)
		}
		if err != nil {
			return nil, fmt.Errorf("规则 %d（%s）：%w", i+1, name, err)
		}
		if filter != "" {
			r = filteredRule{pattern: filter, inner: r}
		}
		rules = append(rules, r)
	}
	return rules, nil
}

// checkPattern rejects a wildcard pattern that filepath.Match cannot parse.
// Matching is case-insensitive elsewhere; syntax checking is not affected by
// that, so the original pattern is fine here.
func checkPattern(pat string) error {
	if _, err := filepath.Match(pat, ""); err != nil {
		return fmt.Errorf("通配符模式 %q 不合法：%v", pat, err)
	}
	return nil
}

// ---- filter wrapper ----

type filteredRule struct {
	pattern string
	inner   Rule
}

func (f filteredRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	if !matchFilter(f.pattern, name) {
		return name, nil // this step does not apply to the file
	}
	return f.inner.Apply(ctx, dir, name)
}

// matchFilter matches a wildcard pattern (*.mp3, track*) against the whole
// name, case-insensitively.
func matchFilter(pattern, name string) bool {
	ok, err := filepath.Match(strings.ToLower(pattern), strings.ToLower(name))
	return err == nil && ok
}

// ---- filter / scope steps: pipeline state, not name transforms ----

// filterStep narrows the batch: later steps apply only to files whose
// current name matches the wildcard pattern (or does not, with invert).
type filterStep struct {
	pattern string
	invert  bool
}

func (filterStep) isStateRule() {}
func (f filterStep) Apply(ctx *Ctx, dir, name string) (string, error) {
	ctx.Active = matchFilter(f.pattern, name) != f.invert
	return name, nil
}

// unfilterStep restores the whole batch.
type unfilterStep struct{}

func (unfilterStep) isStateRule() {}
func (unfilterStep) Apply(ctx *Ctx, dir, name string) (string, error) {
	ctx.Active = true
	return name, nil
}

// scopeStep picks what later rules act on: the stem (name), the extension
// without its dot (ext), or the whole name again.
type scopeStep string

func (scopeStep) isStateRule() {}
func (s scopeStep) Apply(ctx *Ctx, dir, name string) (string, error) {
	ctx.Scope = string(s)
	return name, nil
}

// splitArgs splits a rule's argument string on commas, honoring \, and
// \ escapes so regex arguments (like {1,3} or [a-z,]) survive the trip
// from the GUI's spec strings.
func splitArgs(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && (s[i+1] == ',' || s[i+1] == '\\'):
			cur.WriteByte(s[i+1])
			i++
		case s[i] == ',':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(s[i])
		}
	}
	out = append(out, cur.String())
	return out
}

func val(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// ---- template ----

type templateRule string

func (t templateRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	tpl := string(t)
	// 模板写错(比如 <META:> 少写了键名)和"文件没有元数据"是两件事,
	// 必须走两个出口:前者是错误,后者是正常跳过。混在一起时界面只会说
	// "0 个将更名",用户以为程序坏了却找不到原因——变化视盲的教科书案例。
	if bad := badMetaRefs(tpl); len(bad) > 0 {
		return name, fmt.Errorf("模板里的变量写错了：%s", strings.Join(bad, "、"))
	}
	// 模板里用到的 META 变量若全部为空(文件没有元数据),跳过该文件:
	// 否则 "作者 - 标题" 会退化成 " - ",把所有无元数据的文件改名成同一个
	if refs := metaRefs(tpl); len(refs) > 0 {
		anyValue := false
		for _, k := range refs {
			if ctx.Meta != nil && ctx.Meta[k] != "" {
				anyValue = true
				break
			}
		}
		if !anyValue {
			return name, nil
		}
	}
	out, unresolved := expandVarsDetailed(tpl, ctx, dir, name)
	if len(unresolved) > 0 {
		return name, fmt.Errorf("无法读取文件元数据，变量无法展开：%s（文件可能已被移动或删除）", strings.Join(unresolved, "、"))
	}
	// 展开之后还留着 <…> 形状的,是不认识的变量名。不报错的话它会原样
	// 进到文件名里(或者被后面 sanitize 悄悄删掉),用户完全看不出哪里错了。
	if unknown := unknownVars(out); len(unknown) > 0 {
		return name, fmt.Errorf("模板里有不认识的变量：%s", strings.Join(unknown, "、"))
	}
	if strings.TrimSpace(out) == "" || strings.TrimSpace(splitExtStem(out)) == "" {
		return name, nil
	}
	return out, nil
}

// badMetaRefs lists <META:...> references with an empty or blank key, which
// are always typos rather than "this file happens to have no metadata".
func badMetaRefs(tpl string) []string {
	var out []string
	for _, k := range metaRefs(tpl) {
		if strings.TrimSpace(k) == "" {
			out = append(out, "<META:>")
		}
	}
	return out
}

// unknownVars returns <…> tokens still present after expansion. A resolved
// template has none; anything left over names a variable the program doesn't
// know. Pure digits inside angle brackets are left alone (they can legitimately
// appear in a filename, e.g. "track<3>").
func unknownVars(s string) []string {
	var out []string
	rest := s
	for {
		i := strings.IndexByte(rest, '<')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(rest[i:], '>')
		if j < 0 {
			return out
		}
		tok := rest[i : i+j+1]
		inner := strings.TrimSpace(tok[1 : len(tok)-1])
		if inner != "" && !isDigits(inner) {
			out = append(out, tok)
		}
		rest = rest[i+j+1:]
	}
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// metaRefs lists the <META:...> keys a template refers to.
func metaRefs(tpl string) []string {
	var out []string
	rest := tpl
	for {
		i := strings.Index(rest, "<META:")
		if i < 0 {
			return out
		}
		rest = rest[i+len("<META:"):]
		j := strings.IndexByte(rest, '>')
		if j < 0 {
			return out
		}
		out = append(out, rest[:j])
		rest = rest[j:]
	}
}

func splitExtStem(name string) string {
	stem, _ := splitExt(name)
	return stem
}

// ---- replace ----

type replaceRule struct {
	old, new string
	re       *regexp.Regexp
}

func newReplaceRule(args []string) (Rule, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("需要 OLD、NEW 参数")
	}
	// 空查找串是"匹配所有东西"的一种写法:strings.ReplaceAll 会把它
	// 插到每个字符之间,正则在每个位置匹配一次。两种都不是用户想要的
	// ——预览会显示每个文件名被切碎成一堆替换文本,执行出来就是一堆
	// 谁也不认识的名字,而且撤销日志记的也是那堆名字。宁可报错。
	if args[0] == "" {
		return nil, fmt.Errorf("查找内容不能为空（空字符串会匹配每个字符之间）")
	}
	r := &replaceRule{old: args[0], new: args[1]}
	if val(args, 2) == "regex" {
		re, err := regexp.Compile(args[0])
		if err != nil {
			// 正则写错是这里唯一会失败的地方,而 Go 的原话是英文的
			// "error parsing regexp: missing closing ]: ..."。见
			// regexErrText:翻译成能照着改的中文,翻不出来的原样返回。
			return nil, errors.New(regexErrText(err))
		}
		r.re = re
	}
	return r, nil
}

func (r *replaceRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	// 第二道闸:规则可能来自导入的 JSON、也可能由调用方直接构造,
	// 不经过 newReplaceRule。空查找串在这里必须是"什么都不做",
	// 不能变成"每个字符之间都插一遍"。
	if r.old == "" && r.re == nil {
		return name, nil
	}
	// the replacement itself supports variables (e.g. inserting <SEQ>)
	repl := ExpandVars(r.new, ctx, dir, name)
	if r.re != nil {
		return r.re.ReplaceAllString(name, repl), nil
	}
	return strings.ReplaceAll(name, r.old, repl), nil
}

// ---- case ----

type caseRule string // upper|lower|title

func newCaseRule(args []string) (Rule, error) {
	switch val(args, 0) {
	case "upper", "lower", "title":
		return caseRule(val(args, 0)), nil
	}
	return nil, fmt.Errorf("case 需要 upper|lower|title")
}

func (c caseRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	switch c {
	case "upper":
		return strings.ToUpper(name), nil
	case "lower":
		return strings.ToLower(name), nil
	case "title":
		words := strings.Fields(name)
		for i, w := range words {
			rs := []rune(w)
			if len(rs) == 0 {
				continue
			}
			// 按 rune 取首字符:w[:1] 是"第一个字节",中文、é、emoji
			// 都会被劈成半个字符,变成非法的 U+FFFD。
			rs[0] = unicode.ToTitle(rs[0])
			words[i] = string(rs)
		}
		return strings.Join(words, " "), nil
	}
	return name, nil
}

// ---- insert / delete (positions may be negative = from end; insert also
// takes "end" = before the extension, and 0 = front) ----

type insertRule struct {
	pos  int
	end  bool // insert before the extension instead of a position
	text string
}

func newInsertRule(args []string) (Rule, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("需要 POS、TEXT 参数")
	}
	if args[0] == "end" {
		return insertRule{end: true, text: args[1]}, nil
	}
	pos, err := strconv.Atoi(args[0])
	if err != nil {
		return nil, fmt.Errorf("POS 需为整数：%q", args[0])
	}
	return insertRule{pos: pos, text: args[1]}, nil
}

func (r insertRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	if r.end {
		stem, ext := splitExt(name)
		return stem + r.text + ext, nil
	}
	i := normPos(r.pos, len([]rune(name)))
	rs := []rune(name)
	return string(rs[:i]) + r.text + string(rs[i:]), nil
}

type deleteRule struct {
	pos, n int
}

func newDeleteRule(args []string) (Rule, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("需要 POS、LEN 参数")
	}
	pos, err1 := strconv.Atoi(args[0])
	n, err2 := strconv.Atoi(args[1])
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("POS、LEN 需为整数")
	}
	if n < 0 {
		return nil, fmt.Errorf("LEN 不能为负数（要删除的字符数必须 ≥ 0，得到 %d）", n)
	}
	return deleteRule{pos, n}, nil
}

func (r deleteRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	// 第二道闸:规则可能来自导入的 JSON 或直接构造,负数 LEN 会让
	// rs[j:] 的 j 小于 0 而 panic。
	if r.n < 0 {
		return name, fmt.Errorf("删除长度不能为负数：%d", r.n)
	}
	if r.n == 0 {
		return name, nil
	}
	rs := []rune(name)
	i := normPos(r.pos, len(rs))
	j := i + r.n
	if j > len(rs) {
		j = len(rs)
	}
	if i < 0 || i > len(rs) {
		return name, nil
	}
	return string(rs[:i]) + string(rs[j:]), nil
}

func normPos(pos, length int) int {
	if pos < 0 {
		pos += length
	}
	if pos < 0 {
		pos = 0
	}
	if pos > length {
		pos = length
	}
	return pos
}

// ---- truncate ----

type truncateRule int

func newTruncateRule(args []string) (Rule, error) {
	n, err := strconv.Atoi(val(args, 0))
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("需要正整数 MAXLEN")
	}
	return truncateRule(n), nil
}

func (t truncateRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	if t <= 0 {
		return name, nil
	}
	stem, ext := splitExt(name)
	rs := []rune(stem)
	if len(rs) <= int(t) {
		return name, nil
	}
	return string(rs[:t]) + ext, nil
}

// ---- ext ----

type extRule string

func (r extRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	// under scope=ext the input is the bare extension: set it directly
	if ctx.Scope == "ext" {
		return string(r), nil
	}
	stem, _ := splitExt(name)
	if r == "" {
		return stem, nil
	}
	return stem + "." + string(r), nil
}

// SplitExt splits a bare file name into stem and ".ext" (including the dot).
// Leading dots (".gitignore") and trailing dots ("foo.") stay in stem; any
// non-empty suffix after the last dot — including extensions with spaces such
// as ".jpge bak" or ". jpge" — is returned as ext so scope=ext, ext=, and the
// GUI extension pill all agree with the OS.
func SplitExt(name string) (stem, ext string) {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || i == len(name)-1 {
		return name, ""
	}
	return name[:i], name[i:]
}

func splitExt(name string) (stem, ext string) {
	return SplitExt(name)
}

// ---- seq / num: numbering with grouping, padding, letters, template ----
//
// Legacy positional spec: seq=START,WIDTH,STEP (appends zero-padded number).
// Key/value spec: seq=start:1,width:2,step:1,base:digit|letter,case:upper|lower,
//                 group:none|ext|dir,tpl:第<N>话_<NAME><.EXT>
// tpl (last field, may contain anything except ',') rebuilds the name with
// <N> the number text; without tpl the number is appended to the stem.

type seqRule struct {
	id                 int // 规则实例序号:两条 seq 规则共用一张 Counters,靠它隔离
	start, width, step int
	letters            bool
	upper              bool
	group              string // none | ext | dir
	tpl                string
}

var seqRuleSerial uint64

func nextSeqRuleID() int {
	return int(atomic.AddUint64(&seqRuleSerial, 1))
}

func newSeqRule(argstr string) (Rule, error) {
	r := seqRule{id: nextSeqRuleID(), start: 1, width: 2, step: 1, upper: true, group: "none"}
	if argstr != "" {
		if !strings.Contains(argstr, ":") {
			// legacy positional START,WIDTH,STEP
			args := strings.Split(argstr, ",")
			var err error
			if v := val(args, 0); v != "" {
				if r.start, err = strconv.Atoi(v); err != nil {
					return nil, fmt.Errorf("START 需为整数：%q", v)
				}
			}
			if v := val(args, 1); v != "" {
				if r.width, err = strconv.Atoi(v); err != nil {
					return nil, fmt.Errorf("WIDTH 需为整数：%q", v)
				}
			}
			if v := val(args, 2); v != "" {
				if r.step, err = strconv.Atoi(v); err != nil {
					return nil, fmt.Errorf("STEP 需为整数：%q", v)
				}
			}
		} else {
			// key:value pairs; tpl takes the remainder of the string
			rest := argstr
			for rest != "" {
				var kv string
				if i := strings.Index(rest, ","); i >= 0 {
					kv, rest = rest[:i], rest[i+1:]
				} else {
					kv, rest = rest, ""
				}
				k, v, _ := strings.Cut(kv, ":")
				var err error
				switch k {
				case "start":
					if r.start, err = strconv.Atoi(v); err != nil {
						return nil, fmt.Errorf("start 需为整数：%q", v)
					}
				case "width":
					if r.width, err = strconv.Atoi(v); err != nil {
						return nil, fmt.Errorf("width 需为整数：%q", v)
					}
				case "step":
					if r.step, err = strconv.Atoi(v); err != nil {
						return nil, fmt.Errorf("step 需为整数：%q", v)
					}
				case "base":
					switch v {
					case "digit":
						r.letters = false
					case "letter":
						r.letters = true
					default:
						return nil, fmt.Errorf("base 需要 digit 或 letter，得到 %q", v)
					}
				case "case":
					switch v {
					case "upper":
						r.upper = true
					case "lower":
						r.upper = false
					default:
						return nil, fmt.Errorf("case 需要 upper 或 lower，得到 %q", v)
					}
				case "group":
					switch v {
					case "none", "ext", "dir":
						r.group = v
					default:
						return nil, fmt.Errorf("group 需要 none、ext 或 dir，得到 %q", v)
					}
				case "tpl":
					r.tpl = v
					if idx := strings.Index(rest, ","); idx >= 0 {
						r.tpl += rest[:idx]
						rest = rest[idx+1:]
					} else {
						r.tpl += rest
						rest = ""
					}
				default:
					return nil, fmt.Errorf("未知参数 %q", k)
				}
			}
		}
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r seqRule) validate() error {
	if r.width < 0 {
		return fmt.Errorf("width 不能为负数（得到 %d）：负宽度会左对齐并补出空格", r.width)
	}
	if r.width > 255 {
		return fmt.Errorf("width 过大（%d），最多 255", r.width)
	}
	return nil
}

func (r seqRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	// 执行侧同样防御:直接构造的规则不该让格式化宽度失控。
	if r.width < 0 || r.width > 255 {
		return name, fmt.Errorf("序号宽度不合法：%d（应为 0–255）", r.width)
	}
	// group key: numbering restarts within each group
	g := ""
	switch r.group {
	case "ext":
		_, ext := splitExt(name)
		g = ext
	case "dir":
		g = dir
	}
	// 规则实例也进 key:两条 seq 规则(如 seq=1,2,1 + seq=100,2,1)
	// 曾经共用 "seq|" 计数器,第二条会从第二条文件起接着第一条的数。
	key := fmt.Sprintf("seq|%d|%s", r.id, g)
	if ctx.Counters == nil {
		ctx.Counters = map[string]int{}
	}
	seen := ctx.Counters[key]
	ctx.Counters[key] = seen + 1
	n := r.start + seen*r.step

	var s string
	if r.letters {
		s = letterNumber(n, r.upper)
	} else {
		s = fmt.Sprintf("%0*d", r.width, n)
	}
	stem, ext := splitExt(name)
	if r.tpl != "" {
		out := strings.ReplaceAll(r.tpl, "<N>", s)
		out = strings.ReplaceAll(out, "<NAME>", stem)
		out = strings.ReplaceAll(out, "<.EXT>", ext)
		return out, nil
	}
	return stem + s + ext, nil
}

// letterNumber renders 1 as A, 2 as B, ..., 26 as Z, 27 as AA.
func letterNumber(n int, upper bool) string {
	if n < 1 {
		n = 1
	}
	var b []byte
	for n > 0 {
		n--
		b = append([]byte{byte('a' + n%26)}, b...)
		n /= 26
	}
	s := string(b)
	if upper {
		return strings.ToUpper(s)
	}
	return s
}

// ---- pinyin ----

type pinyinRule struct{}

func (pinyinRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	stem, ext := splitExt(name)
	return ToPinyin(stem) + ext, nil
}

// ---- character-set conversion (OpenCC) and kana romanization ----

type ccRule string

func (r ccRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	stem, ext := splitExt(name)
	var out string
	var err error
	if r == "s2t" {
		out, err = ToTraditional(stem)
	} else {
		out, err = ToSimplified(stem)
	}
	if err != nil {
		return name, err
	}
	return out + ext, nil
}

type romajiRule struct{}

func (romajiRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	stem, ext := splitExt(name)
	return ToRomaji(stem) + ext, nil
}

// ---- sanitize: xTools' trick - keep information by mapping reserved
// characters to their full-width lookalikes instead of dropping them. ----

var reserved = map[rune]rune{
	'/': '／', '\\': '＼', ':': '：', '*': '＊',
	'?': '？', '"': '＂', '<': '＜', '>': '＞', '|': '｜',
}

type sanitizeRule struct{}

func (sanitizeRule) Apply(ctx *Ctx, dir, name string) (string, error) {
	s := strings.Map(func(r rune) rune {
		if r < 0x20 {
			return -1
		}
		if fw, ok := reserved[r]; ok {
			return fw
		}
		return r
	}, name)
	s = strings.TrimRight(s, " .")
	// also trim leading/trailing spaces on the stem, except when the dot is
	// followed by a space (e.g. "bad . name"), where trimming only the left
	// side of the dot would collapse " . " into ". ".
	stem, ext := splitExt(s)
	if strings.HasPrefix(ext, ". ") {
		return strings.TrimSpace(s), nil
	}
	stem = strings.TrimSpace(stem)
	return stem + ext, nil
}
