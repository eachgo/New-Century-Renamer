package main

import (
	"encoding/json"
	"fmt"
	"os"

	"ncreamer/core"
)

// jsonResult 是 -json 的输出形状。
//
// 脚本要回答三个问题:打算改哪些文件(plan)、真的改了几个(applied)、
// 哪些没成以及为什么(errors)。文本输出是给人看的,截断、对齐、中文
// 标点都会变;结构化输出把这些都交给调用方决定。
type jsonResult struct {
	// Applied 表示这一轮是否真的动了磁盘(false = 预览)。
	Applied bool `json:"applied"`
	// Plan 是每一个文件的原名、新名与问题;没问题且名字没变时 changed=false。
	Plan    []jsonPlanOp `json:"plan"`
	Summary jsonSummary  `json:"summary"`
	// Errors 是整轮层面的错误(规则写错、日志写不进去)。逐文件的问题
	// 在 Plan[i].Error 里,两者不重复。
	Errors []string `json:"errors,omitempty"`
}

type jsonPlanOp struct {
	Dir     string `json:"dir"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Changed bool   `json:"changed"`
	Applied bool   `json:"applied,omitempty"`
	Error   string `json:"error,omitempty"`
}

type jsonSummary struct {
	Files   int `json:"files"`
	Changed int `json:"changed"`
	Errors  int `json:"errors"`
	// 执行结果(只有 applied=true 时非零)
	Renamed   int `json:"renamed,omitempty"`
	Failed    int `json:"failed,omitempty"`
	Skipped   int `json:"skipped,omitempty"`
	Unchanged int `json:"unchanged,omitempty"`
}

func buildResult(applied bool, plan []core.RenameOp, rep *core.ApplyReport, errs []error) jsonResult {
	res := jsonResult{Applied: applied}
	res.Plan = make([]jsonPlanOp, 0, len(plan))
	for _, op := range plan {
		item := jsonPlanOp{
			Dir:     op.Dir,
			Old:     op.OldName,
			New:     op.NewName,
			Changed: op.Err == nil && op.OldName != op.NewName,
			Applied: op.Applied,
		}
		if op.Err != nil {
			item.Error = op.Err.Error()
		} else if op.ErrText != "" {
			item.Error = op.ErrText
		}
		res.Plan = append(res.Plan, item)
	}
	res.Summary.Files = len(plan)
	for _, op := range plan {
		if op.Err != nil {
			res.Summary.Errors++
		} else if op.OldName != op.NewName {
			res.Summary.Changed++
		}
	}
	if rep != nil {
		res.Summary.Renamed = rep.Renamed
		res.Summary.Failed = rep.Failed
		res.Summary.Skipped = rep.Skipped
		res.Summary.Unchanged = rep.Unchanged
	}
	for _, e := range errs {
		if e != nil {
			res.Errors = append(res.Errors, e.Error())
		}
	}
	return res
}

// withStdoutSilenced 在 fn 运行期间把 os.Stdout 指向系统空设备。
//
// core 在执行阶段会直接 fmt.Printf("* old => new")——那是给人看的进度,
// 但 -json 的输出必须是一份能被 json.Unmarshal 完整吃下的文档。把这段
// 进度混进 JSON 里,调用方拿到的是"看起来像 JSON 但解析失败"的文本。
// fmt.Printf 每次都查 os.Stdout,所以换掉它就能静音,恢复后照常输出。
func withStdoutSilenced(fn func()) {
	orig := os.Stdout
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		fn()
		return
	}
	os.Stdout = devnull
	defer func() {
		os.Stdout = orig
		devnull.Close()
	}()
	fn()
}

func emitJSON(res jsonResult) {
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
	fmt.Println(string(b))
}

// exitCodeFor 让脚本只看退出码就知道这批是不是完整完成了:
// 0 = 全部按计划完成;1 = 有失败/跳过,或日志写不进去。
func exitCodeFor(rep core.ApplyReport, err error) int {
	if err != nil {
		return 1
	}
	if rep.Failed > 0 || rep.Skipped > 0 {
		return 1
	}
	return 0
}
