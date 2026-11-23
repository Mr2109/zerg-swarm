package eggpkg

// sigblock_test.go —— 读端判据（与写端同源：magic/footer/sum 三处常量取值一致才读得出）。

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// writeSigBlock —— 按写端同形态造一枚尾块（测试夹具，✗ 不引生产写端）。
func writeSigBlock(t *testing.T, path string, body, bundle []byte) {
	t.Helper()
	sum := sha256.Sum256(bundle)
	ft := make([]byte, sigFooterBytes)
	copy(ft[:8], SigBlockMagic)
	binary.LittleEndian.PutUint64(ft[8:], uint64(len(bundle)))
	out := append(append(append([]byte(nil), body...), bundle...), sum[:]...)
	out = append(out, ft...)
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadSignatureBundle(t *testing.T) {
	dir := t.TempDir()
	body := bytes.Repeat([]byte{'x'}, 1024)

	// ① 未签名 ⇒ ErrNoSigBlock（正常态之一，不是错误）
	plain := filepath.Join(dir, "plain.egg")
	if err := os.WriteFile(plain, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSignatureBundle(plain); err != ErrNoSigBlock {
		t.Fatalf("未签名卵应返回 ErrNoSigBlock，实得 %v", err)
	}

	// ② 已签名 ⇒ 原样取回
	signed := filepath.Join(dir, "signed.egg")
	bundle := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	writeSigBlock(t, signed, body, bundle)
	got, err := ReadSignatureBundle(signed)
	if err != nil {
		t.Fatalf("读已签名卵：%v", err)
	}
	if !bytes.Equal(got, bundle) {
		t.Fatalf("bundle 读回不符：%q", got)
	}

	// ③ 篡改 bundle 一字节（摘要不符）⇒ 必须报错（✗ 不许降级成未签名）
	bad := filepath.Join(dir, "bad.egg")
	raw, err := os.ReadFile(signed)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(body)+3] ^= 0xFF
	if err := os.WriteFile(bad, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSignatureBundle(bad); err == nil || err == ErrNoSigBlock {
		t.Fatalf("篡改后必须报「块坏」而非未签名，实得 %v", err)
	}
}
