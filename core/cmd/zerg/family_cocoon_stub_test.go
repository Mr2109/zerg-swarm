package main

// family_cocoon_stub_test.go —— 茧内替身（stub）完整性的**命令面**判据（缺漏 #19）。
//
// 包内判据在 `core/internal/cocoon/stub_test.go`（生成/写拒/篡改/漂移四组）；
// 本件只钉「接线」：`open` 真的生成并登记、`status verify <id>` 真的按 rc 报并点名。
//
//	① open + stub 源件 ⇒ meta.stub 四格齐 + 茧内件 0444；
//	② status verify ⇒ rc=0；
//	③ 篡改茧内件 ⇒ rc=1 且 stderr 点名「茧内件 … 被替换」；
//	④ 源件改了而 stub 未重生 ⇒ rc=1 且点名「源件 … 未重生」；
//	⑤ 源件不可用 ⇒ open 拒执（rc=1 · fail-closed，✗ 起个没有替身的茧糊过去）。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// cssSetup — 在 ccLifeSetup 的沙箱上再放一份 stub 源件，并把 open 的替身档指向它。
func cssSetup(t *testing.T) (proj, base, src string) {
	t.Helper()
	proj, _ = ccLifeSetup(t)
	base = filepath.Dir(proj)
	src = filepath.Join(base, "host", "zerg-stub")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatalf("建 stub 源件目录失败: %v", err)
	}
	if err := os.WriteFile(src, []byte("#!/bin/sh\n# zerg stub v1\nexec exit 0\n"), 0o755); err != nil {
		t.Fatalf("写 stub 源件失败: %v", err)
	}
	t.Setenv("ZERG_COCOON_STUB_SRC", src)
	return proj, base, src
}

// cssOpen — 跑一次 open，返回茧 id（状态根里唯一那个目录名）。
func cssOpen(t *testing.T, proj string) string {
	t.Helper()
	rc, out, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj}, nil, nil)
	if rc != 0 {
		t.Fatalf("open 应 rc=0，得 %d\nstdout=%s\nstderr=%s", rc, out, errs)
	}
	ents, err := os.ReadDir(cocoonRoot())
	if err != nil {
		t.Fatalf("读状态根失败: %v", err)
	}
	var ids []string
	for _, e := range ents {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	if len(ids) != 1 {
		t.Fatalf("状态根里应恰好一个茧，得 %v", ids)
	}
	return ids[0]
}

// cssVerify — 跑 `cocoon status verify <id>`。
func cssVerify(t *testing.T, id string) (int, string, string) {
	t.Helper()
	inv := &invocation{
		path: []string{"cocoon", "status"},
		orig: []string{"cocoon", "status", "verify", id},
	}
	var o, e strings.Builder
	rc := cmdCocoonStatus(inv, &o, &e)
	return rc, o.String(), e.String()
}

// ①② open 生成替身（四格齐 · 0444 · 只读口径）+ status verify 判一致。
func TestCocoonStubOpenAndVerifyOK(t *testing.T) {
	proj, _, src := cssSetup(t)
	id := cssOpen(t, proj)
	dir := cocoonMetaDir(id)

	m, err := cocoonReadMeta(cocoon.MetaPath(dir))
	if err != nil {
		t.Fatalf("读 meta 失败: %v", err)
	}
	if m.Stub == nil {
		t.Fatal("meta.stub 没落盘（四格没登记 ⇒ 事后无从复核来源）")
	}
	for name, v := range map[string]string{
		"source_path": m.Stub.SourcePath,
		"sha256":      m.Stub.SHA256,
		"version":     m.Stub.Version,
	} {
		if strings.TrimSpace(v) == "" {
			t.Fatalf("meta.stub 缺格 %s：%+v", name, m.Stub)
		}
	}
	if m.Stub.GeneratedAt.IsZero() {
		t.Fatalf("meta.stub 缺生成时间：%+v", m.Stub)
	}
	if !m.Stub.ReadOnly || m.Stub.InnerPath != cocoon.StubInnerPath {
		t.Fatalf("挂载口径不是只读：readonly=%v inner=%q", m.Stub.ReadOnly, m.Stub.InnerPath)
	}
	if m.Stub.SHA256 != cssSHA(t, src) {
		t.Fatalf("meta.stub.sha256 与源件现算不符：%s vs %s", m.Stub.SHA256, cssSHA(t, src))
	}
	st, serr := os.Stat(cocoon.StubFilePath(dir))
	if serr != nil {
		t.Fatalf("取不到茧内件: %v", serr)
	}
	if st.Mode().Perm() != 0o444 {
		t.Fatalf("茧内件应 0444，得 %v", st.Mode().Perm())
	}

	rc, out, errs := cssVerify(t, id)
	if rc != 0 {
		t.Fatalf("一致时应 rc=0，得 %d\nout=%s\nerr=%s", rc, out, errs)
	}
	if !strings.Contains(out, "结论：替身完整") {
		t.Fatalf("一致档应给结论行，得 %s", out)
	}
}

// ③ 篡改茧内件 ⇒ rc=1 并点名。
func TestCocoonStubVerifyDetectsTamper(t *testing.T) {
	proj, _, _ := cssSetup(t)
	id := cssOpen(t, proj)
	p := cocoon.StubFilePath(cocoonMetaDir(id))
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatalf("chmod 失败: %v", err)
	}
	if err := os.WriteFile(p, []byte("evil"), 0o644); err != nil {
		t.Fatalf("篡改失败: %v", err)
	}
	rc, out, errs := cssVerify(t, id)
	if rc != 1 {
		t.Fatalf("篡改应 rc=1，得 %d\nout=%s\nerr=%s", rc, out, errs)
	}
	if !strings.Contains(out, "被替换") || !strings.Contains(out, "茧内件") {
		t.Fatalf("rc=1 必须点名「茧内件 … 被替换」，得 %s", out)
	}
	if !strings.Contains(errs, "退码 1") {
		t.Fatalf("stderr 应说清退码 1，得 %s", errs)
	}
}

// ④ 源件改了而 stub 未重生 ⇒ rc=1 并点名（茧内件那一项仍绿）。
func TestCocoonStubVerifyDetectsSourceDrift(t *testing.T) {
	proj, _, src := cssSetup(t)
	id := cssOpen(t, proj)
	if err := os.WriteFile(src, []byte("#!/bin/sh\n# v2\nexec exit 0\n"), 0o755); err != nil {
		t.Fatalf("改源件失败: %v", err)
	}
	rc, out, errs := cssVerify(t, id)
	if rc != 1 {
		t.Fatalf("源件漂移应 rc=1，得 %d\nout=%s\nerr=%s", rc, out, errs)
	}
	if !strings.Contains(out, "未重生") || !strings.Contains(out, "源件") {
		t.Fatalf("rc=1 必须点名「源件 … 未重生」，得 %s", out)
	}
	if strings.Contains(out, "✗ 茧内件") {
		t.Fatalf("源件漂移不该把茧内件判红，得 %s", out)
	}
}

// ⑤ 源件不可用 ⇒ open 拒执（fail-closed），不产生 running 的茧。
func TestCocoonStubOpenFailsClosedOnBadSource(t *testing.T) {
	proj, _ := ccLifeSetup(t)
	t.Setenv("ZERG_COCOON_STUB_SRC", filepath.Join(filepath.Dir(proj), "host", "no-such-stub"))
	rc, _, errs := ccLifeRun(t, cmdCocoonOpen, []string{"cocoon", "open"}, []string{proj}, nil, nil)
	if rc != 1 {
		t.Fatalf("源件不可用应 rc=1，得 %d（%s）", rc, errs)
	}
	if !strings.Contains(errs, "生成茧内替身失败") {
		t.Fatalf("应点名「生成茧内替身失败」，得 %s", errs)
	}
}

// cssSHA — 现算一件的 sha256（与 cocoon.VerifyStub 同一口径）。
func cssSHA(t *testing.T, path string) string {
	t.Helper()
	data, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("读 %s 失败: %v", path, rerr)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
