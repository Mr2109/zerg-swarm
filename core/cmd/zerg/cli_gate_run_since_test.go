// cli_gate_run_since_test.go —— `gate run --since` **转正**的**真二进制**判据（二～四 · 2026-11-05）。
//
// 与 `gate_run_since_test.go`（`package main` · 纯函数）分两包：本件用 `package main_test` ——
// 才能复用 `cli_exec_test.go`/`cli_gate_run_step_test.go` 的合成夹具与 `zergBinaryFromSource`
// （从**当前源码**现编 · ✗ 不碰 `bin/zerg` · 本批禁重编制品）。
//
// 钉三面：
//
//	② 帮助面：`gate run --help` 与 `help --all`（命令树 usage）两处都列 `--since`；
//	③ 拒执面：`--partial` 误输 ⇒ rc=2、stdout 0 字节、判词点名它不存在并指向 `--since`；
//	④ 默认面（双向）：未给 `--since` ⇒ **不读** `affected-map.json`；给了 ⇒ 必读（坏 map 即点名）。
//
// 另附 ① 的**真跑**格：`--since <夹具>` 仍走部分趟主链（基线缺席/叠并都是它自己的判词，不是「未知参数」）。
package main_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// sinceFixtureBody —— 合成门脚本：认得 `--list --json`（部分趟现读步集的机读面），并声明一步。
const sinceFixtureBody = `case " $* " in
  *" --list --json "*) printf '{"count":1,"steps":[{"name":"合成步"}]}\n'; exit 0 ;;
esac
add_step gates "合成步" tri "${REPO_ROOT}" "true"
`

// sinceCorruptMapBody —— 非法 JSON 的受影响面声明表（「谁读它」这件事因此可被观测）。
const sinceCorruptMapBody = `{ this is not json`

// ── ② 帮助面：`gate run --help` 与命令树（`help --all`）两处都列 `--since` ──
func TestGateRunHelpShowsSince(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, sinceFixtureBody)

	rc, out, errb := execCase(t, bin, root, "gate", "run", "--help")
	if rc != 0 {
		t.Fatalf("`gate run --help` 应 rc=0，得到 %d · stderr=%s", rc, errb)
	}
	for _, want := range []string{"--since", "只跑受影响面覆盖的步骤", "全量趟"} {
		if !strings.Contains(out, want) {
			t.Errorf("`gate run --help` 缺 %q —— 现读帮助：\n%s", want, out)
		}
	}
	// 命令树（usage 面）：只改帮助不改 usage 就是「半转正」⇒ 两处对拍。
	rc2, all, errb2 := execCase(t, bin, root, "help", "--all")
	if rc2 != 0 {
		t.Fatalf("`help --all` 应 rc=0，得到 %d · stderr=%s", rc2, errb2)
	}
	if !strings.Contains(all, "zerg gate run [--since") {
		t.Fatalf("命令树 usage 面必须列 `--since`（`help --all` 未见 `zerg gate run [--since`）")
	}
}

// ── ③ 拒执面：`--partial` 误输 ⇒ rc=2 + 指向 `--since`（不新增旗标、不 exec）──
func TestGateRunPartialTypoPointsToSince(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, sinceFixtureBody)
	for _, tail := range [][]string{{"--partial", "x"}, {"--partial=1"}} {
		argv := append([]string{"gate", "run"}, tail...)
		rc, out, errb := execCase(t, bin, root, argv...)
		if rc != 2 {
			t.Fatalf("%v ⇒ 用法错必退 2，得到 %d（stdout=%q stderr=%s）", tail, rc, out, errb)
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("%v ⇒ stdout 必须 0 字节（没跑任何步骤），得到 %q", tail, out)
		}
		for _, want := range []string{"--partial", "不存在", "--since"} {
			if !strings.Contains(errb, want) {
				t.Errorf("%v ⇒ 判词缺 %q（要**指名**它不存在并把用户指向 `--since`）· stderr=%s", tail, want, errb)
			}
		}
	}
}

// ── ④ 默认面：未给 `--since` ⇒ 不读 `affected-map.json`（双向反证）──
func TestGateRunDefaultPathDoesNotReadAffectedMap(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, sinceFixtureBody)
	// 坏 map：默认路径若读了，任何一条都该响亮失败 —— 现读必须一个字节都不读。
	mustWrite(t, filepath.Join(root, "scripts", "gates", "affected-map.json"), sinceCorruptMapBody)

	rc, out, errb := execCase(t, bin, root, "gate", "run", "--dry-run")
	if rc != 0 {
		t.Fatalf("未给 `--since` 的默认路径必须照跑（坏 map 也无关）—— 得到 rc=%d · stderr=%s", rc, errb)
	}
	if strings.Contains(out+errb, "affected-map") {
		t.Fatalf("默认路径**不读** `affected-map.json`，判词里不该出现它：stdout=%s stderr=%s", out, errb)
	}

	// 反读面：同一份坏 map，给 `--since` 就必读（基线趟齐备 ⇒ 走到声明表那一步）⇒ rc=8 且点名。
	base := filepath.Join(t.TempDir(), "base")
	mustWrite(t, filepath.Join(base, "results.tsv"), "PASS\t合成步\t0\t0\t"+filepath.Join(base, "x.log")+"\n")
	mustWrite(t, filepath.Join(base, "freshness.json"), `{"head":"0000000000000000000000000000000000000000","worktree_fp":"fp"}`)
	rc2, out2, errb2 := execCase(t, bin, root, "gate", "run", "--since", base, "--outdir", t.TempDir())
	if rc2 != 8 || !strings.Contains(errb2, "affected-map") {
		t.Fatalf("给了 `--since` ⇒ 必读声明表（坏 map ⇒ rc=8 点名），得到 rc=%d · stdout=%s · stderr=%s", rc2, out2, errb2)
	}
}

// ── ① 的**真跑**格：`--since <夹具>` 仍走部分趟主链（不是被前移校验拦成「未知旗标」）──
func TestGateRunSinceStillEntersPartialChain(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, sinceFixtureBody)

	// (a) 基线缺席 ⇒ 部分趟自己的 fail-closed 判词（rc=2 · 点名「基线」）。
	rc, out, errb := execCase(t, bin, root, "gate", "run", "--since", filepath.Join(t.TempDir(), "缺席"))
	if rc != 2 || !strings.Contains(errb, "基线") {
		t.Fatalf("`--since <缺席基线>` ⇒ 部分趟判词 rc=2 + 「基线」，得到 rc=%d · stdout=%s · stderr=%s", rc, out, errb)
	}
	if strings.Contains(errb, "未知参数") {
		t.Fatalf("`--since` **不许**再被判成未知参数（转正前的病）：%s", errb)
	}
	// (b) 叠并拒绝仍在原处（`--since` 与 `--scope` 同给 ⇒ rc=2 · 判在一切之前）。
	rc2, _, errb2 := execCase(t, bin, root, "gate", "run", "--since", "/tmp/x", "--scope", "gates")
	if rc2 != 2 || !strings.Contains(errb2, "叠并") {
		t.Fatalf("`--since` 与 `--scope` 叠并 ⇒ rc=2 + 「叠并」，得到 rc=%d · stderr=%s", rc2, errb2)
	}
}
