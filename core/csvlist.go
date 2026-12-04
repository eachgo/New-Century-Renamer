package core

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The export/edit/import round trip, the modern form of xTools' "export
// file list, edit in your editor, import back to rename":
//
//   ncreamer export -o list.csv files...   (CSV columns: sha256,dir,name,new_name)
//   ... edit the new_name column anywhere ...
//   ncreamer import list.csv -apply        (files located by sha256)
//
// The fingerprint lets the import find the file even if its name column
// was renamed in the meantime, and detects edits to the file's content.

// FileSHA256 returns the hex sha256 of a file's content.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hashFile is the hashing seam ImportCSV uses. It exists so tests can count
// how many files an import opens and prove the directory scan is linear.
var hashFile = FileSHA256

// ExportCSV writes the list: sha256,dir,name,new_name. new_name starts as
// the current name, so an unedited row means "no change".
func ExportCSV(w io.Writer, files []string) error {
	bw := bomWriter(w)
	cw := csv.NewWriter(bw)
	if err := cw.Write([]string{"sha256", "dir", "name", "new_name"}); err != nil {
		return err
	}
	for _, f := range files {
		sum, err := FileSHA256(f)
		if err != nil {
			return err
		}
		dir, name := filepath.Split(f)
		dir = filepath.Clean(dir)
		if err := cw.Write([]string{sum, dir, name, name}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// UTF-8 BOM so Excel and editors pick the right encoding.
func bomWriter(w io.Writer) io.Writer {
	io.WriteString(w, "\xef\xbb\xbf")
	return w
}

// ImportCSV reads an edited list back and builds rename ops. Each row's
// file is located by trying dir/name first, then scanning the directory
// for a file whose sha256 matches. Rows whose content hash no longer
// matches, or whose new_name is empty or unchanged, become errors or no-ops.
func ImportCSV(path string) (plan []RenameOp, errs []error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, []error{err}
	}
	b = trimBOM(b)
	r := csv.NewReader(strings.NewReader(string(b)))
	r.FieldsPerRecord = 4
	rows, err := r.ReadAll()
	if err != nil {
		return nil, []error{fmt.Errorf("CSV 格式：%w", err)}
	}
	if len(rows) == 0 || strings.EqualFold(rows[0][0], "sha256") {
		rows = rows[1:] // header
	}
	claimed := map[string]bool{} // 内容相同的文件:一次只认领一个
	idx := dirFingerprints{}     // 每个目录只扫一遍:导回大量已改名文件时不再是 O(N²)
	for i, row := range rows {
		sum, dir, name, newName := row[0], row[1], row[2], row[3]
		op := RenameOp{Dir: dir, NewName: newName}
		// Excel 会截断、清空单元格;短指纹不能让 sum[:12] 之类的省略
		// 直接 panic,先给出能照着修的说明。
		sum, err := normalizeFingerprint(sum)
		if err != nil {
			op.Err = fmt.Errorf("第 %d 行：%w", i+2, err)
			op.ErrText = op.Err.Error()
			errs = append(errs, op.Err)
			plan = append(plan, op)
			continue
		}
		found, err := idx.locate(sum, dir, name, claimed)
		if err == nil {
			claimed[filepath.Join(dir, found)] = true
		}
		if err != nil {
			op.Err = fmt.Errorf("第 %d 行：%w", i+2, err)
			op.ErrText = op.Err.Error()
			errs = append(errs, op.Err)
			plan = append(plan, op)
			continue
		}
		op.OldName = found
		if newName == "" {
			op.Err = fmt.Errorf("第 %d 行：new_name 为空（留空不改名请与 name 相同）", i+2)
			op.ErrText = op.Err.Error()
			errs = append(errs, op.Err)
		}
		plan = append(plan, op)
	}
	preflight(plan)
	return plan, errs
}

// trimBOM strips every leading UTF-8 BOM: 编辑器重新保存常会再加一层,
// 两层 BOM 会让表头识别失败、把 header 当数据行
func trimBOM(b []byte) []byte {
	for len(b) >= 3 && b[0] == 0xef && b[1] == 0xbb && b[2] == 0xbf {
		b = b[3:]
	}
	return b
}

// normalizeFingerprint trims and validates a CSV fingerprint cell. The
// export writes 64 lowercase hex digits; editors may add spaces, change the
// case, or truncate the cell, and a malformed one must become a readable
// error rather than a slice out of range.
func normalizeFingerprint(sum string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(sum))
	if s == "" {
		return "", fmt.Errorf("sha256 指纹为空（单元格可能被清空或表格被截断），无法定位文件")
	}
	if len(s) != sha256.Size*2 {
		return "", fmt.Errorf("sha256 指纹长度不对（应为 64 位十六进制，实际 %d 位：%q）", len(s), shortFingerprint(s))
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", fmt.Errorf("sha256 指纹不是合法的十六进制：%q", shortFingerprint(s))
	}
	return s, nil
}

// shortFingerprint is used only in messages: never slice a fingerprint
// without checking its length first.
func shortFingerprint(sum string) string {
	if len(sum) > 12 {
		return sum[:12] + "…"
	}
	return sum
}

// dirFingerprints maps a directory to content hash -> file names. It is
// built lazily, once per directory, for the whole import: the old code
// re-read the directory and re-hashed every file for every row, which is
// O(N²) opens for a list of N renamed files.
type dirFingerprints map[string]map[string][]string

func (idx dirFingerprints) locate(sum, dir, name string, claimed map[string]bool) (string, error) {
	p := filepath.Join(dir, name)
	if !claimed[p] {
		if s, err := hashFile(p); err == nil && s == sum {
			return name, nil
		}
	}
	bySum, ok := idx[dir]
	if !ok {
		var err error
		bySum, err = buildDirFingerprints(dir)
		if err != nil {
			return "", err
		}
		idx[dir] = bySum
	}
	for _, cand := range bySum[sum] {
		full := filepath.Join(dir, cand)
		if !claimed[full] {
			return cand, nil
		}
	}
	return "", fmt.Errorf("找不到指纹 %s 的文件（内容已改动？）", shortFingerprint(sum))
}

func buildDirFingerprints(dir string) (map[string][]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("目录不可读 %s：%w", dir, err)
	}
	bySum := map[string][]string{}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		full := filepath.Join(dir, e.Name())
		if s, err := hashFile(full); err == nil {
			bySum[s] = append(bySum[s], e.Name())
		}
	}
	return bySum, nil
}

// locateByFingerprint keeps the old single-call entry point for callers
// (and tests) that locate one file at a time. ImportCSV uses the shared
// index above instead, so N rows scan each directory only once.
func locateByFingerprint(sum, dir, name string, claimed map[string]bool) (string, error) {
	return dirFingerprints{}.locate(sum, dir, name, claimed)
}
