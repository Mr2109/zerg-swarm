// stub_test.go —— 替身（stub）完整性的四组判据（缺漏 #19）。
//
//	① 写 stub ⇒ 报错（判词含「stub 只读」）且源件零变化；
//	② meta 四格齐备（源件相对路径 / sha256 / 生成时间 / stub 版本）；
//	③ 篡改茧内件 ⇒ VerifyStub rc=1 并点名；
//	④ 源件改了而 stub 未重生 ⇒ VerifyStub rc=1 并点名（漂移）。
package cocoon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stubTestFixture — 造一个「宿主 bin/zerg-stub + 空茧目录」的现场。
func stubTestFixture(t *testing.T, payload []byte) (root, src, dir string) {
	t.Helper()
	root = t.TempDir()
	srcDir := filepath.Join(root, "host", "bin")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("建源件目录失败: %v", err)
	}
	src = filepath.Join(srcDir, "zerg-stub")
	if err := os.WriteFile(src, payload, 0o755); err != nil {
		t.Fatalf("写源件失败: %v", err)
	}
	return root, src, filepath.Join(root, "cocoon")
}

// stubTestGen — 跑一次生成（基线：四格都齐）。
func stubTestGen(t *testing.T, root, src, dir string) *StubMeta {
	t.Helper()
	meta, err := GenerateStub(StubGenOptions{
		Dir:     dir,
		Source:  src,
		RelBase: filepath.Join(root, "host"),
		Version: StubVersion,
		Now:     time.Date(2026, 11, 5, 3, 4, 5, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("生成 stub 失败: %v", err)
	}
	return meta
}

// stubTestSHA — 现算一件的 sha256（测试里的「源件零变化」靠它）。
func stubTestSHA(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ② meta 四格齐备 + 落盘 0444 + 内容与源件逐字节相同。
func TestStubMetaHasFourCellsAndFileIsReadOnly(t *testing.T) {
	payload := []byte("#!/bin/sh\n# zerg stub v1\nexec exit 0\n")
	root, src, dir := stubTestFixture(t, payload)
	meta := stubTestGen(t, root, src, dir)

	if meta.SourcePath != "bin/zerg-stub" {
		t.Fatalf("source_path 应是相对基线 host/ 的 %q，得 %q", "bin/zerg-stub", meta.SourcePath)
	}
	if meta.SHA256 != stubTestSHA(t, src) {
		t.Fatalf("meta.sha256 与源件现算不符：%s vs %s", meta.SHA256, stubTestSHA(t, src))
	}
	if meta.GeneratedAt.IsZero() || meta.Version != StubVersion {
		t.Fatalf("生成时间/版本没落：%+v", meta)
	}
	if !meta.ReadOnly || meta.InnerPath != StubInnerPath {
		t.Fatalf("挂载口径没落成只读：readonly=%v inner=%q", meta.ReadOnly, meta.InnerPath)
	}

	// 四格必须是**盘上**的键（不是凭结构体推的）。
	raw, err := os.ReadFile(StubMetaPath(dir))
	if err != nil {
		t.Fatalf("读 stub.json 失败: %v", err)
	}
	var kv map[string]any
	if err := json.Unmarshal(raw, &kv); err != nil {
		t.Fatalf("stub.json 不是合法 JSON: %v", err)
	}
	for _, k := range []string{"source_path", "sha256", "generated_at", "version"} {
		v, ok := kv[k]
		if !ok || v == nil || v == "" {
			t.Fatalf("stub.json 缺格 %q（四格缺一格即不合格）：%s", k, raw)
		}
	}

	st, err := os.Stat(StubFilePath(dir))
	if err != nil {
		t.Fatalf("取不到茧内件状态: %v", err)
	}
	if st.Mode().Perm() != 0o444 {
		t.Fatalf("茧内件权限应是 0444（属主也写不动），得 %v", st.Mode().Perm())
	}
	got, _ := os.ReadFile(StubFilePath(dir))
	if string(got) != string(payload) {
		t.Fatalf("茧内件不是源件的逐字节副本：%q", got)
	}
}

// ① 写 stub ⇒ 报错（判词「stub 只读」）+ 盘上不动 + 源件零变化。
func TestStubWriteRefusedAndSourceUnchanged(t *testing.T) {
	payload := []byte("stub-binary-v1")
	root, src, dir := stubTestFixture(t, payload)
	stubTestGen(t, root, src, dir)
	srcBefore := stubTestSHA(t, src)

	// ①-a 包内唯一写入口：明确报错（✗ 静默成功）。
	err := WriteStub(dir, []byte("evil"))
	if !errors.Is(err, ErrStubReadOnly) {
		t.Fatalf("WriteStub 应返回 ErrStubReadOnly，得 %v", err)
	}
	if !strings.Contains(err.Error(), "stub 只读") {
		t.Fatalf("判词应含「stub 只读」，得 %q", err.Error())
	}

	// ①-b 真盘写：0444 ⇒ 内核先挡（root 跑测试时例外，跳过这一支）。
	if os.Geteuid() != 0 {
		if werr := os.WriteFile(StubFilePath(dir), []byte("evil"), 0o644); werr == nil {
			t.Fatal("0444 的茧内件竟然写成功了（只读没生效）")
		}
	}

	// ①-c 两件都没变。
	if got := stubTestSHA(t, StubFilePath(dir)); got != stubTestSHA(t, src) {
		t.Fatalf("写尝试后茧内件变了：%s", got)
	}
	if got := stubTestSHA(t, src); got != srcBefore {
		t.Fatalf("写尝试后**源件**变了：%s → %s", srcBefore, got)
	}

	// ①-d 挂载规范恒只读；可写规范一律拒（✗ 静默改成 ro）。
	m := StubMount(StubFilePath(dir))
	if !m.RO || m.Inner != StubInnerPath {
		t.Fatalf("StubMount 必须是 %s 的只读绑定，得 %+v", StubInnerPath, m)
	}
	if verr := ValidateStubMounts([]OrchestrateMount{m}); verr != nil {
		t.Fatalf("合法只读挂载被拒: %v", verr)
	}
	bad := OrchestrateMount{Host: StubFilePath(dir), Inner: StubInnerPath, RO: false}
	if verr := ValidateStubMounts([]OrchestrateMount{bad}); !errors.Is(verr, ErrStubReadOnly) {
		t.Fatalf("可写 stub 挂载应被拒（ErrStubReadOnly），得 %v", verr)
	}
	// 非 stub 挂载不受这条判据牵连。
	if verr := ValidateStubMounts([]OrchestrateMount{{Host: "/tmp/x", Inner: "/data", RO: false}}); verr != nil {
		t.Fatalf("非 stub 挂载不该被拒: %v", verr)
	}
}

// ③ 篡改茧内件 ⇒ rc=1 并点名（且源件那一项仍是 ok）。
func TestStubVerifyDetectsTamper(t *testing.T) {
	root, src, dir := stubTestFixture(t, []byte("stub-binary-v1"))
	stubTestGen(t, root, src, dir)

	if err := os.Chmod(StubFilePath(dir), 0o644); err != nil {
		t.Fatalf("chmod 失败: %v", err)
	}
	if err := os.WriteFile(StubFilePath(dir), []byte("evil-binary"), 0o644); err != nil {
		t.Fatalf("篡改失败: %v", err)
	}

	r := VerifyStub(dir)
	if rc := r.ExitCode(); rc != 1 {
		t.Fatalf("篡改后应 rc=1，得 %d（%+v）", rc, r.Checks)
	}
	named := false
	for _, c := range r.Failed() {
		if strings.Contains(c.Name, "茧内件") && strings.Contains(c.Detail, "被替换") {
			named = true
		}
	}
	if !named {
		t.Fatalf("rc=1 必须点名「茧内件 … 被替换」，得 %+v", r.Failed())
	}
	for _, c := range r.Checks {
		if strings.Contains(c.Name, "源件") && c.State != StubCheckOK {
			t.Fatalf("只改了茧内件，源件项不该红：%+v", c)
		}
	}
}

// ④ 源件改了而 stub 未重生 ⇒ rc=1 并点名「未重生」。
func TestStubVerifyDetectsSourceDrift(t *testing.T) {
	root, src, dir := stubTestFixture(t, []byte("stub-binary-v1"))
	meta := stubTestGen(t, root, src, dir)

	if err := os.WriteFile(src, []byte("stub-binary-v2"), 0o755); err != nil {
		t.Fatalf("改源件失败: %v", err)
	}
	r := VerifyStub(dir)
	if rc := r.ExitCode(); rc != 1 {
		t.Fatalf("源件漂移应 rc=1，得 %d（%+v）", rc, r.Checks)
	}
	named := false
	for _, c := range r.Failed() {
		if strings.Contains(c.Name, "源件") && strings.Contains(c.Detail, "未重生") {
			named = true
		}
	}
	if !named {
		t.Fatalf("rc=1 必须点名「源件 … 未重生」，得 %+v", r.Failed())
	}
	// 茧内件本身还是生成时那一份 ⇒ 那一项绿（两张判据互不冒充）。
	for _, c := range r.Checks {
		if strings.Contains(c.Name, "茧内件") && c.State != StubCheckOK {
			t.Fatalf("源件漂移不该让茧内件项红：%+v", c)
		}
	}
	// 重生后回到一致。
	if _, err := GenerateStub(StubGenOptions{
		Dir: dir, Source: src, RelBase: filepath.Join(root, "host"), Version: StubVersion,
	}); err != nil {
		t.Fatalf("重生失败: %v", err)
	}
	if rc := VerifyStub(dir).ExitCode(); rc != 0 {
		t.Fatalf("重生后应 rc=0，得 %d", rc)
	}
	_ = meta
}

// 四格缺一格 ⇒ 生成失败且零副作用（fail-closed）。
func TestStubGenerateFailsClosedOnMissingCell(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "zerg-stub")
	if err := os.WriteFile(src, []byte("x"), 0o755); err != nil {
		t.Fatalf("写源件失败: %v", err)
	}
	dir := filepath.Join(root, "cocoon")
	_, err := GenerateStub(StubGenOptions{Dir: dir, Source: src, Version: "  "})
	if !errors.Is(err, ErrStubMetaIncomplete) {
		t.Fatalf("缺版本应返回 ErrStubMetaIncomplete，得 %v", err)
	}
	if _, serr := os.Stat(dir); !os.IsNotExist(serr) {
		t.Fatalf("生成失败不该建茧目录（零副作用），stat err=%v", serr)
	}
	if _, serr := os.Stat(StubMetaPath(dir)); !os.IsNotExist(serr) {
		t.Fatalf("生成失败不该落 stub.json，stat err=%v", serr)
	}

	// 源件不是普通件 ⇒ 拒。
	if _, err := GenerateStub(StubGenOptions{Dir: dir, Source: root, Version: StubVersion}); !errors.Is(err, ErrStubMetaIncomplete) &&
		!strings.Contains(err.Error(), "不是普通件") {
		t.Fatalf("源件是目录时应拒，得 %v", err)
	}
}

// meta 被改成「可写」⇒ 复核判不符（口径被改写本身就是完整性事件）。
func TestStubVerifyRejectsRewrittenReadOnlyFlag(t *testing.T) {
	root, src, dir := stubTestFixture(t, []byte("stub-binary-v1"))
	stubTestGen(t, root, src, dir)

	m, err := LoadStubMeta(dir)
	if err != nil {
		t.Fatalf("读 meta 失败: %v", err)
	}
	m.ReadOnly = false
	body, _ := json.MarshalIndent(m, "", "  ")
	body = append(body, '\n')
	if err := os.WriteFile(StubMetaPath(dir), body, 0o644); err != nil {
		t.Fatalf("改写 meta 失败: %v", err)
	}
	r := VerifyStub(dir)
	if rc := r.ExitCode(); rc != 1 {
		t.Fatalf("readonly=false 应 rc=1，得 %d（%+v）", rc, r.Checks)
	}
}
