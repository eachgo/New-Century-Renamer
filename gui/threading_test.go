package main

import (
	"testing"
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

// settle 让用例在收尾前等后台任务真正收敛。
//
// 执行/撤销/联网命名的收尾发生在 UI 线程上,而 t.TempDir() 的清理是
// t.Cleanup 注册的——这里再注册一条,按 LIFO 会比它先跑。少了这一步,
// 用例返回时后台可能还在同一目录里改名或写日志,t.TempDir 的 RemoveAll
// 就会撞上"directory not empty"(Linux/CI 上偶发,Windows 上看不出来)。
func settle(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	t.Cleanup(func() {
		if !pumpUntil(tt, 10*time.Second, func() bool { return !a.busy && !a.applying }) {
			t.Errorf("测试结束时后台任务仍未收敛,临时目录清理会和它撞车")
		}
	})
}
