package core

import (
	"fmt"
	"hash/crc32"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// timeFormat renders xTools' file/current time metavariables.
func timeFormat(key string, t time.Time) string {
	switch key {
	case "DATE":
		return t.Format("2006-01-02")
	case "TIME":
		return t.Format("15-04-05")
	case "Y":
		return t.Format("2006")
	case "M":
		return t.Format("01")
	case "D":
		return t.Format("02")
	case "H":
		return t.Format("15")
	case "TM":
		return t.Format("04")
	case "S":
		return t.Format("05")
	}
	return ""
}

// randToken returns n random characters; mode: 0 digits, 1 letters, 2 both
// (xTools' <R> variable, default n8t2).
func randToken(n, mode int) string {
	const digits = "0123456789"
	const letters = "abcdefghijklmnopqrstuvwxyz"
	src := digits
	if mode == 1 {
		src = letters
	} else if mode == 2 {
		src = digits + letters
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = src[rand.Intn(len(src))]
	}
	return string(b)
}

// templateVarRe 是模板变量的形状。<VAR> 是整条替换的单位,所以这条
// 正则提到包级只编译一次;以前每个文件、每条模板规则都重编一遍。
var templateVarRe = regexp.MustCompile(`<([^<>]+)>`)

// ExpandVars resolves <VAR> placeholders in a template, xTools-style.
// Built-ins first, then <META:...>, then <AI:...>, then <Pinyin:...>.
func ExpandVars(tpl string, ctx *Ctx, dir, name string) string {
	out, _ := expandVarsDetailed(tpl, ctx, dir, name)
	return out
}

// expandVarsDetailed is ExpandVars plus the names of known variables that
// could not be resolved because the file's metadata was unavailable: the
// file is gone, or the platform would not let us read it.
//
// templateRule uses that list to keep two different mistakes apart. A
// vanished file makes <SIZE>/<DATE>/<CRC32> impossible to compute, and
// saying "模板里有不认识的变量：<SIZE>" is simply false — the variable is
// known, the file is not there. A truly misspelled variable (<.EXTX>) still
// falls through to unknownVars and is reported as a typo.
//
// Unresolved known variables expand to the empty string here, so callers
// that ignore the second result (ExpandVars, replaceRule) never emit a
// literal "<SIZE>" into a file name where CheckName would reject it.
func expandVarsDetailed(tpl string, ctx *Ctx, dir, name string) (string, []string) {
	var unresolved []string
	seen := map[string]bool{}
	markUnresolved := func(key string) string {
		if !seen[key] {
			seen[key] = true
			unresolved = append(unresolved, "<"+key+">")
		}
		return ""
	}
	var re = templateVarRe
	out := re.ReplaceAllStringFunc(tpl, func(m string) string {
		key := m[1 : len(m)-1]
		stem, ext := splitExt(name)
		switch {
		case key == "NAME":
			return stem
		case key == "EXT":
			return strings.TrimPrefix(ext, ".")
		case key == ".EXT":
			return ext
		case key == "DIR" || key == "PARENT":
			return filepath.Base(dir)
		case key == "SELF":
			return stem
		case key == "SIZE":
			if fi, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return fmt.Sprintf("%d", fi.Size())
			}
			return markUnresolved(key)
		case key == "R":
			return randToken(8, 2)
		case key == "DATE", key == "TIME", key == "Y", key == "M", key == "D",
			key == "H", key == "TM", key == "S":
			if fi, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return timeFormat(key, fi.ModTime())
			}
			return markUnresolved(key)
		case key == "CDATE", key == "CTIME", key == "CY", key == "CM", key == "CD",
			key == "CH", key == "CTM", key == "CS":
			return timeFormat(strings.TrimPrefix(key, "C"), time.Now())
		case key == "SEQ":
			return fmt.Sprintf("%d", ctx.Seq)
		case key == "CRC32":
			// 流式计算:以前 os.ReadFile 把整个文件读进内存,一个 4 GB 的
			// 视频就能把内存吃光。CRC32 本来就是流水线算法,没必要先落一份
			// 完整副本。
			f, err := os.Open(filepath.Join(dir, name))
			if err != nil {
				return markUnresolved(key)
			}
			defer f.Close()
			h := crc32.NewIEEE()
			if _, err := io.Copy(h, f); err != nil {
				return markUnresolved(key)
			}
			return fmt.Sprintf("%08X", h.Sum32())
		case strings.HasPrefix(key, "META:"):
			k := strings.TrimPrefix(key, "META:")
			if ctx.Meta != nil {
				if v, ok := ctx.Meta[k]; ok {
					return v
				}
			}
			// 未命中回退空串:保留 <META:…> 字面量会让无元数据的
			// 文件全部变成同一个名字,批量互相冲突
			return ""
		case strings.HasPrefix(key, "Pinyin:"):
			inner := strings.TrimPrefix(key, "Pinyin:")
			if inner == "NAME" {
				return ToPinyin(stem)
			}
			return ToPinyin(inner)
		case strings.HasPrefix(key, "AI:"):
			// cache key 与 pipeline 预热时保持一致:路径 + \x00 + 指令正文
			// (不含 "AI:" 前缀)。历史上这里用了 key(含前缀),与写入端不符,
			// 导致 AI 变量永远回填不了、模板里留着原样的 <AI:…> 占位符。
			instr := strings.TrimPrefix(key, "AI:")
			if ctx.Vars != nil {
				if v, ok := ctx.Vars(filepath.Join(dir, name) + "\x00" + instr); ok {
					return v
				}
			}
			return m
		}
		return m
	})
	return out, unresolved
}

var pinyinArgs = pinyin.NewArgs()

// ToPinyin converts Han characters to pinyin (first reading, joined with
// nothing), normalizes full-width ASCII to half-width — echoing xTools'
// care for names that must survive non-Chinese devices.
func ToPinyin(s string) string {
	var b strings.Builder
	for _, r := range s {
		r = toHalfWidth(r)
		if unicode.Is(unicode.Han, r) {
			py := pinyin.Pinyin(string(r), pinyinArgs)
			if len(py) > 0 && len(py[0]) > 0 {
				b.WriteString(py[0][0])
				continue
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

func toHalfWidth(r rune) rune {
	switch {
	case r == 0x3000:
		return ' '
	case r >= 0xFF01 && r <= 0xFF5E:
		return r - 0xFEE0
	}
	return r
}
