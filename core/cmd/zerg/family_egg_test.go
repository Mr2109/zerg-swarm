package main

// family_egg_test.go —— `egg info` 的两面现读（P0 · 2026-11-04）成对判据：
//
//	① 名册与盘上一致        ⇒ identity_ok=true（bytes / sha256 都核得上）
//	② 名册过期（bytes 差）   ⇒ identity_ok=false ＋ 判词点名「名册过期」＋ `--check` rc=1
//	③ 被 fleet.yaml 引用     ⇒ references 非空（人面「模型引用」也点名）
//	④ 无任何引用            ⇒ references=[] ＋ references_basis 写明扫了哪些源
//
// ★ 每条都**隔离两个配置源**（`HOME` / `ZERG_REPO_ROOT` 指向 t.TempDir）—— 否则会读到本机真配置，
// 判据就变成"碰巧对"，换个环境必假绿。名册一律写 `eggstore.RosterFileName`（真名册格式）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/store/eggstore"
)

// eggInfoEnv —— 一套隔离环境：卵库根 / 假 HOME / 假仓库根（各源都可读、默认零命中）。
func eggInfoEnv(t *testing.T) (root, home, repoRoot string) {
	t.Helper()
	dir := t.TempDir()
	root = filepath.Join(dir, "store")
	home = filepath.Join(dir, "home")
	repoRoot = filepath.Join(dir, "repo")
	for _, d := range []string{root, filepath.Join(home, "agent"), filepath.Join(repoRoot, "gateway")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("建目录 %s：%v", d, err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("ZERG_REPO_ROOT", repoRoot)
	// 两源都"读得到、零命中" ⇒ `references: []` 才有「扫过、没人用」的含义。
	if err := os.WriteFile(filepath.Join(home, "agent", "agent_models.yaml"), []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("写 agent_models 夹具：%v", err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "gateway", "fleet.yaml"), []byte("models:\n"), 0o644); err != nil {
		t.Fatalf("写 fleet 夹具：%v", err)
	}
	return root, home, repoRoot
}

// eggInfoWriteEgg —— 盘上造一枚 n 字节的 `.egg`，返回其 sha256（hex）。
func eggInfoWriteEgg(t *testing.T, root, name string, n int) string {
	t.Helper()
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('a' + i%26)
	}
	if err := os.WriteFile(filepath.Join(root, name+".egg"), b, 0o644); err != nil {
		t.Fatalf("写卵件：%v", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// eggInfoWriteRoster —— 写一条名册行（形状须过 Egg.Validate：name / sha256 / path / state 必填）。
func eggInfoWriteRoster(t *testing.T, root, name string, bytes int64, sha string) {
	t.Helper()
	rows := []map[string]any{{
		"name": name, "sha256": sha, "path": filepath.Join(root, name+".egg"),
		"state": "verified", "bytes": bytes, "refs": 0, "complete": true, "blocks": 1,
		"added_at": "2026-11-01T00:00:00Z", "updated_at": "2026-11-01T00:00:00Z",
	}}
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("组名册：%v", err)
	}
	if err := os.WriteFile(filepath.Join(root, eggstore.RosterFileName), b, 0o644); err != nil {
		t.Fatalf("写名册：%v", err)
	}
}

// eggInfoWriteComplete —— 写同代记录 `<root>/<名>/.complete`（打包/展开面的形状）。
func eggInfoWriteComplete(t *testing.T, root, name, sha string, n int64) {
	t.Helper()
	d := filepath.Join(root, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatalf("建展开记录目录：%v", err)
	}
	b, _ := json.Marshal(map[string]any{
		"version": 1, "egg": filepath.Join(root, name+".egg"),
		"egg_sha256": sha, "egg_bytes": n,
	})
	if err := os.WriteFile(filepath.Join(d, ".complete"), b, 0o644); err != nil {
		t.Fatalf("写 .complete：%v", err)
	}
}

// eggInfoInv —— 造一条 `egg info` 调用面（flags 逐字进 kv；位置参数只放卵名）。
func eggInfoInv(root, name string, fields []string, check bool) *invocation {
	args := []string{}
	if name != "" {
		args = append(args, name)
	}
	inv := &invocation{
		path: []string{"egg", "info"}, args: args,
		orig: append([]string{"egg", "info"}, args...),
		kv:   map[string][]string{"--root": {root}},
	}
	if check {
		inv.kv["--check"] = []string{"true"}
	}
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	return inv
}

// eggInfoJSON —— 跑一次机器面并解外层包封。
type eggInfoJSON struct {
	Items []struct {
		IdentityOK      *bool           `json:"identity_ok"`
		State           string          `json:"state"`
		Verdict         string          `json:"verdict"`
		References      json.RawMessage `json:"references"`
		ReferencesBasis string          `json:"references_basis"`
	} `json:"items"`
}

func eggInfoRunJSON(t *testing.T, root, name string) (eggInfoJSON, string, string, int) {
	t.Helper()
	inv := eggInfoInv(root, name, []string{"state", "verdict", "identity_ok", "references", "references_basis"}, false)
	var out, errb strings.Builder
	rc := cmdEggInfo(inv, &out, &errb)
	var got eggInfoJSON
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatalf("机器面不是 JSON：%v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errb.String())
	}
	return got, out.String(), errb.String(), rc
}

// ① 名册与盘上一致 ⇒ identity_ok=true（bytes ＋ sha256 都对得上）。
func TestEggInfoIdentityOKWhenRosterMatchesDisk(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	sha := eggInfoWriteEgg(t, root, "alpha", 4096)
	eggInfoWriteRoster(t, root, "alpha", 4096, sha)
	eggInfoWriteComplete(t, root, "alpha", sha, 4096)

	got, out, errb, rc := eggInfoRunJSON(t, root, "alpha")
	if rc != exitOK {
		t.Fatalf("rc=%d 期望 0\nstdout:\n%s\nstderr:\n%s", rc, out, errb)
	}
	if len(got.Items) != 1 || got.Items[0].IdentityOK == nil || !*got.Items[0].IdentityOK {
		t.Fatalf("identity_ok 应为 true：\n%s", out)
	}
	if got.Items[0].State != "verified" || got.Items[0].Verdict != "ok" {
		t.Fatalf("一致时 state/verdict 应保持 verified/ok，得到 %q/%q\n%s", got.Items[0].State, got.Items[0].Verdict, out)
	}

	// 人面同一结论（一句里带两边的数）。
	inv := eggInfoInv(root, "alpha", nil, false)
	var hout, herr strings.Builder
	if hrc := cmdEggInfo(inv, &hout, &herr); hrc != exitOK {
		t.Fatalf("人面 rc=%d\n%s\n%s", hrc, hout.String(), herr.String())
	}
	for _, want := range []string{"盘上现读  : ✓ 一致", "identity_ok=true", "判词      : ok"} {
		if !strings.Contains(hout.String(), want) {
			t.Fatalf("人面缺 %q：\n%s", want, hout.String())
		}
	}
}

// ② 名册过期（bytes 差 ＋ sha 差）⇒ identity_ok=false ＋ 判词点名「名册过期」＋ `--check` rc=1。
func TestEggInfoIdentityFalseWhenRosterStale(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	diskSHA := eggInfoWriteEgg(t, root, "example-35b-v2", 2048)    // 盘上现件
	rosterSHA := strings.Repeat("0", 64)                   // 名册还记着旧代
	eggInfoWriteRoster(t, root, "example-35b-v2", 1024, rosterSHA) // 名册 bytes / sha 都过期
	eggInfoWriteComplete(t, root, "example-35b-v2", diskSHA, 2048) // 同代记录 = 现件

	got, out, errb, rc := eggInfoRunJSON(t, root, "example-35b-v2")
	if rc != exitOK {
		t.Fatalf("`info` 机器面 rc=%d 期望 0（判红是判词的事，不是退码）\n%s\n%s", rc, out, errb)
	}
	if len(got.Items) != 1 || got.Items[0].IdentityOK == nil || *got.Items[0].IdentityOK {
		t.Fatalf("identity_ok 应为 false：\n%s", out)
	}
	if got.Items[0].State != "stale" {
		t.Fatalf("名册过期时 state 必须降级为 stale（✗ 不许再报 verified），得到 %q\n%s", got.Items[0].State, out)
	}

	// 人面：逐项点名「名册过期」，且不得再出现 `判词 : ok`。
	inv := eggInfoInv(root, "example-35b-v2", nil, false)
	var hout, herr strings.Builder
	if hrc := cmdEggInfo(inv, &hout, &herr); hrc != exitOK {
		t.Fatalf("人面 rc=%d\n%s\n%s", hrc, hout.String(), herr.String())
	}
	human := hout.String()
	for _, want := range []string{"名册 1024 B ≠ 盘上 2048 B（名册过期）", "identity_ok=false", "判词      : stale"} {
		if !strings.Contains(human, want) {
			t.Fatalf("人面缺 %q：\n%s", want, human)
		}
	}
	if strings.Contains(human, "判词      : ok") {
		t.Fatalf("名册过期仍报 ok（本单要治的假健康）：\n%s", human)
	}

	// `--check`：只读核对档，任一项不一致 ⇒ rc=1（不是 0）。
	cinv := eggInfoInv(root, "example-35b-v2", nil, true)
	var cout, cerr strings.Builder
	crc := cmdEggInfo(cinv, &cout, &cerr)
	if crc != exitFail {
		t.Fatalf("`egg info --check` rc=%d 期望 %d\nstdout:\n%s\nstderr:\n%s", crc, exitFail, cout.String(), cerr.String())
	}
	if !strings.Contains(cout.String(), "名册过期") || !strings.Contains(cout.String(), "✗ example-35b-v2") {
		t.Fatalf("`--check` 没逐项点名：\n%s", cout.String())
	}
}

// ③ 被 `gateway/fleet.yaml` 引用的蛋 ⇒ references 非空（人面「模型引用」也点名）。
func TestEggInfoReferencesFromFleet(t *testing.T) {
	root, _, repoRoot := eggInfoEnv(t)
	sha := eggInfoWriteEgg(t, root, "beta", 512)
	eggInfoWriteRoster(t, root, "beta", 512, sha)
	fleet := "models:\n" +
		"  beta-model:\n" +
		"    - { host: Mr2109, backend: cmd-only, egg: \"beta.egg\" }\n"
	if err := os.WriteFile(filepath.Join(repoRoot, "gateway", "fleet.yaml"), []byte(fleet), 0o644); err != nil {
		t.Fatalf("写 fleet 夹具：%v", err)
	}

	got, out, errb, rc := eggInfoRunJSON(t, root, "beta")
	if rc != exitOK {
		t.Fatalf("rc=%d\n%s\n%s", rc, out, errb)
	}
	var refs []map[string]any
	if err := json.Unmarshal(got.Items[0].References, &refs); err != nil {
		t.Fatalf("references 不是数组：%v\n%s", err, out)
	}
	if len(refs) != 1 || refs[0]["model"] != "beta-model" || refs[0]["source"] != "fleet_explicit" {
		t.Fatalf("fleet 引用没被认出：\n%s", out)
	}

	inv := eggInfoInv(root, "beta", nil, false)
	var hout, herr strings.Builder
	cmdEggInfo(inv, &hout, &herr)
	if !strings.Contains(hout.String(), "模型引用  : 1 处声明") || !strings.Contains(hout.String(), "beta-model") {
		t.Fatalf("人面没点名被谁引用：\n%s", hout.String())
	}
}

// ④ 无引用 ⇒ references=[]（真空数组）＋ references_basis 写明扫了哪些源。
func TestEggInfoReferencesEmptyWithBasis(t *testing.T) {
	root, home, repoRoot := eggInfoEnv(t)
	sha := eggInfoWriteEgg(t, root, "gamma", 256)
	eggInfoWriteRoster(t, root, "gamma", 256, sha)
	// 两个源都可读、都提到别的蛋 ⇒ gamma 的 references 必须是 []（不是 null、不是缺键）。
	if err := os.WriteFile(filepath.Join(home, "agent", "agent_models.yaml"),
		[]byte("other-model:\n  egg: other.egg\n"), 0o644); err != nil {
		t.Fatalf("写 agent_models 夹具：%v", err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "gateway", "fleet.yaml"),
		[]byte("models:\n  other-model:\n    - { host: Mr2109, egg: \"other.egg\" }\n"), 0o644); err != nil {
		t.Fatalf("写 fleet 夹具：%v", err)
	}

	got, out, errb, rc := eggInfoRunJSON(t, root, "gamma")
	if rc != exitOK {
		t.Fatalf("rc=%d\n%s\n%s", rc, out, errb)
	}
	if string(got.Items[0].References) != "[]" {
		t.Fatalf("无引用时 references 必须是 `[]`，得到 %q\n%s", string(got.Items[0].References), out)
	}
	if fmt.Sprint(got.Items[0].ReferencesBasis) == "" {
		t.Fatalf("references_basis 空 ⇒ 说不清扫了什么：\n%s", out)
	}
	for _, want := range []string{"gateway/fleet.yaml", "agent_models.yaml", "扫"} {
		if !strings.Contains(got.Items[0].ReferencesBasis, want) {
			t.Fatalf("references_basis 缺 %q：%s", want, got.Items[0].ReferencesBasis)
		}
	}
}

// ── refresh-roster（`GAP-20261104-03` 后半）──────────────────────────────────────────────────
//
// 判据形状（照本件 ①②③④ 的成对体例）：
//
//	① 缺省 = 干跑：逐项列差、rc=0、**名册一个字节没动**（连 prev 存档都不许出现）；
//	② `--yes`：先存 prev（{bytes, sha256, at}）→ 原子改名册 → 回读核对 ⇒ 那枚蛋 `egg info`
//	   转 identity_ok=true / state=verified，且 `egg info --check` rc=0；
//	③ 二跑幂等：零写（名册 ＋ prev 两件的内容都不变）；
//	④ 判不了的两种（无同代 `.complete` 却要改 bytes / 盘上缺件）⇒ 干跑只报，真跑 rc=8 且不改；
//	⑤ 卵件本身**一个字节没动**（同一份字节的 sha256 前后相等）。

// eggRefreshInv —— 造一条 `refresh-roster` 调用面（缺省干跑；yes 档同时置 kv 与 inv.yes）。
func eggRefreshInv(root, name string, yes bool, fields []string) *invocation {
	args := []string{}
	if name != "" {
		args = append(args, name)
	}
	inv := &invocation{
		path: []string{"egg", "refresh-roster"}, args: args,
		orig: append([]string{"egg", "refresh-roster"}, args...),
		kv:   map[string][]string{"--root": {root}},
	}
	if yes {
		// ★ 照 `parseInvocation` 的**真形态**：`--yes` 只置 `inv.yes`，**不进 `kv`**
		//   （早前这里顺手写了 kv ⇒ 真跑档「`hasFlag("--yes")` 永远 false」这个 bug 被夹具盖住）。
		inv.yes = true
	}
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	return inv
}

// eggRefreshRun —— 跑一次，返回 (rc, stdout, stderr)。
func eggRefreshRun(t *testing.T, inv *invocation) (int, string, string) {
	t.Helper()
	var out, errb strings.Builder
	rc := cmdEggRefreshRoster(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

// eggRefreshRead —— 读一件的原始字节（不存在 ⇒ nil）；用于「零写」的前后对拍。
func eggRefreshRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读 %s：%v", path, err)
	}
	return b
}

// ① 干跑 ≠ 改写：差异逐项列出，rc=0，名册 / prev 两件都不出现变化。
func TestEggRefreshRosterDryRunListsDiffAndWritesNothing(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	diskSHA := eggInfoWriteEgg(t, root, "example-35b-v2", 2048)
	rosterSHA := strings.Repeat("0", 64)
	eggInfoWriteRoster(t, root, "example-35b-v2", 1024, rosterSHA)
	eggInfoWriteComplete(t, root, "example-35b-v2", diskSHA, 2048)

	rosterPath := filepath.Join(root, eggstore.RosterFileName)
	prevPath := filepath.Join(root, eggRosterPrevFileName)
	before := eggRefreshRead(t, rosterPath)

	rc, out, errb := eggRefreshRun(t, eggRefreshInv(root, "example-35b-v2", false, nil))
	if rc != exitOK {
		t.Fatalf("干跑 rc=%d 期望 0\nstdout:\n%s\nstderr:\n%s", rc, out, errb)
	}
	for _, want := range []string{"1024 → 2048", "sha256", "对拍    : ✗ 2 项不一致", "需改写 1", "--yes"} {
		if !strings.Contains(out, want) {
			t.Fatalf("干跑人面缺 %q：\n%s", want, out)
		}
	}
	if got := eggRefreshRead(t, rosterPath); string(got) != string(before) {
		t.Fatalf("干跑改了名册（本单红线）：\n改前:\n%s\n改后:\n%s", before, got)
	}
	if b := eggRefreshRead(t, prevPath); b != nil {
		t.Fatalf("干跑写了 prev 存档（本单红线）：\n%s", b)
	}

	// 机器面：`meta.changed` 必须跟着「真写了几枚」走 —— 干跑一枚没写 ⇒ false
	// （✗ 跟着「列出了条目」走：那样干跑会自称改过，调用方会误以为已落盘）。
	rc, jout, jerr := eggRefreshRun(t, eggRefreshInv(root, "example-35b-v2", false, []string{"egg", "changed"}))
	if rc != exitOK {
		t.Fatalf("干跑 --json rc=%d\n%s\n%s", rc, jout, jerr)
	}
	var env struct {
		Meta  map[string]any   `json:"meta"`
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(jout), &env); err != nil {
		t.Fatalf("机器面不成 JSON：%v\n%s", err, jout)
	}
	if env.Meta["changed"] != false {
		t.Fatalf("干跑自称 meta.changed=%v（应 false）\n%s", env.Meta["changed"], jout)
	}
	if env.Items[0]["changed"] != true {
		t.Fatalf("干跑该说「名册与盘上有差」（items[0].changed 应 true）\n%s", jout)
	}
}

// ② `--yes`：存 prev → 原子改名册 → 回读核对 ⇒ `egg info` 双面转绿。
func TestEggRefreshRosterYesRewritesAndTurnsVerified(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	eggPath := filepath.Join(root, "example-35b-v2.egg")
	diskSHA := eggInfoWriteEgg(t, root, "example-35b-v2", 2048)
	rosterSHA := strings.Repeat("0", 64)
	eggInfoWriteRoster(t, root, "example-35b-v2", 1024, rosterSHA)
	eggInfoWriteComplete(t, root, "example-35b-v2", diskSHA, 2048)
	eggBytesBefore := eggRefreshRead(t, eggPath)

	rc, out, errb := eggRefreshRun(t, eggRefreshInv(root, "example-35b-v2", true, nil))
	if rc != exitOK {
		t.Fatalf("--yes rc=%d 期望 0\nstdout:\n%s\nstderr:\n%s", rc, out, errb)
	}
	for _, want := range []string{"回读    : identity_ok=true", "实改 1", "prev 存档"} {
		if !strings.Contains(out, want) {
			t.Fatalf("--yes 人面缺 %q：\n%s", want, out)
		}
	}

	r, err := eggstore.OpenRoster(filepath.Join(root, eggstore.RosterFileName))
	if err != nil {
		t.Fatalf("回读名册：%v", err)
	}
	e, ok := r.Get("example-35b-v2")
	if !ok {
		t.Fatalf("名册里 example-35b-v2 没了")
	}
	if e.Bytes != 2048 || e.SHA256 != diskSHA {
		t.Fatalf("名册未改成盘上真值：bytes=%d sha=%s（期望 2048 / %s）", e.Bytes, e.SHA256, diskSHA)
	}

	// prev 存档：被覆盖的那一组值（1024 / 旧 sha / 原 updated_at）必须留得住。
	pb := eggRefreshRead(t, filepath.Join(root, eggRosterPrevFileName))
	if pb == nil {
		t.Fatalf("没有 prev 存档 ⇒ 回溯断链")
	}
	var prev eggRosterPrev
	if err := json.Unmarshal(pb, &prev); err != nil {
		t.Fatalf("prev 存档不成 JSON：%v\n%s", err, pb)
	}
	pe, ok := prev.Entries["example-35b-v2"]
	if !ok {
		t.Fatalf("prev 存档里没有这枚蛋：\n%s", pb)
	}
	if pe.Bytes != 1024 || pe.SHA256 != rosterSHA || pe.At == "" {
		t.Fatalf("prev 记错：%+v", pe)
	}

	// 卵件本身：一个字节都没动（同一个 sha256）。
	sum := sha256.Sum256(eggRefreshRead(t, eggPath))
	if got := hex.EncodeToString(sum[:]); got != diskSHA {
		t.Fatalf("卵件被改了（sha256 %s ≠ 改前 %s）—— 本单红线", got, diskSHA)
	}
	if after := eggRefreshRead(t, eggPath); string(after) != string(eggBytesBefore) {
		t.Fatalf("卵件字节变了 —— 本单红线")
	}

	// ★ 目标准据的两面：`egg info` 与 `egg info --check`。
	got, iout, ierrb, irc := eggInfoRunJSON(t, root, "example-35b-v2")
	if irc != exitOK {
		t.Fatalf("refresh 后 `egg info` rc=%d\n%s\n%s", irc, iout, ierrb)
	}
	if got.Items[0].IdentityOK == nil || !*got.Items[0].IdentityOK {
		t.Fatalf("refresh 后 identity_ok 仍为 false：\n%s", iout)
	}
	if got.Items[0].State != "verified" || got.Items[0].Verdict != "ok" {
		t.Fatalf("refresh 后 state/verdict 应为 verified/ok，得到 %q/%q\n%s", got.Items[0].State, got.Items[0].Verdict, iout)
	}
	cinv := eggInfoInv(root, "example-35b-v2", nil, true)
	var cout, cerr strings.Builder
	if crc := cmdEggInfo(cinv, &cout, &cerr); crc != exitOK {
		t.Fatalf("refresh 后 `egg info --check` rc=%d 期望 0\n%s\n%s", crc, cout.String(), cerr.String())
	}
}

// ③ 二跑幂等：零写（名册 ＋ prev 两件的内容都不变）。
func TestEggRefreshRosterSecondRunIsNoop(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	diskSHA := eggInfoWriteEgg(t, root, "example-35b-v2", 512)
	eggInfoWriteRoster(t, root, "example-35b-v2", 512, diskSHA)
	eggInfoWriteComplete(t, root, "example-35b-v2", diskSHA, 512)

	rosterPath := filepath.Join(root, eggstore.RosterFileName)
	prevPath := filepath.Join(root, eggRosterPrevFileName)
	r1 := eggRefreshRead(t, rosterPath)
	p1 := eggRefreshRead(t, prevPath)

	rc, out, errb := eggRefreshRun(t, eggRefreshInv(root, "example-35b-v2", true, nil))
	if rc != exitOK {
		t.Fatalf("一致档 --yes rc=%d 期望 0\n%s\n%s", rc, out, errb)
	}
	if !strings.Contains(out, "无需改写") {
		t.Fatalf("一致档没说「无需改写」：\n%s", out)
	}
	if !strings.Contains(out, "实改 0") {
		t.Fatalf("一致档不该有实改：\n%s", out)
	}
	if got := eggRefreshRead(t, rosterPath); string(got) != string(r1) {
		t.Fatalf("一致档改了名册（应零写）：\n%s", got)
	}
	if got := eggRefreshRead(t, prevPath); string(got) != string(p1) {
		t.Fatalf("一致档写了 prev（应零写）：\n%s", got)
	}
}

// ④a 无同代 `.complete` 却要改 bytes ⇒ 干跑只报、真跑 rc=8 且不改名册。
func TestEggRefreshRosterBlocksWithoutSameGenComplete(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	eggInfoWriteEgg(t, root, "example-35b-v2", 2048)
	eggInfoWriteRoster(t, root, "example-35b-v2", 1024, strings.Repeat("0", 64))
	rosterPath := filepath.Join(root, eggstore.RosterFileName)
	before := eggRefreshRead(t, rosterPath)

	rc, out, errb := eggRefreshRun(t, eggRefreshInv(root, "example-35b-v2", false, nil))
	if rc != exitOK {
		t.Fatalf("干跑 rc=%d 期望 0\n%s\n%s", rc, out, errb)
	}
	if !strings.Contains(out, "无 `.complete`") || !strings.Contains(out, "不改") {
		t.Fatalf("干跑没点名「没有盘上 sha 依据 ⇒ 不改」：\n%s", out)
	}
	rc, out, errb = eggRefreshRun(t, eggRefreshInv(root, "example-35b-v2", true, nil))
	if rc != exitBlocked {
		t.Fatalf("真跑 rc=%d 期望 %d（判不了 ⇒ 不给结论）\n%s\n%s", rc, exitBlocked, out, errb)
	}
	if got := eggRefreshRead(t, rosterPath); string(got) != string(before) {
		t.Fatalf("判不了却改了名册：\n%s", got)
	}
}

// ④b 名册有、盘上缺件 ⇒ 干跑只报，真跑 rc=8，且不许删行、不许改写。
func TestEggRefreshRosterMissingEggOnDisk(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	eggInfoWriteRoster(t, root, "ghost", 1024, strings.Repeat("0", 64))
	rosterPath := filepath.Join(root, eggstore.RosterFileName)
	before := eggRefreshRead(t, rosterPath)

	rc, out, errb := eggRefreshRun(t, eggRefreshInv(root, "ghost", false, nil))
	if rc != exitOK {
		t.Fatalf("干跑 rc=%d 期望 0\n%s\n%s", rc, out, errb)
	}
	if !strings.Contains(out, "找不到") || !strings.Contains(out, "missing") {
		t.Fatalf("干跑没点名缺件：\n%s", out)
	}
	rc, _, _ = eggRefreshRun(t, eggRefreshInv(root, "ghost", true, nil))
	if rc != exitBlocked {
		t.Fatalf("缺件真跑 rc=%d 期望 %d", rc, exitBlocked)
	}
	if got := eggRefreshRead(t, rosterPath); string(got) != string(before) {
		t.Fatalf("缺件档改了名册：\n%s", got)
	}
}

// ⑤ 机器面：布尔格按真类型出（✗ 不缝成字符串），且回读后的结论点得出来。
func TestEggRefreshRosterJSONFaces(t *testing.T) {
	root, _, _ := eggInfoEnv(t)
	diskSHA := eggInfoWriteEgg(t, root, "example-35b-v2", 1024)
	eggInfoWriteRoster(t, root, "example-35b-v2", 512, strings.Repeat("1", 64))
	eggInfoWriteComplete(t, root, "example-35b-v2", diskSHA, 1024)

	fields := []string{"egg", "mode", "dry_run", "changed", "changed_fields", "roster_bytes", "disk_bytes", "disk_sha256", "identity_ok_before", "identity_ok_after", "written", "verdict"}
	inv := eggRefreshInv(root, "example-35b-v2", true, fields)
	rc, out, errb := eggRefreshRun(t, inv)
	if rc != exitOK {
		t.Fatalf("rc=%d\n%s\n%s", rc, out, errb)
	}
	var env struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("机器面不成 JSON：%v\n%s", err, out)
	}
	if len(env.Items) != 1 {
		t.Fatalf("应只出 1 格：\n%s", out)
	}
	it := env.Items[0]
	for _, k := range []string{"dry_run", "changed", "written", "identity_ok_before", "identity_ok_after"} {
		if _, ok := it[k].(bool); !ok {
			t.Fatalf("%q 应按真类型出布尔，得到 %T（%v）\n%s", k, it[k], it[k], out)
		}
	}
	if it["verdict"] != "written" || it["changed_fields"] != "bytes,sha256" {
		t.Fatalf("机器面判词不对：%v\n%s", it, out)
	}
	if it["disk_bytes"] != "1024" || it["roster_bytes"] != "512" {
		t.Fatalf("机器面读数不对：%v\n%s", it, out)
	}
}

// ── `GAP-20261104-03` 前半：名册外的被引用蛋 ⇒ 名册收录 / 单卵点名 / gc·release 拒删 ────────────
//
// 事故原形（2026-11-04）：配置写 `example-35b-v2.egg`（小写），盘上/名册是 `example-35b-v2.egg`；
// APFS 大小写不敏感 ⇒ 同一枚蛋，但逐字比对认不出 ⇒ `egg info` 报「名册外 / 引用 0」⇒ 照名册清旧蛋
// 把它删了 ⇒ 模型 503。这几条判据把「同一枚蛋」和「有人在用」都钉住。

// eggRosterWriteState —— 写一条指定态的名册行（GC 用例要 reclaimable；其余同 eggInfoWriteRoster）。
func eggRosterWriteState(t *testing.T, root, name, state string, bytes int64, sha string) {
	t.Helper()
	rows := []map[string]any{{
		"name": name, "sha256": sha, "path": filepath.Join(root, name+".egg"),
		"state": state, "bytes": bytes, "refs": 0, "complete": true, "blocks": 1,
		"added_at": "2026-11-01T00:00:00Z", "updated_at": "2026-11-01T00:00:00Z",
	}}
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("组名册：%v", err)
	}
	if err := os.WriteFile(filepath.Join(root, eggstore.RosterFileName), b, 0o644); err != nil {
		t.Fatalf("写名册：%v", err)
	}
}

// eggFleetWrite —— 写 `gateway/fleet.yaml`：一枚模型（host=Mr2109）声明引用 eggFile（逐字写，不改大小写）。
func eggFleetWrite(t *testing.T, repoRoot, model, eggFile string) {
	t.Helper()
	fleet := "models:\n" +
		"  " + model + ":\n" +
		"    - { host: Mr2109, backend: cmd-only, egg: \"" + eggFile + "\" }\n"
	if err := os.WriteFile(filepath.Join(repoRoot, "gateway", "fleet.yaml"), []byte(fleet), 0o644); err != nil {
		t.Fatalf("写 fleet 夹具：%v", err)
	}
}

// eggInfoJSONMap —— 机器面 → items（按字段名取，值类型照 selectJSON 的落法）。
func eggInfoJSONMap(t *testing.T, out string) []map[string]any {
	t.Helper()
	var env struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("机器面不成 JSON：%v\n%s", err, out)
	}
	return env.Items
}

func eggAnyStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// ① 名册面**收录**被模型配置引用的册外蛋：大小写不敏感算同一枚，引用者 id 点名，判词不再 ok。
func TestEggInfoRosterIncludesReferencedUnregistered(t *testing.T) {
	root, _, repoRoot := eggInfoEnv(t)
	sha := eggInfoWriteEgg(t, root, "alpha", 128)
	eggInfoWriteRoster(t, root, "alpha", 128, sha)
	// 盘上有、名册里没有；配置写小写 —— 事故原形的名字差一档。
	eggInfoWriteEgg(t, root, "example-35b-v2", 256)
	eggFleetWrite(t, repoRoot, "example-35b-v2", "example-35b-v2.egg")

	inv := eggInfoInv(root, "", []string{"egg", "state", "verdict", "registered", "references", "references_count"}, false)
	var out, errb strings.Builder
	rc := cmdEggInfo(inv, &out, &errb)
	if rc != exitOK {
		t.Fatalf("rc=%d 期望 0（名册面收录不是错）\n%s\n%s", rc, out.String(), errb.String())
	}
	items := eggInfoJSONMap(t, out.String())
	if len(items) != 2 {
		t.Fatalf("名册面应出 2 格（名册 1 ＋ 册外被引用 1），得到 %d：\n%s", len(items), out.String())
	}
	var un map[string]any
	for _, it := range items {
		if eggAnyStr(it["registered"]) == "false" {
			un = it
		}
	}
	if un == nil {
		t.Fatalf("册外那枚没被收录：\n%s", out.String())
	}
	if got := eggAnyStr(un["egg"]); got != "example-35b-v2" {
		t.Fatalf("册外行应报盘上真名 example-35b-v2（✗ 报配置里的小写），得到 %q\n%s", got, out.String())
	}
	if got := eggAnyStr(un["state"]); got != "unregistered" {
		t.Fatalf("册外行 state 应 unregistered（✗ 自称 verified），得到 %q", got)
	}
	if got := eggAnyStr(un["references_count"]); got != "1" {
		t.Fatalf("册外行 references_count 应 1（大小写不敏感归并），得到 %q\n%s", got, out.String())
	}
	raw, ok := un["references"].([]any)
	if !ok || len(raw) != 1 {
		t.Fatalf("册外行引用明细应 1 条：%v", un["references"])
	}
	ref0, _ := raw[0].(map[string]any)
	if ref0["host"] != "Mr2109" || ref0["model"] != "example-35b-v2" {
		t.Fatalf("引用者 id 没点名：%v", ref0)
	}

	// 人面：显式「名册外」段 + 实名叫引用者；判词 ✗ 不能再是 ok。
	hout, herr := &strings.Builder{}, &strings.Builder{}
	if hrc := cmdEggInfo(eggInfoInv(root, "", nil, false), hout, herr); hrc != exitOK {
		t.Fatalf("人面 rc=%d\n%s\n%s", hrc, hout.String(), herr.String())
	}
	human := hout.String()
	for _, want := range []string{"名册外被引用 1", "名册外  : 1 枚", "Mr2109/example-35b-v2", "判词  : unregistered"} {
		if !strings.Contains(human, want) {
			t.Fatalf("人面缺 %q：\n%s", want, human)
		}
	}
}

// ② 单卵面：名册外的被引用蛋 ⇒ rc=8（名册里确实没有）但点名引用者，✗ 只丢一句「没有这枚卵」。
func TestEggInfoNamesUnregisteredReferencedEgg(t *testing.T) {
	root, _, repoRoot := eggInfoEnv(t)
	p := filepath.Join(root, "example-35b-v2.egg")
	if err := os.WriteFile(p, []byte("egg"), 0o644); err != nil {
		t.Fatalf("写卵件：%v", err)
	}
	eggFleetWrite(t, repoRoot, "example-35b-v2", "example-35b-v2.egg")

	var out, errb strings.Builder
	rc := cmdEggInfo(eggInfoInv(root, "example-35b-v2", nil, false), &out, &errb)
	if rc != exitBlocked {
		t.Fatalf("rc=%d 期望 %d（名册里没有 ⇒ 不给「已登记」结论）\n%s\n%s", rc, exitBlocked, out.String(), errb.String())
	}
	human := out.String()
	for _, want := range []string{"名册外", "模型引用  : 1 处声明", "Mr2109/example-35b-v2", "判词      : unregistered"} {
		if !strings.Contains(human, want) {
			t.Fatalf("单卵面缺 %q：\n%s", want, human)
		}
	}
	if !strings.Contains(errb.String(), "模型配置声明引用它 1 处") {
		t.Fatalf("stderr 没点名引用：\n%s", errb.String())
	}
}

// ③ 事故原形反例：名册是 mixed case、查询是小写、配置写小写 ⇒ 同一枚蛋、引用数必须数得出来。
func TestEggInfoCaseInsensitiveNameIsSameEgg(t *testing.T) {
	root, _, repoRoot := eggInfoEnv(t)
	sha := eggInfoWriteEgg(t, root, "example-35b-v2", 512)
	eggInfoWriteRoster(t, root, "example-35b-v2", 512, sha)
	eggFleetWrite(t, repoRoot, "example-35b-v2", "example-35b-v2.egg")

	inv := eggInfoInv(root, "example-35b-v2", []string{"egg", "state", "verdict", "references_count", "registered"}, false)
	var out, errb strings.Builder
	rc := cmdEggInfo(inv, &out, &errb)
	if rc != exitOK {
		t.Fatalf("rc=%d 期望 0（大小写不同是同一枚蛋 —— 事故里就是这里认错）\n%s\n%s", rc, out.String(), errb.String())
	}
	items := eggInfoJSONMap(t, out.String())
	if len(items) != 1 {
		t.Fatalf("应恰 1 格：\n%s", out.String())
	}
	if got := eggAnyStr(items[0]["references_count"]); got != "1" {
		t.Fatalf("引用数应 1（✗ 0 —— 事故判据）：%s", out.String())
	}
	if got := eggAnyStr(items[0]["registered"]); got != "true" {
		t.Fatalf("名册里有 ⇒ registered=true，得到 %q", got)
	}
	if got := eggAnyStr(items[0]["state"]); got != "verified" {
		t.Fatalf("名册一致 ⇒ state 应 verified，得到 %q", got)
	}
}

// ④ `egg gc`：计划真删的卵被模型配置引用 ⇒ 干跑点名「拒删」、真跑 rc=8 且一枚不删。
func TestEggGCRefusesModelReferencedEgg(t *testing.T) {
	root, _, repoRoot := eggInfoEnv(t)
	sha := eggInfoWriteEgg(t, root, "example-35b-v2", 1024)
	eggRosterWriteState(t, root, "example-35b-v2", "reclaimable", 1024, sha)
	eggFleetWrite(t, repoRoot, "example-35b-v2", "example-35b-v2.egg")

	dry := &invocation{path: []string{"egg", "gc"}, kv: map[string][]string{"--root": {root}}, dryRun: true}
	dout, derr := &strings.Builder{}, &strings.Builder{}
	if rc := cmdEggGC(dry, dout, derr); rc != exitOK {
		t.Fatalf("干跑 rc=%d\n%s\n%s", rc, dout.String(), derr.String())
	}
	if !strings.Contains(dout.String(), "模型引用拒删") || !strings.Contains(dout.String(), "Mr2109/example-35b-v2") {
		t.Fatalf("干跑没点名拒删：\n%s", dout.String())
	}

	real := &invocation{path: []string{"egg", "gc"}, kv: map[string][]string{"--root": {root}, "--confirm": {root}}, yes: true, confirmGiven: true, confirm: root}
	rout, rerr := &strings.Builder{}, &strings.Builder{}
	if rc := cmdEggGC(real, rout, rerr); rc != exitBlocked {
		t.Fatalf("真跑 rc=%d 期望 %d（被引用的蛋一枚都不许删）\n%s\n%s", rc, exitBlocked, rout.String(), rerr.String())
	}
	if _, err := os.Stat(filepath.Join(root, "example-35b-v2.egg")); err != nil {
		t.Fatalf("真跑把被引用的卵删了：%v", err)
	}
	if !strings.Contains(rerr.String(), "被模型配置引用") {
		t.Fatalf("真跑没点名引用者：\n%s", rerr.String())
	}
}

// ⑤ `egg release`：名册外 ＋ 被模型引用 ＋ 有删件 ⇒ 拒删（release 是**先删件再解引用**）。
func TestEggReleaseRefusesUnregisteredReferencedEgg(t *testing.T) {
	root, _, repoRoot := eggInfoEnv(t)
	p := filepath.Join(root, "example-35b-v2.egg")
	if err := os.WriteFile(p, []byte("egg"), 0o644); err != nil {
		t.Fatalf("写卵件：%v", err)
	}
	eggFleetWrite(t, repoRoot, "example-35b-v2", "example-35b-v2.egg")

	inv := &invocation{
		path: []string{"egg", "release"}, args: []string{"example-35b-v2", "Mr2109/example-35b-v2", p},
		kv: map[string][]string{"--root": {root}}, yes: true,
	}
	var out, errb strings.Builder
	if rc := cmdEggRelease(inv, &out, &errb); rc != exitBlocked {
		t.Fatalf("rc=%d 期望 %d\n%s\n%s", rc, exitBlocked, out.String(), errb.String())
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("被引用的卵件被删了：%v", err)
	}
	if !strings.Contains(errb.String(), "被模型配置引用") {
		t.Fatalf("没点名引用者：\n%s", errb.String())
	}
}
