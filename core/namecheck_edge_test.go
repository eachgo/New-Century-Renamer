package core

import (
	"strings"
	"testing"
)

func TestCheckNameRejectsInvalidUTF8(t *testing.T) {
	name := string([]byte{'a', 0xff, 0xfe, 'b', '.', 't', 'x', 't'})
	msg := CheckName(name)
	if !strings.Contains(msg, "UTF-8") {
		t.Fatalf("非法 UTF-8 应被拦下并说明原因，got %q", msg)
	}
}

func TestCheckNameLengthLimit(t *testing.T) {
	if msg := CheckName(strings.Repeat("a", 255)); msg != "" {
		t.Errorf("255 个 ASCII 字符应放行，got %q", msg)
	}
	if msg := CheckName(strings.Repeat("a", 256)); !strings.Contains(msg, "太长") {
		t.Errorf("256 个 ASCII 字符应报太长，got %q", msg)
	}
	// BMP 内的中文每个算 1 个 UTF-16 code unit
	if msg := CheckName(strings.Repeat("文", 255)); msg != "" {
		t.Errorf("255 个中文应放行，got %q", msg)
	}
	if msg := CheckName(strings.Repeat("文", 256)); !strings.Contains(msg, "太长") {
		t.Errorf("256 个中文应报太长，got %q", msg)
	}
	// BMP 外的 emoji 每个占 2 个 code unit:127 个 + 1 = 255 放行,
	// 128 个 = 256 必须拦下。
	if msg := CheckName(strings.Repeat("😀", 127) + "a"); msg != "" {
		t.Errorf("255 个 UTF-16 code unit 的 emoji 名字应放行，got %q", msg)
	}
	if msg := CheckName(strings.Repeat("😀", 128)); !strings.Contains(msg, "太长") {
		t.Errorf("256 个 UTF-16 code unit 的 emoji 名字应报太长，got %q", msg)
	}
}
