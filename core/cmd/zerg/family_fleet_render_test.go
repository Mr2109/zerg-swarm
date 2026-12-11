// family_fleet_render_test.go —— `zerg fleet render`（`cmdFleetRender` · E1 · 缺失项
// `GAP-20260927-172` 之正解）的成对自检（正控 + 负控 · 全在仓外临时夹具里跑，✗ 不碰真仓件）。
//
// 正控：干跑（`--preview-only`）rc=0 且**零写盘**；真写（`--emit --yes`）后现值 ⟷ 名册一致；
//
//	`--expect-no-changes` 在一致时 rc=0。★ 逐字断言：只换两段数据行、`models:`/注释逐字保留。
//
// 负控（**真红**）：① 现值漏项（`updates.nodes` 缺名册节点）⇒ `--expect-no-changes` rc=1 并点名；
//
//	② 现值字段漂移（host 改一个值）⇒ rc=1 并抄出「现读=… 名册=…」；③ `--emit` 缺 `--yes` ⇒ rc=2
//
//	且**一个字节都不写**；④ 档位互斥（`--emit`＋`--expect-no-changes` / `--emit`＋`--preview-only`）⇒ rc=2。
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// frFixture —— 造一棵**仓外**夹具：名册件（真源 2 节点）+ 投影件（fleet: 两节点齐、
// updates.nodes 只 1 条 ⇒ 现值本就带 C1 型漏项）。返回 (rosterPath, fleetPath, fleetBody)。
func frFixture(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	roster := "context: default\n" +
		"core: http://127.0.0.1:8580\n" +
		"nodes:\n" +
		"  x3:\n" +
		"    host: 10.0.0.2\n" +
		"    port: 8100\n" +
		"    os: ubuntu\n" +
		"    kind: ai\n" +
		"    ssh: g01@10.0.0.2\n" +
		"    root: /home/g01/zerg\n" +
		"    prefix: /home/g01/zerg/bin\n" +
		"    api: http://127.0.0.1:8580\n" +
		"    components: agentd\n" +
		"  ms01:\n" +
		"    host: 127.0.0.1\n" +
		"    port: 8100\n" +
		"    os: macos\n" +
		"    kind: work\n" +
		"    ssh: \"\"\n" +
		"    root: /repo\n" +
		"    prefix: /repo/bin\n" +
		"    api: http://127.0.0.1:8580\n" +
		"    components: core,agentd\n"
	rosterPath := filepath.Join(dir, "default.yaml")
	if err := os.WriteFile(rosterPath, []byte(roster), 0o644); err != nil {
		t.Fatal(err)
	}
	body := "# fleet.yaml\n" +
		"auth:\n" +
		"  token: \"\"\n" +
		"updates:\n" +
		"  # 投影源：真源 = ~/.zerg/contexts/default.yaml 的 nodes:\n" +
		"  check: true\n" +
		"  nodes:\n" +
		"    - { name: x" + "3, ssh: g01@10.0.0.2, root: /home/" + "g01/zerg, prefix: /home/" + "g01/zerg/bin, api: \"http://127.0.0.1:8580\", components: \"agentd\" }\n" +
		"models:\n" +
		"  m1: { host: x" + "3, backend: llama-server }\n" +
		"fleet:\n" +
		"  # 投影源：真源 = ~/.zerg/contexts/default.yaml 的 nodes:\n" +
		"  x" + "3: { host: 10.0.0.2, port: 8100, os: ubuntu, kind: ai }\n" +
		"  ms01: { host: 127.0.0.1, port: 8100, os: macos, kind: work }\n"
	fleetPath := filepath.Join(dir, "fleet.yaml")
	if err := os.WriteFile(fleetPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return rosterPath, fleetPath, body
}

// frInv —— 与解析面同形地手工落 args（`--roster` / `--path` 取值旗标 · 布尔走 kv · `--yes` 落字段）。
func frInv(rosterPath, fleetPath string, yes bool, flags ...string) *invocation {
	kv := map[string][]string{"--roster": {rosterPath}, "--path": {fleetPath}}
	for _, f := range flags {
		kv[f] = append(kv[f], "true")
	}
	return &invocation{path: []string{"fleet", "render"}, kv: kv, yes: yes}
}

// frSHA16 —— 件的 sha16（判「干跑零写盘 / 缺 --yes 不写」）。
func frSHA16(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(b)
	return fmt.Sprintf("%x", s)[:16]
}

// TestFleetRenderPreviewNoWrite —— 正控①：干跑只打印投影全文、rc=0、**一个字节都不写**。
func TestFleetRenderPreviewNoWrite(t *testing.T) {
	rosterPath, fleetPath, _ := frFixture(t)
	before := frSHA16(t, fleetPath)
	var out, errb bytes.Buffer
	rc := cmdFleetRender(frInv(rosterPath, fleetPath, false, "--preview-only"), &out, &errb)
	if rc != exitOK {
		t.Fatalf("干跑应 rc=0，得 rc=%d · stderr=%s", rc, errb.String())
	}
	if after := frSHA16(t, fleetPath); after != before {
		t.Fatalf("干跑**不该写盘**：写前 %s ⟷ 写后 %s", before, after)
	}
	got := out.String()
	// 尾换行逐字：夹具末行无换行 ⇒ 回渲也照旧
	if !strings.Contains(got, "  x3: { host: 10.0.0.2, port: 8100, os: ubuntu, kind: ai }\n") {
		t.Fatalf("投影全文缺 `fleet:` 的 x3 条（逐字）：\n%s", got)
	}
	if !strings.Contains(got, "    - { name: x3, ssh: g01@10.0.0.2, root: /home/g01/zerg, prefix: /home/g01/zerg/bin, api: \"http://127.0.0.1:8580\", components: agentd }\n") {
		t.Fatalf("投影全文缺 `updates.nodes` 的 x3 条（逐字）：\n%s", got)
	}
	// 两段里的**投影源注释**与 `models:` 必须在（判据 B 的声明面 + 别段逐字保留）
	for _, must := range []string{"# 投影源：真源 = ~/.zerg/contexts/default.yaml 的 nodes:", "models:", "  m1: { host: x3, backend: llama-server }"} {
		if !strings.Contains(got, must) {
			t.Fatalf("投影全文丢了 %q（注释/models: 必须逐字保留）", must)
		}
	}
}

// TestFleetRenderExpectNoChangesDrift —— 负控①：现值 `updates.nodes` 漏 ms01 ⇒ rc=1 并点名。
func TestFleetRenderExpectNoChangesDrift(t *testing.T) {
	rosterPath, fleetPath, _ := frFixture(t)
	var out, errb bytes.Buffer
	rc := cmdFleetRender(frInv(rosterPath, fleetPath, false, "--expect-no-changes"), &out, &errb)
	if rc != exitFail {
		t.Fatalf("漏项应 rc=1（漂移），得 rc=%d · stderr=%s", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "updates.nodes 缺名册里的 `ms01`") {
		t.Fatalf("判词应逐字点名漏项 ms01：%s", errb.String())
	}
}

// TestFleetRenderFieldDriftNamed —— 负控②：现值字段漂移 ⇒ rc=1 并抄出「现读=… 名册=…」。
func TestFleetRenderFieldDriftNamed(t *testing.T) {
	rosterPath, fleetPath, body := frFixture(t)
	drifted := strings.Replace(body, "x3: { host: 10.0.0.2,", "x3: { host: 10.9.9.9,", 1)
	if err := os.WriteFile(fleetPath, []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	rc := cmdFleetRender(frInv(rosterPath, fleetPath, false, "--expect-no-changes"), &out, &errb)
	if rc != exitFail {
		t.Fatalf("字段漂移应 rc=1，得 rc=%d · stderr=%s", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "fleet: `x3` 的 host 漂了") {
		t.Fatalf("判词应点名「fleet: `x3` 的 host 漂了」：%s", errb.String())
	}
}

// TestFleetRenderEmitYesThenConsistent —— 正控②：真写后现值 ⟷ 名册一致（rc=0）；
//
//	且**只换两段数据行**（`auth:`/`models:`/注释逐字保留）。
func TestFleetRenderEmitYesThenConsistent(t *testing.T) {
	rosterPath, fleetPath, before := frFixture(t)
	var out, errb bytes.Buffer
	rc := cmdFleetRender(frInv(rosterPath, fleetPath, true, "--emit"), &out, &errb)
	if rc != exitOK {
		t.Fatalf("真写应 rc=0，得 rc=%d · stderr=%s", rc, errb.String())
	}
	after, err := os.ReadFile(fleetPath)
	if err != nil {
		t.Fatal(err)
	}
	// 别段逐字保留（auth / models / 两段的投影源注释都在）
	for _, must := range []string{"auth:\n  token: \"\"\n", "# 投影源：真源 = ~/.zerg/contexts/default.yaml 的 nodes:", "models:\n  m1: { host: x3, backend: llama-server }\n"} {
		if !strings.Contains(string(after), must) {
			t.Fatalf("真写卷走了别段（%q 不在）：\n%s", must, string(after))
		}
	}
	// 写后断言：一致 ⇒ rc=0
	out.Reset()
	errb.Reset()
	rc = cmdFleetRender(frInv(rosterPath, fleetPath, false, "--expect-no-changes"), &out, &errb)
	if rc != exitOK {
		t.Fatalf("写后应一致 rc=0，得 rc=%d · stderr=%s", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "一致") {
		t.Fatalf("一致档应逐字报「一致」：%s", errb.String())
	}
	_ = before
}

// TestFleetRenderEmitRequiresYes —— 负控③：`--emit` 缺 `--yes` ⇒ rc=2（fail-closed）且零写盘。
func TestFleetRenderEmitRequiresYes(t *testing.T) {
	rosterPath, fleetPath, _ := frFixture(t)
	before := frSHA16(t, fleetPath)
	var out, errb bytes.Buffer
	rc := cmdFleetRender(frInv(rosterPath, fleetPath, false, "--emit"), &out, &errb)
	if rc != exitUsage {
		t.Fatalf("缺 --yes 应 rc=2，得 rc=%d · stderr=%s", rc, errb.String())
	}
	if after := frSHA16(t, fleetPath); after != before {
		t.Fatalf("缺 --yes 时**不许写盘**：写前 %s ⟷ 写后 %s", before, after)
	}
	if !strings.Contains(errb.String(), "缺 --yes") {
		t.Fatalf("判词应逐字含「缺 --yes」：%s", errb.String())
	}
}

// TestFleetRenderConflictFlags —— 负控④：档位互斥（两两）⇒ rc=2（与 `dryRunYesConflict` 同口径）。
func TestFleetRenderConflictFlags(t *testing.T) {
	rosterPath, fleetPath, _ := frFixture(t)
	for _, c := range []struct {
		name  string
		yes   bool
		flags []string
		want  string
	}{
		{"emit+expect", true, []string{"--emit", "--expect-no-changes"}, "emit_expect_conflict"},
		{"emit+preview", true, []string{"--emit", "--preview-only"}, "emit_preview_conflict"},
	} {
		var out, errb bytes.Buffer
		rc := cmdFleetRender(frInv(rosterPath, fleetPath, c.yes, c.flags...), &out, &errb)
		if rc != exitUsage {
			t.Fatalf("%s 应 rc=2，得 rc=%d · stderr=%s", c.name, rc, errb.String())
		}
		if !strings.Contains(errb.String(), c.want) {
			t.Fatalf("%s 判词应含 detail=%s：%s", c.name, c.want, errb.String())
		}
	}
}

// TestFleetRenderRosterUnreadable —— 不给结论档：真源读不到 ⇒ rc=8（✗ 别当 0）。
func TestFleetRenderRosterUnreadable(t *testing.T) {
	_, fleetPath, _ := frFixture(t)
	var out, errb bytes.Buffer
	rc := cmdFleetRender(frInv(filepath.Join(t.TempDir(), "nope.yaml"), fleetPath, false, "--preview-only"), &out, &errb)
	if rc != exitBlocked {
		t.Fatalf("真源读不到应 rc=8，得 rc=%d · stderr=%s", rc, errb.String())
	}
}
