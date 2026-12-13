package core

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// exifJPEG 造一张只有 EXIF 段的最小 JPEG：SOI + APP1(Exif) + EOI。
// 不用入库大图片，字段完全可控——测试要验的是"读出来的键值对不对"，
// 而不是解码器能不能解像素。
//
// 偏移全部按字段长度算出来，不写死：写死过一版，换个机型名长度就撞上
// 断言里的常量，而失败信息指向的是夹具而不是被测代码。
func exifJPEG(t *testing.T, make_, model, dateTimeOriginal string) []byte {
	t.Helper()

	le := binary.LittleEndian
	// TIFF 布局（小端）：头 8 字节，IFD0 紧跟其后，然后是 IFD0 的
	// ASCII 值区，再是 ExifIFD，最后是 ExifIFD 的 ASCII 值区。
	const ifd0Off = 8
	ifd0Size := 2 + 4*12 + 4
	makeOff := uint32(ifd0Off + ifd0Size)
	modelOff := makeOff + uint32(len(make_)) + 1
	dtOff := modelOff + uint32(len(model)) + 1
	exifOff := dtOff + 20 // "YYYY:MM:DD HH:MM:SS" + NUL
	exifValOff := exifOff + 18

	var buf bytes.Buffer
	buf.WriteString("II")
	binary.Write(&buf, le, uint16(42))
	binary.Write(&buf, le, uint32(ifd0Off))

	binary.Write(&buf, le, uint16(4)) // 4 项，按 tag 升序
	type entry struct {
		tag, typ uint16
		count    uint32
		val      uint32
	}
	for _, e := range []entry{
		{0x010f, 2, uint32(len(make_)) + 1, makeOff},
		{0x0110, 2, uint32(len(model)) + 1, modelOff},
		{0x0132, 2, 20, dtOff},
		{0x8769, 4, 1, exifOff},
	} {
		binary.Write(&buf, le, e.tag)
		binary.Write(&buf, le, e.typ)
		binary.Write(&buf, le, e.count)
		binary.Write(&buf, le, e.val)
	}
	binary.Write(&buf, le, uint32(0)) // 无下一个 IFD

	buf.WriteString(make_)
	buf.WriteByte(0)
	buf.WriteString(model)
	buf.WriteByte(0)
	// DateTime 固定写一个"导出时间"，与 DateTimeOriginal 不同，
	// 用来验证 date 优先取拍摄时间。
	buf.WriteString("2022:01:01 00:00:00")
	buf.WriteByte(0)

	if uint32(buf.Len()) != exifOff {
		t.Fatalf("ExifIFD 起始于 %d，布局算出来是 %d", buf.Len(), exifOff)
	}
	binary.Write(&buf, le, uint16(1))
	binary.Write(&buf, le, uint16(0x9003))
	binary.Write(&buf, le, uint16(2))
	binary.Write(&buf, le, uint32(20))
	binary.Write(&buf, le, exifValOff)
	binary.Write(&buf, le, uint32(0)) // 无下一个 IFD
	buf.WriteString(dateTimeOriginal)
	buf.WriteByte(0)

	tiff := buf.Bytes()

	var jpg bytes.Buffer
	jpg.Write([]byte{0xFF, 0xD8}) // SOI
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	jpg.Write([]byte{0xFF, 0xE1})
	binary.Write(&jpg, binary.BigEndian, uint16(len(app1)+2))
	jpg.Write(app1)
	jpg.Write([]byte{0xFF, 0xD9}) // EOI
	return jpg.Bytes()
}

func writeFixture(t *testing.T, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractMetaEXIF(t *testing.T) {
	p := writeFixture(t, "IMG_0001.JPG", exifJPEG(t, "Canon", "Canon EOS R6", "2021:05:06 07:08:09"))
	m := ExtractMeta(p)
	if m == nil {
		t.Fatal("有 EXIF 的 JPEG 应读出元数据")
	}
	for k, want := range map[string]string{
		"make":     "Canon",
		"model":    "Canon EOS R6",
		"camera":   "Canon EOS R6",
		"date":     "2021-05-06",
		"datetime": "2021-05-06_07-08-09",
		"year":     "2021",
		"month":    "05",
		"day":      "06",
	} {
		if got := m[k]; got != want {
			t.Errorf("META:%s = %q, want %q", k, got, want)
		}
	}
}

// 只有 DateTime（没有 DateTimeOriginal）时仍要给出日期：老相机与
// 扫描件常常只写这一个。全零的 DateTimeOriginal 也必须回退。
func TestExtractMetaEXIFFallsBackToDateTime(t *testing.T) {
	jpg := exifJPEG(t, "Nikon", "D750", "0000:00:00 00:00:00")
	p := writeFixture(t, "scan.jpg", jpg)
	m := ExtractMeta(p)
	if m["date"] != "2022-01-01" {
		t.Fatalf("应回退到 DateTime, got %q", m["date"])
	}
	if m["datetime"] != "2022-01-01_00-00-00" {
		t.Fatalf("DateTime 回退时也应给出 datetime, got %q", m["datetime"])
	}
}

// 没有 EXIF 的图片返回 nil，模板整体回退原名——不能变成一个空名字。
func TestExtractMetaNoEXIFIsNilAndTemplateFallsBack(t *testing.T) {
	p := writeFixture(t, "plain.png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	if m := ExtractMeta(p); m != nil {
		t.Fatalf("无 EXIF 的图片应返回 nil, got %v", m)
	}
	rules, err := ParseRules([]string{"template=<META:date>_<META:camera><.EXT>"})
	if err != nil {
		t.Fatal(err)
	}
	plan, errs := RunPipeline(rules, []string{p})
	for _, e := range errs {
		t.Fatalf("无元数据不该报错: %v", e)
	}
	if plan[0].NewName != "plain.png" {
		t.Fatalf("无元数据应保持原名, got %q", plan[0].NewName)
	}
}

func TestParseEXIFTime(t *testing.T) {
	if _, ok := parseEXIFTime("0000:00:00 00:00:00"); ok {
		t.Fatal("全零的 EXIF 时间应视为无效")
	}
	if got, ok := parseEXIFTime("2021-05-06"); !ok || got.Year() != 2021 {
		t.Fatalf("应容忍 YYYY-MM-DD, got %v ok=%v", got, ok)
	}
}
