// cli_publish_pending_test.go —— `zerg publish pending` 的**成对判据**（缺口 `GAP-20261027-02`）。
//
// 病：`publish` 族 9 条动作只有写动作（`run` / `mirror` / `snapshot-self-test`，前两条的
// `--dry-run` 也只是「预演写」）⇒「现在线上发到哪一代、manifest 与盘上件对不对得上」命令面答不了，
// 只能人肉翻 `dist/<版本>/release/manifest.json` 再逐件 `shasum`。
//
// 本件把三态退码与「逐项点名」钉死（夹具自建自管 · 不碰真仓、不写任何仓内件）：
//
//	① 正控 · 清单与盘上一致 ⇒ **rc=0**；三格行恰好 `version` / `artifacts` / `size` 三行，
//	   机器面 `--json field,declared,on_disk` 的 `items` 与之一一对应（kind=`PublishPending`）
//	② 负控 · 伪造缺失件 ⇒ **rc=1**，且行里**点名**那件（`field` 带件名 · `on_disk`=`缺失`），
//	   件数与总字节两行同时露出差（不许只给一个总布尔值）
//	③ 负控 · 读不到清单（无件 / 非法 JSON / 目录不在盘）⇒ **rc=8 且 stdout 0 字节**
//	   （不猜、不出半张表 —— 与 `publish tree has` 的树身份读不到同一条纪律）
//	④ 负控 · 多出件 + 体积不符 ⇒ **rc=1** 且各自点名
//	⑤ 写动作零回归：`publish set` / `publish tree has` / `publish preflight` / `publish mirror`
//	   缺参/缺确认时的原有退码不变（2），且 stdlib 侧不因新增只读动作而放行
//	⑥ 用法面：`--json` 少格 / 多格、多个位置参数 ⇒ rc=2 · stdout 0 字节；
//	   字段表与命令树登记同值（裸 `--json` 时 stderr 印出的三格）
//
// 落点：`package main_test` ＋ `zerg.RunForTest` —— 跑的是**当前源码**的行为。
package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// ppPendingRow —— 三格（**字段名逐字** = 命令树 `fields` 登记的那三个）。
type ppPendingRow struct {
	Field    string `json:"field"`
	Declared string `json:"declared"`
	OnDisk   string `json:"on_disk"`
}

// ppPendingEnvelope —— 机器面的最小信封（只取本件要判的两格）。
type ppPendingEnvelope struct {
	Kind  string         `json:"kind"`
	Items []ppPendingRow `json:"items"`
}

// ppPendingRun —— 跑当前源码，收（rc, stdout, stderr）。
func ppPendingRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb strings.Builder
	rc := zerg.RunForTest(argv, &out, &errb)
	return rc, out.String(), errb.String()
}

// ppPendingFixture —— 造一代合成发布件：
//
//	<tmp>/<版本>/release/{manifest.json, zerg-…}
//
// 清单键名与 `dist/<版本>/release/manifest.json` 逐字一致（`version` / `artifacts[].name` /
// `sha256` / `size`），✗ 不另造一套字段名。返回（release 目录, 件名 → 正文）。
func ppPendingFixture(t *testing.T, ver string, names ...string) (string, map[string]string) {
	t.Helper()
	rel := filepath.Join(t.TempDir(), ver, "release")
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatalf("建夹具目录 %s 失败：%v", rel, err)
	}
	bodies := map[string]string{}
	arts := []map[string]any{}
	for i, name := range names {
		body := "fixture-" + name + "-" + strconv.Itoa(i) + "\n"
		mustWrite(t, filepath.Join(rel, name), body)
		sum := sha256.Sum256([]byte(body))
		arts = append(arts, map[string]any{
			"name":   name,
			"sha256": hex.EncodeToString(sum[:]),
			"size":   len(body),
		})
		bodies[name] = body
	}
	manifest := map[string]any{
		"version":      ver,
		"tag":          "v" + ver,
		"commit":       strings.Repeat("a", 40),
		"source_sha":   strings.Repeat("b", 40),
		"dirty":        false,
		"build_time":   "2026-11-04T00:00:00Z",
		"generated_at": "2026-11-04T00:00:00Z",
		"artifacts":    arts,
	}
	b, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("序列化夹具清单失败：%v", err)
	}
	mustWrite(t, filepath.Join(rel, "manifest.json"), string(b)+"\n")
	return rel, bodies
}

// ppPendingFind —— 按 `field` 断言存在某一行（找不到 ⇒ 红，并把整张表打进失败信息）。
func ppPendingFind(t *testing.T, rows []ppPendingRow, field string) ppPendingRow {
	t.Helper()
	for _, r := range rows {
		if r.Field == field {
			return r
		}
	}
	t.Fatalf("三格表里没有 `field=%s` 这一行；实得：%+v", field, rows)
	return ppPendingRow{}
}

// ① 正控：清单与盘上一致 ⇒ rc=0；三行 `version`/`artifacts`/`size`，三格自洽。
func TestPublishPending_ConsistentTripleGridRC0(t *testing.T) {
	rel, bodies := ppPendingFixture(t, "2.5.99", "zerg-cli-darwin-arm64", "zerg-cli-linux-amd64")

	rc, out, errb := ppPendingRun(t, "publish", "pending", rel, "--json", "field,declared,on_disk")
	if rc != 0 {
		t.Fatalf("一致盘面应 rc=0，实得 rc=%d；stderr=%s", rc, errb)
	}
	var env ppPendingEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("`--json` 输出不是合法 JSON：%v；out=%q", err, out)
	}
	if env.Kind != "PublishPending" {
		t.Fatalf("kind 应为 `PublishPending`，实得 %q", env.Kind)
	}
	if len(env.Items) != 3 {
		t.Fatalf("一致盘面的三格表应恰好 3 行（version/artifacts/size），实得 %d 行：%+v", len(env.Items), env.Items)
	}
	if got := ppPendingFind(t, env.Items, "version"); got.Declared != "2.5.99" || got.OnDisk != "2.5.99" {
		t.Fatalf("version 行应为 2.5.99 ⟷ 2.5.99，实得 %+v", got)
	}
	if got := ppPendingFind(t, env.Items, "artifacts"); got.Declared != "2" || got.OnDisk != "2" {
		t.Fatalf("artifacts 行应为 2 ⟷ 2，实得 %+v", got)
	}
	var wantBytes int
	for _, b := range bodies {
		wantBytes += len(b)
	}
	if got := ppPendingFind(t, env.Items, "size"); got.Declared != strconv.Itoa(wantBytes) || got.OnDisk != strconv.Itoa(wantBytes) {
		t.Fatalf("size 行应为 %d ⟷ %d，实得 %+v", wantBytes, wantBytes, got)
	}
	// 一致时不许出现差异行（缺失/多出/不符都不该有）
	for _, r := range env.Items {
		if strings.Contains(r.OnDisk, "缺失") || strings.Contains(r.Declared, "未声明") || r.Declared != r.OnDisk {
			t.Fatalf("一致盘面不该有差异行，实得 %+v", r)
		}
	}
	// stdout 只该有这一份 JSON（✗ 不许夹带人面表格）
	if strings.Count(strings.TrimSpace(out), "\n") > 0 && !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Fatalf("`--json` 的 stdout 混进了非 JSON 行：%q", out)
	}
	// 退码与人面口径都要出现（人面在 stderr · 机器面在 stdout）
	if !strings.Contains(errb, "线上代次 = 2.5.99") || !strings.Contains(errb, "退码 0") {
		t.Fatalf("stderr 应报线上代次与退码 0，实得：%s", errb)
	}
}

// ② 负控：伪造缺失件 ⇒ rc=1，逐项点名（件名 + `缺失`），件数/字节两行同时露差。
func TestPublishPending_MissingArtifactPointsAtItRC1(t *testing.T) {
	rel, bodies := ppPendingFixture(t, "2.5.99", "zerg-cli-darwin-arm64", "zerg-cli-linux-amd64")
	missing := "zerg-cli-linux-amd64"
	if err := os.Remove(filepath.Join(rel, missing)); err != nil {
		t.Fatalf("移除夹具件失败：%v", err)
	}

	rc, out, errb := ppPendingRun(t, "publish", "pending", rel, "--json", "field,declared,on_disk")
	if rc != 1 {
		t.Fatalf("缺件应 rc=1，实得 rc=%d；stderr=%s", rc, errb)
	}
	var env ppPendingEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("`--json` 输出不是合法 JSON：%v；out=%q", err, out)
	}
	// 逐个点名：field 里带件名，on_disk 明写「缺失」
	var hit bool
	for _, r := range env.Items {
		if strings.Contains(r.Field, missing) {
			hit = true
			if r.OnDisk != "缺失" {
				t.Fatalf("点名行应写 `缺失`，实得 %+v", r)
			}
			if !strings.Contains(r.Declared, strconv.Itoa(len(bodies[missing]))) {
				t.Fatalf("点名行应带清单声明字节数，实得 %+v", r)
			}
		}
	}
	if !hit {
		t.Fatalf("三格表没点名缺失件 %q：%+v", missing, env.Items)
	}
	// 汇总两行也要跟着露差（✗ 不许只给一个总布尔）
	if got := ppPendingFind(t, env.Items, "artifacts"); got.Declared != "2" || got.OnDisk != "1" {
		t.Fatalf("件数行应为 2 ⟷ 1，实得 %+v", got)
	}
	if got := ppPendingFind(t, env.Items, "size"); got.Declared == got.OnDisk {
		t.Fatalf("缺件后总字节不该相等，实得 %+v", got)
	}
	if !strings.Contains(errb, "对不上") || !strings.Contains(errb, "退码 1") {
		t.Fatalf("stderr 应报差异项数与退码 1，实得：%s", errb)
	}
}

// ③ 负控：读不到清单 ⇒ rc=8 且 stdout 0 字节（无件 / 非法 JSON / 目录不在盘）。
func TestPublishPending_ManifestUnreadableRC8EmptyStdout(t *testing.T) {
	t.Run("无清单", func(t *testing.T) {
		dir := t.TempDir()
		rc, out, errb := ppPendingRun(t, "publish", "pending", dir)
		if rc != 8 {
			t.Fatalf("无清单应 rc=8，实得 rc=%d；stderr=%s", rc, errb)
		}
		if out != "" {
			t.Fatalf("rc=8 时 stdout 必须 0 字节（不出半张表），实得 %q", out)
		}
	})
	t.Run("非法JSON", func(t *testing.T) {
		rel, _ := ppPendingFixture(t, "2.5.99", "zerg-cli-darwin-arm64")
		mustWrite(t, filepath.Join(rel, "manifest.json"), "{\"version\": ")
		rc, out, errb := ppPendingRun(t, "publish", "pending", rel)
		if rc != 8 {
			t.Fatalf("非法 JSON 应 rc=8，实得 rc=%d；stderr=%s", rc, errb)
		}
		if out != "" {
			t.Fatalf("rc=8 时 stdout 必须 0 字节，实得 %q", out)
		}
	})
	t.Run("目录不在盘", func(t *testing.T) {
		rc, out, _ := ppPendingRun(t, "publish", "pending", filepath.Join(t.TempDir(), "没有这一代", "release"))
		if rc != 8 {
			t.Fatalf("目录不在盘应 rc=8，实得 rc=%d", rc)
		}
		if out != "" {
			t.Fatalf("rc=8 时 stdout 必须 0 字节，实得 %q", out)
		}
	})
}

// ④ 负控：多出件 + 体积不符 ⇒ rc=1 且各自点名。
func TestPublishPending_ExtraAndSizeMismatchRC1(t *testing.T) {
	rel, bodies := ppPendingFixture(t, "2.5.99", "zerg-cli-darwin-arm64", "zerg-cli-linux-amd64")
	// 体积不符：把清单声明的那件改短（sha256 与 size 双差）
	mustWrite(t, filepath.Join(rel, "zerg-cli-darwin-arm64"), bodies["zerg-cli-darwin-arm64"][:3])
	// 多出：盘上有、清单未声明
	mustWrite(t, filepath.Join(rel, "zerg-cli-plan9-mips"), "extra\n")

	rc, out, errb := ppPendingRun(t, "publish", "pending", rel, "--json", "field,declared,on_disk")
	if rc != 1 {
		t.Fatalf("多出+体积不符应 rc=1，实得 rc=%d；stderr=%s", rc, errb)
	}
	var env ppPendingEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("`--json` 输出不是合法 JSON：%v；out=%q", err, out)
	}
	sizeHit := false
	for _, r := range env.Items {
		if r.Field == "artifacts[zerg-cli-darwin-arm64].size" {
			sizeHit = true
			if r.Declared == r.OnDisk {
				t.Fatalf("体积不符行的两格不该相等：%+v", r)
			}
		}
	}
	if !sizeHit {
		t.Fatalf("没点名体积不符的件：%+v", env.Items)
	}
	extraHit := false
	for _, r := range env.Items {
		if strings.Contains(r.Field, "zerg-cli-plan9-mips") && r.Declared == "（未声明）" {
			extraHit = true
		}
	}
	if !extraHit {
		t.Fatalf("没点名多出件：%+v", env.Items)
	}
	// 件面口径：多出件计入盘上件数（清单 2 件 ⟷ 盘上 3 件）
	if got := ppPendingFind(t, env.Items, "artifacts"); got.Declared != "2" || got.OnDisk != "3" {
		t.Fatalf("件数行应为 2 ⟷ 3，实得 %+v", got)
	}
}

// ⑤ 写动作零回归：族内既有动作的缺参/缺确认退码不变（2），且 stdout 0 字节。
func TestPublishPending_WriteActionsNoRegression(t *testing.T) {
	// ★ 裸 `publish` 不再是「用法错」（空结果闸门 · 单字那一态）：单字输入走**族路由**
	//   rc=0 + 族内动作列表，**一个动作都不执行**（写面的 `--yes`/确认档仍在下面四条上逐条钉子）。
	if rc, out, errb := ppPendingRun(t, "publish"); rc != 0 || !strings.Contains(out, "族级用法") {
		t.Fatalf("裸 `publish` 应走族路由（rc=0 + 族内动作列表），实得 rc=%d · out=%q · stderr=%s", rc, out, errb)
	}
	cases := []struct {
		name string
		argv []string
	}{
		{"publish set 缺路径", []string{"publish", "set"}},
		{"publish tree has 缺参", []string{"publish", "tree", "has"}},
		{"publish preflight 缺目录", []string{"publish", "preflight"}},
		{"publish mirror 缺确认", []string{"publish", "mirror"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rc, out, errb := ppPendingRun(t, c.argv...)
			if rc != 2 {
				t.Fatalf("%v 原有退码应为 2（用法/确认门），实得 %d；stderr=%s", c.argv, rc, errb)
			}
			if out != "" {
				t.Fatalf("%v 用法错时 stdout 必须 0 字节，实得 %q", c.argv, out)
			}
		})
	}
	// 只读面不许被写面吞掉：新动作在命令表里必须仍可解析（不是「未知子命令」）
	rel, _ := ppPendingFixture(t, "2.5.99", "zerg-cli-darwin-arm64")
	if rc, _, errb := ppPendingRun(t, "publish", "pending", rel); rc != 0 {
		t.Fatalf("`publish pending` 应可解析并 rc=0，实得 rc=%d；stderr=%s", rc, errb)
	} else if strings.Contains(errb, "未知子命令") {
		t.Fatalf("`publish pending` 被判成未知子命令：%s", errb)
	}
}

// ⑥ 用法面与字段表：`--json` 只认三格；多给位置参数 ⇒ 2。
func TestPublishPending_JSONFieldContract(t *testing.T) {
	rel, _ := ppPendingFixture(t, "2.5.99", "zerg-cli-darwin-arm64")

	t.Run("缺指定格", func(t *testing.T) {
		rc, out, errb := ppPendingRun(t, "publish", "pending", rel, "--json", "field,declared")
		if rc != 2 || out != "" {
			t.Fatalf("只给两格应 rc=2 且 stdout 0 字节，实得 rc=%d out=%q stderr=%s", rc, out, errb)
		}
	})
	t.Run("多造字段名", func(t *testing.T) {
		rc, out, errb := ppPendingRun(t, "publish", "pending", rel, "--json", "field,declared,on_disk,bytes")
		if rc != 2 || out != "" {
			t.Fatalf("自造第四格应 rc=2 且 stdout 0 字节，实得 rc=%d out=%q stderr=%s", rc, out, errb)
		}
		if !strings.Contains(errb, "field,declared,on_disk") {
			t.Fatalf("stderr 应回显三格字段表（与命令树登记同值），实得：%s", errb)
		}
	})
	t.Run("多给位置参数", func(t *testing.T) {
		rc, out, _ := ppPendingRun(t, "publish", "pending", rel, rel)
		if rc != 2 || out != "" {
			t.Fatalf("两个位置参数应 rc=2 且 stdout 0 字节，实得 rc=%d out=%q", rc, out)
		}
	})
}
