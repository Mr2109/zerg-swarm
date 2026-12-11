// fleet_default_parity_test.go —— #17：「两处默认件读的是同一份 `gateway/fleet.yaml`」这一条**断言**。
//
// 病面：`check_nodes_roster.go` 的 `cnrDefaultFleet()` 与 `check_model_size_anchor.go` 的
// `cmsaDefaultFleet()` 各存一份默认件读取。两处今天都 = `<cwd>/gateway/fleet.yaml`（各自 `os.Getwd()`
// + 同一对字面量），同源是**事实**，但事实没有判据 ⇒ 任一侧改成别的路径（或换 `repoRoot` 口径）
// 都不会红。本件把这条事实落成可红的断言：
//
//	rc 0 = 两处默认件解析到同一路径（同源）
//	rc 1 = 不同源（漂移）—— 逐字点名两侧现值
//	rc 2 = 空路径 / 解析不出（不给结论，不当绿）
//
// ★ 只断言「同源」，不断言「指对」：两侧都按 cwd 解，从包目录里跑同样相等。所以另加一条
// 末段断言（两侧都必须以 `gateway/fleet.yaml` 收尾），把「指到别处也相等」这一种假绿挡住。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fleetDefaultParity —— 两处默认件的同源判定（退码口径见件头注释）。
func fleetDefaultParity(cnr, cmsa string) (int, string) {
	if strings.TrimSpace(cnr) == "" || strings.TrimSpace(cmsa) == "" {
		return 2, "空默认路径 ⇒ 不给结论"
	}
	a, err := filepath.Abs(cnr)
	if err != nil {
		return 2, "roster 侧默认件路径解析不出：" + err.Error()
	}
	b, err := filepath.Abs(cmsa)
	if err != nil {
		return 2, "anchor 侧默认件路径解析不出：" + err.Error()
	}
	if a != b {
		return 1, "不同源：roster=" + a + " ≠ anchor=" + b
	}
	const want = "gateway/fleet.yaml"
	if !strings.HasSuffix(filepath.ToSlash(a), want) {
		return 1, "两侧相等但都不是 " + want + " ⇒ 指到别处也相等（假绿）：" + a
	}
	return 0, "同源：" + a
}

// TestFleetDefaultPathsParity —— 现读：两处默认件必须同源且都落在 `gateway/fleet.yaml`。
func TestFleetDefaultPathsParity(t *testing.T) {
	rc, msg := fleetDefaultParity(cnrDefaultFleet(), cmsaDefaultFleet())
	t.Logf("rc=%d %s", rc, msg)
	if rc != 0 {
		t.Fatalf("两处默认件不同源（#17 判据红）：%s", msg)
	}
}

// TestFleetDefaultParityFourStates —— 四态夹具：同源/不同源 × 存在/缺失。
// 「存在」只影响门自己能不能判（缺失 ⇒ 门 rc=2），不影响同源判定本身。
func TestFleetDefaultParityFourStates(t *testing.T) {
	cases := []struct {
		name   string
		exists bool
		drift  bool // true = 模拟 anchor 侧路径漂移
		want   int
	}{
		{"same+exists", true, false, 0},
		{"same+missing", false, false, 0},
		{"diff+exists", true, true, 1},
		{"diff+missing", false, true, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root) // 两处默认件都按 cwd 解
			if c.exists {
				if err := os.MkdirAll(filepath.Join(root, "gateway"), 0o755); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				if err := os.WriteFile(filepath.Join(root, "gateway", "fleet.yaml"), []byte("fleet: {}\n"), 0o644); err != nil {
					t.Fatalf("write: %v", err)
				}
			}
			cnr, cmsa := cnrDefaultFleet(), cmsaDefaultFleet()
			if c.drift {
				cmsa += ".drift"
			}
			rc, msg := fleetDefaultParity(cnr, cmsa)
			t.Logf("[%s] rc=%d %s", c.name, rc, msg)
			if rc != c.want {
				t.Fatalf("[%s] rc=%d 期望 %d", c.name, rc, c.want)
			}
			if c.exists && !cnrIsFile(cnr) {
				t.Fatalf("[%s] 夹具自检：%s 应在盘上", c.name, cnr)
			}
		})
	}
	// 空路径 ⇒ 不给结论（2），不是绿。
	if rc, _ := fleetDefaultParity("", cmsaDefaultFleet()); rc != 2 {
		t.Fatalf("空路径应 rc=2，实得 %d", rc)
	}
}

// TestFleetDefaultParitySameButWrongTarget —— 负控：两侧**同时**漂到别处（相等但都不是
// `gateway/fleet.yaml`）⇒ 必须红。没有这一格，「相等」这条断言对「一起改错」是瞎的。
func TestFleetDefaultParitySameButWrongTarget(t *testing.T) {
	rc, msg := fleetDefaultParity("gateway/fleet.yml", "gateway/fleet.yml")
	t.Logf("rc=%d %s", rc, msg)
	if rc != 1 {
		t.Fatalf("两侧同时指错却 rc=%d ⇒ 断言没有咬合", rc)
	}
}
