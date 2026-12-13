package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// localAI 起一个不回 Authorization 也不校验它的本地推理服务,返回它收到的
// 请求头与回复内容。
func localAI(t *testing.T, content string) (*httptest.Server, *http.Header) {
	t.Helper()
	got := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": content}}},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// 本地回环地址 + 空 Key 必须能用:Ollama 这类服务本来就不校验鉴权,
// 逼用户随便填一个 key 只会把人挡在门外。
func TestLocalAIWorksWithoutKey(t *testing.T) {
	srv, hdr := localAI(t, "本地起的名")
	// 清掉 GUI 可能留下的 override,让环境变量生效。
	SetAIConfig("", "", "")
	t.Cleanup(func() { SetAIConfig("", "", "") })
	t.Setenv("NCREAMER_AI_BASE", srv.URL+"/v1")
	t.Setenv("NCREAMER_AI_KEY", "")
	t.Setenv("NCREAMER_AI_MODEL", "local-model")
	t.Setenv("NCREAMER_AI_TIMEOUT", "10")

	if !AIConfigured() {
		t.Fatal("本地回环地址 + 空 Key 应视为已配置")
	}
	got, err := aiGenerateCtx(context.Background(), writeTemp(t, "a.txt", "内容"), "起名")
	if err != nil {
		t.Fatalf("本地服务不应因缺 Key 失败: %v", err)
	}
	if got != "本地起的名" {
		t.Fatalf("got %q", got)
	}
	if v := hdr.Get("Authorization"); v != "" {
		t.Fatalf("空 Key 不应发送 Authorization,实际 %q", v)
	}
}

// 远程地址仍然必须有 Key:不然后端只会回 401,错误要等到每个文件都
// 失败一次才看得见。
func TestRemoteAIStillNeedsKey(t *testing.T) {
	SetAIConfig("", "", "")
	t.Cleanup(func() { SetAIConfig("", "", "") })
	t.Setenv("NCREAMER_AI_BASE", "https://api.openai.com/v1")
	t.Setenv("NCREAMER_AI_KEY", "")
	if AIConfigured() {
		t.Fatal("远程地址 + 空 Key 不应视为已配置")
	}
}

func TestIsLocalAIBase(t *testing.T) {
	for _, tc := range []struct {
		base string
		want bool
	}{
		{"http://127.0.0.1:11434/v1", true},
		{"http://localhost:8080/v1", true},
		{"http://[::1]:8080/v1", true},
		{"HTTP://LOCALHOST:1234/v1", true},
		{"http://192.168.1.5:11434/v1", false},
		{"https://api.openai.com/v1", false},
		{"", false},
		{"://broken", false},
	} {
		if got := isLocalAIBase(tc.base); got != tc.want {
			t.Errorf("isLocalAIBase(%q) = %v, want %v", tc.base, got, tc.want)
		}
	}
}

// 推理模型的思考块必须剥掉,否则文件名里会出现一整段"推理过程"。
func TestStripAIThinking(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{
			name: "成对且跨行",
			in:   "<think>先看文件名\n再看内容</think>\n最终标题",
			want: "最终标题",
		},
		{
			name: "大小写与属性",
			in:   "<THINK reason=\"x\">想想</Think>答案",
			want: "答案",
		},
		{
			name: "未闭合只留思考",
			in:   "<think>只思考没答完",
			want: "",
		},
		{
			name: "没有思考块",
			in:   "正常输出",
			want: "正常输出",
		},
		{
			name: "多段思考块",
			in:   "<think>a</think>标题<think>b</think>尾巴",
			want: "标题尾巴",
		},
	} {
		if got := stripAIThinking(tc.in); got != tc.want {
			t.Errorf("%s: stripAIThinking(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

// 端到端:模型返回 <think>…</think> 时,落盘名只含答案部分。
func TestAIThinkingBlockDoesNotLeakIntoName(t *testing.T) {
	srv, _ := localAI(t, "<think>模型在自言自语\n很多行</think>\n真正的名字")
	SetAIConfig("", "", "")
	t.Cleanup(func() { SetAIConfig("", "", "") })
	t.Setenv("NCREAMER_AI_BASE", srv.URL+"/v1")
	t.Setenv("NCREAMER_AI_KEY", "")
	t.Setenv("NCREAMER_AI_MODEL", "m")
	t.Setenv("NCREAMER_AI_TIMEOUT", "10")

	p := writeTemp(t, "b.txt", "内容")
	plan, errs := RunPipeline([]Rule{templateRule("<AI:起名><.EXT>")}, []string{p})
	if len(errs) != 0 {
		t.Fatalf("意外错误: %v", errs)
	}
	if got := plan[0].NewName; got != "真正的名字.txt" {
		t.Fatalf("思考块漏进了文件名: %q", got)
	}
}

// 被截断的回复(只有 <think>,没有答案)仍应是"AI 返回空内容"错误,
// 而不是把半句思考写进文件名。
func TestAIThinkingOnlyReplyIsEmptyError(t *testing.T) {
	srv, _ := localAI(t, "<think>还没答完就被截断了")
	SetAIConfig("", "", "")
	t.Cleanup(func() { SetAIConfig("", "", "") })
	t.Setenv("NCREAMER_AI_BASE", srv.URL+"/v1")
	t.Setenv("NCREAMER_AI_KEY", "")
	t.Setenv("NCREAMER_AI_MODEL", "m")
	t.Setenv("NCREAMER_AI_TIMEOUT", "10")

	_, err := aiGenerateCtx(context.Background(), writeTemp(t, "c.txt", "内容"), "起名")
	if err == nil || !strings.Contains(err.Error(), "空内容") {
		t.Fatalf("只有思考块时应报「AI 返回空内容」,实际 %v", err)
	}
}
