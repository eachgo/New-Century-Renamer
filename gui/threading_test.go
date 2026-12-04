package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// pumpUntil 一边泵帧一边等 cond 成立。
//
// 后台任务只把结果投到 UI 队列里,真正落到 a.* 上的是构建帧的那个
// goroutine(view 开头的 drainUI)。所以她不是"等一会儿再看",而是
// "每等一会儿就让她有机会把结果装上"——没有帧,结果永远停在队列里。
func pumpUntil(tt *ui.Tester, d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}
