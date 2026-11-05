package blob

// cas_symlink_test.go —— CAS 防 symlink 投毒（任务 cocoon-cas-safety）。
//
// 判据（验收「symlink 投毒 ⇒ 拒收并点名」）：
//
//	① 写侧：`objects/sha256/<aa>` 被换成指向别处的符号链接 ⇒ Put **拒收**，
//	   且错误里点名那条链接路径；链外目录**一个字节都不许新增**（真投毒面）。
//	② 读侧：对象路径被换成符号链接（指向宿主上的任意件）⇒ Open **拒读**，不跟随。
//	③ 对象路径上是目录/设备等非普通文件 ⇒ 拒收（与 ① 同一口径）。

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustSHA(t *testing.T, body string) string {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	r, err := s.PutBytes([]byte(body))
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	return r.SHA
}

// ① 目录链投毒：<root>/objects/sha256/<aa> 指向链外目录 ⇒ 必须拒收且点名。
func TestPutRejectsSymlinkedObjectDir(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	body := []byte("payload-through-symlinked-dir")
	sha := mustSHA(t, string(body))
	leaf := filepath.Join(root, "objects", "sha256", sha[:2])
	if err := os.RemoveAll(leaf); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, leaf); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	_, err = s.PutBytes(body)
	if err == nil {
		t.Fatalf("✗ 目录链被换成符号链接后 Put 仍成功（投毒面开着）")
	}
	if !strings.Contains(err.Error(), leaf) {
		t.Errorf("✗ 拒绝文案没点名链接路径 %s：%v", leaf, err)
	}
	if !strings.Contains(err.Error(), "符号链接") {
		t.Errorf("✗ 拒绝文案没说清是符号链接：%v", err)
	}
	// 链外目录不许出现任何东西。
	ents, _ := os.ReadDir(outside)
	if len(ents) != 0 {
		t.Errorf("✗ 写到链外目录去了：%v", ents)
	}
}

// ② 读侧投毒：对象路径被换成符号链接 ⇒ Open 必须拒读（不跟随到宿主任意件）。
func TestOpenRejectsSymlinkObject(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	body := []byte("the-real-object")
	res, err := s.PutBytes(body)
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	p, err := s.ObjectPath(res.SHA)
	if err != nil {
		t.Fatalf("ObjectPath: %v", err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("HOST SECRET"), 0o444); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Symlink(secret, p); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	f, err := s.Open(res.SHA)
	if err == nil {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(f)
		f.Close()
		t.Fatalf("✗ Open 跟随了符号链接，读到 %q（宿主件被 CAS 面泄漏）", buf.String())
	}
	if !strings.Contains(err.Error(), "符号链接") && !strings.Contains(err.Error(), "普通文件") {
		t.Errorf("✗ 拒绝文案没说清：%v", err)
	}

	// ③ 同一条链上的非普通文件（目录）也必须拒收。
	if _, err := s.PutBytes(body); err == nil {
		t.Errorf("✗ 对象路径是符号链接时 Put 仍成功")
	}
}

// ③ 正常路径不许被误伤：同一内容二次 Put 仍 dedupe 成功、Open 逐字原样。
func TestCASHappyPathUnchanged(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	body := []byte("x")
	r1, err := s.PutBytes(body)
	if err != nil {
		t.Fatalf("PutBytes#1: %v", err)
	}
	r2, err := s.PutBytes(body)
	if err != nil {
		t.Fatalf("PutBytes#2: %v", err)
	}
	if !r2.Deduped || r1.SHA != r2.SHA {
		t.Fatalf("dedupe 坏了：%+v / %+v", r1, r2)
	}
	f, err := s.Open(r1.SHA)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer f.Close()
	got, _ := os.ReadFile(f.Name())
	if string(got) != string(body) {
		t.Fatalf("读出字节不符：%q", got)
	}
}
