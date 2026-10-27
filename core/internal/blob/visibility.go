package blob

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ─────────────────────── 3b · 可见性 = 挂载 ───────────────────────
//
// 三条硬口径：
//
//	① **挂不上就看不见**：命名空间不是 ACL、不是查询过滤，而是「这个目录有没有被挂进茧」。
//	   ⇒ 计划里每个 ns 恰好一条挂载（源 = 该 ns 的视图目录，只读）。
//	② **按 ns 分前缀**：茧内落点 `/data/<ns>`；不同 ns 是两个不同的挂载点，
//	   跨 ns 没有共同祖先（除了 /data 本身，而 /data 不挂任何东西 ⇒ 空目录）。
//	③ **永不把宿主 CAS 路径交给应用**：视图里的件是硬链，但**路径**是视图路径；
//	   CAS 根既不在任何挂载源里，也不出现在计划/环境/清单里。
//
// ★ macOS 上没有 bind/nullfs/unionfs ⇒ 视图目录本身就是「可见面」；在 nsjail 档，
// 每条 Mount 由 backend 的 `--bindmount_ro` 落实（同一个 Plan 两种落地，判定不变）。

// Mount —— 一条挂载（与 `cocoon.OrchestrateMount` 同形，便于直接接编排面）。
type Mount struct {
	Host  string `json:"host"`
	Inner string `json:"inner"`
	RO    bool   `json:"ro"`
}

// Plan —— 一次「这个茧能看见哪些 ns」的完整计划。
type Plan struct {
	Mounts []Mount  `json:"mounts"`
	NS     []string `json:"ns"`
}

// MaxMounts —— 本机 mount 天花板（实测 ≈1k，先撞的是 diskimages-helper 的进程/内存）。
// 计划超过它就直接拒：宁可开不了茧，也不要开到一半把宿主拖死。
const MaxMounts = 900

// ErrCASExposed —— 任何「把 CAS 根交给应用」的路径都在这里被拒。
var ErrCASExposed = errors.New("blob: 拒绝把宿主 CAS 路径交给沙箱（可见性只能走视图挂载）")

// PlanVisibility —— 给一组 ns 出挂载计划。
func (f *Farm) PlanVisibility(nss []string) (Plan, error) {
	seen := map[string]bool{}
	var p Plan
	for _, ns := range nss {
		if !nameRe.MatchString(ns) {
			return Plan{}, fmt.Errorf("blob: 命名空间非法 %q", ns)
		}
		if seen[ns] {
			continue
		}
		seen[ns] = true
		view := f.ViewPath(ns)
		if !viewComplete(view) {
			return Plan{}, fmt.Errorf("blob: ns %q 的视图不完整或未建（%s）⇒ 拒挂（挂半套 = 假可见）", ns, view)
		}
		if err := f.assertNotCAS(view); err != nil {
			return Plan{}, err
		}
		p.Mounts = append(p.Mounts, Mount{Host: view, Inner: "/data/" + ns, RO: true})
		p.NS = append(p.NS, ns)
	}
	if len(p.Mounts) > MaxMounts {
		return Plan{}, fmt.Errorf("blob: 计划 %d 条挂载 > 上限 %d ⇒ 拒（3c 的 N→1 没生效？）", len(p.Mounts), MaxMounts)
	}
	return p, nil
}

// assertNotCAS —— 挂载源不许落在 CAS 根里（也不许经由符号链接绕进去）。
func (f *Farm) assertNotCAS(p string) error {
	cas := filepath.Clean(f.Store.Root)
	// 仓库根自身也可能在某层符号链接下（本机 /var → /private/var、临时目录即如此）：
	// 只解析待检路径、不解析仓库根 ⇒ 两边不同口径，符号链接绕过就判不出来。
	casReal := cas
	if r, err := filepath.EvalSymlinks(cas); err == nil {
		casReal = filepath.Clean(r)
	}
	under := func(x string) bool {
		return x == cas || strings.HasPrefix(x, cas+string(filepath.Separator)) ||
			x == casReal || strings.HasPrefix(x, casReal+string(filepath.Separator))
	}
	clean := filepath.Clean(p)
	if under(clean) {
		return fmt.Errorf("%w：%s", ErrCASExposed, p)
	}
	// 路径里若有一层符号链接指向 CAS，Clean 看不出来 ⇒ 解析后再判一次。
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		real = filepath.Clean(real)
		if under(real) {
			return fmt.Errorf("%w：%s → %s", ErrCASExposed, p, real)
		}
	}
	return nil
}

// AppPath —— 茧内可见件的宿主路径解析（给宿主侧辅助工具用，不给应用）。
//
// 只接受「视图里的一个 sha」；带分隔符 / 上跳 / 绝对路径一律拒 —— 否则
// `../<other-ns>/...` 就能穿到别人的视图（视图之间在同一父目录下）。
func (f *Farm) AppPath(ns, name string) (string, error) {
	if !nameRe.MatchString(ns) || !shaRe.MatchString(name) {
		return "", fmt.Errorf("blob: 名字非法（ns=%q name=%q）", ns, name)
	}
	p := filepath.Join(f.ViewPath(ns), name)
	if filepath.Dir(p) != filepath.Clean(f.ViewPath(ns)) {
		return "", fmt.Errorf("blob: 路径越界 %q", name)
	}
	if _, err := os.Lstat(p); err != nil {
		return "", fmt.Errorf("blob: ns %q 里没有 %s（知道 sha 也读不到未授权 ns）", ns, name)
	}
	return p, nil
}

// CheckNoCASInEnv —— 茧的环境面自查：任何值里出现 CAS 根 ⇒ 拒（0h/3b 的接缝）。
func (f *Farm) CheckNoCASInEnv(env map[string]string) error {
	cas := filepath.Clean(f.Store.Root)
	for k, v := range env {
		if strings.Contains(v, cas) {
			return fmt.Errorf("%w：env %s 含 CAS 路径", ErrCASExposed, k)
		}
	}
	return nil
}
