// family_cocoon_tree.go —— `zerg cocoon tree` / `zerg cocoon graph`（只读 · 应用树视图）。
//
// 病：`cocoon status` 只回答「这一枚茧活不活」，回答不了「这一枚茧里谁依赖谁、谁挂了、挂在哪一环」。
// depends_on 早在 spec 里声明、拓扑序也在加载时算好了（spec.Order），但**没有任何面把它画出来**。
//
// 判据（本仓既有口径，全部复用，不新造）：
//   - 契约：cocoon.LoadSpec（internal/cocoon/spec.go:427）
//   - 拓扑序：Spec.Order（spec.go:1143 由 depends_on 算出，依赖在前）
//   - 活体：childTreeAlive(pid)（main.go:206，EPERM 也算活）+ 端口 dial
//   - 退码：读出结论就是 0（dead 是有效结论）；判不了（meta/契约读不到）才 8
//
// 四态：healthy / stale / dead / unknown。
//
//	★ unknown 只有一个来源：**判不了**（无 Readiness 声明 / 端口未映射 / 依赖态未知）。
//	  ✗ 不许把「判不了」折成 healthy —— 那等于把故障藏起来。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
	"github.com/Mr2109/zerg-swarm/shared/protocol"
)

const (
	treeHealthy = "healthy"
	treeStale   = "stale"
	treeDead    = "dead"
	treeUnknown = "unknown"
)

var cocoonTreeFields = []string{"nodes", "edges", "health", "counts", "head"}
var cocoonGraphFields = []string{"nodes", "edges", "counts", "head"}

// cocoonTreeNode —— 树的一个节点（= 茧内的一个服务）。
type cocoonTreeNode struct {
	ID        string         `json:"id"`
	Version   string         `json:"version,omitempty"` // 茧版本（来自 Meta.Version，✗ 不是 Schema）
	Kind      string         `json:"kind"`              // service | cocoon
	Health    string         `json:"health"`
	PID       int            `json:"pid,omitempty"`
	Ports     map[int]int    `json:"ports,omitempty"`
	Deps      []string       `json:"deps,omitempty"`
	Why       string         `json:"why,omitempty"`
}

// cocoonTreeEdge —— 依赖边（from 依赖 to）。
type cocoonTreeEdge struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Condition string `json:"condition,omitempty"`
	Required  bool   `json:"required"`
}

// cocoonTreeBody —— 信封里的业务体（schema 由 protocol.StampJSON 首键插入）。
type cocoonTreeBody struct {
	Kind      string           `json:"kind"`
	Items     []cocoonTreeNode `json:"items"`
	Edges     []cocoonTreeEdge `json:"edges"`
	Meta      map[string]any   `json:"meta"`
	Warnings  []string         `json:"warnings"`
	Truncated bool             `json:"truncated"`
}

func cmdCocoonTree(inv *invocation, stdout, stderr io.Writer) int {
	return cocoonTreeRun(inv, stdout, stderr, "CocoonTree", cocoonTreeFields)
}

func cmdCocoonGraph(inv *invocation, stdout, stderr io.Writer) int {
	return cocoonTreeRun(inv, stdout, stderr, "CocoonGraph", cocoonGraphFields)
}

// cocoonTreeRun —— 两条命令共用的主体（差别只有 kind 与字段白名单）。
func cocoonTreeRun(inv *invocation, stdout, stderr io.Writer, kind string, allowed []string) int {
	id, sel, rc := cocoonTreeArgs(inv, allowed, stderr)
	if rc != 0 {
		return rc
	}
	metas, specs, err := cocoonTreeCollect(id)
	if err != nil {
		inv.setErr("failed", "cocoon_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: %v ⇒ 退码 8（判不了·不给结论）\n", progName, err)
		return exitBlocked
	}

	nodes, edges, warns := cocoonTreeBuild(metas, specs)
	counts := map[string]int{treeHealthy: 0, treeStale: 0, treeDead: 0, treeUnknown: 0}
	for _, n := range nodes {
		counts[n.Health]++
	}
	head := map[string]any{"cocoons": len(metas), "nodes": len(nodes), "edges": len(edges)}

	if len(sel) == 0 {
		// 人面：逐茧画缩进树。
		for i, m := range metas {
			fmt.Fprintf(stdout, "%s（%s · pid=%d）\n", m.ID, m.Phase, m.PID)
			for _, n := range nodes {
				if specs[i] == nil || !cocoonTreeHasService(specs[i], n.ID) {
					continue
				}
				mark := cocoonTreeMark(n.Health)
				fmt.Fprintf(stdout, "  %s %s", mark, n.ID)
				if n.Why != "" {
					fmt.Fprintf(stdout, "  ← %s", n.Why)
				}
				fmt.Fprintln(stdout)
			}
		}
		if len(nodes) == 0 {
			fmt.Fprintf(stdout, "空结果：没有任何茧或服务（非错）\n")
		}
		return exitOK
	}

	body := cocoonTreeBody{Kind: kind, Items: []cocoonTreeNode{}, Edges: []cocoonTreeEdge{}, Meta: map[string]any{}, Warnings: warns}
	if sel["nodes"] || sel["health"] {
		body.Items = nodes
	}
	if sel["edges"] {
		body.Edges = edges
	}
	if sel["counts"] {
		body.Meta["counts"] = counts
	}
	if sel["head"] {
		body.Meta["head"] = head
	}
	for k := range sel {
		if k == "health" {
			continue // health 是 nodes 的投影，不单独出键
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		inv.setErr("failed", "encode_failed", err.Error())
		return exitFail
	}
	fmt.Fprintln(stdout, string(protocol.StampJSON(raw)))
	return exitOK
}

func cocoonTreeHasService(s *cocoon.Spec, id string) bool {
	for _, svc := range s.Services {
		if svc.Name == id {
			return true
		}
	}
	return false
}

func cocoonTreeMark(h string) string {
	switch h {
	case treeHealthy:
		return "✓"
	case treeStale:
		return "~"
	case treeDead:
		return "✗"
	default:
		return "?"
	}
}

// cocoonTreeArgs —— 解析 `<id>? [--json <字段>]`；未知字段/未知旗标一律退 2 且 stdout 零字节。
func cocoonTreeArgs(inv *invocation, allowed []string, stderr io.Writer) (string, map[string]bool, int) {
	tail := inv.orig
	if len(inv.path) <= len(inv.orig) {
		tail = inv.orig[len(inv.path):]
	}
	id := ""
	sel := map[string]bool{}
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		if a == "--json" {
			if i+1 >= len(tail) {
				fmt.Fprintf(stderr, "✗ --json 缺字段名\n")
				return "", nil, exitUsage
			}
			i++
			for _, f := range strings.Split(tail[i], ",") {
				f = strings.TrimSpace(f)
				if !cocoonTreeAllowed(allowed, f) {
					fmt.Fprintf(stderr, "✗ 未知 --json 字段 %q（本命令只认：%s）\n", f, strings.Join(allowed, ","))
					return "", nil, exitUsage
				}
				sel[f] = true
			}
			continue
		}
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
			return "", nil, exitUsage
		}
		if id != "" {
			fmt.Fprintf(stderr, "✗ 只收一个茧 id（又给了 %q）⇒ 退码 2\n", a)
			return "", nil, exitUsage
		}
		id = a
	}
	if id != "" && !cocoonValidID(id) {
		fmt.Fprintf(stderr, "✗ 茧 id %q 非法 ⇒ 退码 2\n", id)
		return "", nil, exitUsage
	}
	return id, sel, exitOK
}

func cocoonTreeAllowed(allowed []string, f string) bool {
	for _, a := range allowed {
		if a == f {
			return true
		}
	}
	return false
}

// cocoonTreeCollect —— 收集茧与其契约。id 为空 ⇒ 全部茧。
func cocoonTreeCollect(id string) ([]*cocoon.Meta, []*cocoon.Spec, error) {
	ids := []string{}
	if id != "" {
		ids = append(ids, id)
	} else {
		root := cocoonRoot()
		entries, err := os.ReadDir(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil, nil // 还没建过茧：空树不是错
			}
			return nil, nil, fmt.Errorf("读不了茧状态根 %s：%w", root, err)
		}
		for _, e := range entries {
			if !e.IsDir() || !cocoonValidID(e.Name()) {
				continue
			}
			ids = append(ids, e.Name())
		}
		sort.Strings(ids)
	}

	metas := make([]*cocoon.Meta, 0, len(ids))
	specs := make([]*cocoon.Spec, 0, len(ids))
	skipped := 0
	for _, cid := range ids {
		cdir := cocoonMetaDir(cid)
		m, err := cocoonReadMeta(cocoon.MetaPath(cdir))
		if err != nil {
			// ★ 2026-12-12（实测）：把**源目录**（如 `cocoons/demo-app`，无 meta）当成茧 id ⇒
			//   整棵树报错退出，一条真茧都看不到。口径同 `cocoon ls`：无 meta 的目录不是茧
			//   （源目录/孤儿/坏账）⇒ **跳过并计数**，✗ 不打断整棵树；显式点名某 id 时仍按错报。
			// 回退优先：meta 读不到时先尝试读墓碑（cocoon rm 删目录后 meta 没了但墓碑在）。
			if tm, terr := cocoon.ReadTombstone(cocoonRoot(), cid); terr == nil {
				metas = append(metas, tm)
				specs = append(specs, nil)
				continue
			}
			if id == "" {
				skipped++
				continue
			}
			return nil, nil, fmt.Errorf("茧 %s 的 meta 读不到：%w", cid, err)
		}
		var sp *cocoon.Spec
		if m.SpecDir != "" {
			if s, lerr := cocoon.LoadSpec(filepath.Join(m.SpecDir, "cocoon.toml")); lerr == nil {
				sp = s
			}
		}
		metas = append(metas, m)
		specs = append(specs, sp)
	}
	if skipped > 0 {
		// 留痕：跳过的目录必须报出来（✗ 静默），与 `cocoon ls` 的口径一致。
		fmt.Fprintf(os.Stderr, "zerg: 跳过 %d 个无 meta 的目录（源目录/孤儿/坏账，不是茧）\n", skipped)
	}
	return metas, specs, nil
}

// cocoonTreeBuild —— 逐茧建节点/边，并按契约拓扑序做健康传播。
func cocoonTreeBuild(metas []*cocoon.Meta, specs []*cocoon.Spec) ([]cocoonTreeNode, []cocoonTreeEdge, []string) {
	nodes := []cocoonTreeNode{}
	edges := []cocoonTreeEdge{}
	warns := []string{}
	for i, m := range metas {
		sp := specs[i]
		if sp == nil {
			warns = append(warns, m.ID+"：契约读不到（spec_dir 空或 toml 读不了），只报茧级状态")
			nodes = append(nodes, cocoonTreeNode{
				ID: m.ID, Version: m.Version, Kind: "cocoon", PID: m.PID, Ports: m.Ports,
				Health: cocoonTreeCocoonHealth(m), Why: "无契约 ⇒ 判不了服务面",
			})
			continue
		}
		alive := m.PID > 0 && childTreeAlive(m.PID)
		base := map[string]string{}
		for _, svc := range sp.Services {
			base[svc.Name] = cocoonTreeServiceHealth(m, svc, alive)
		}
		// 拓扑序：依赖在前（spec.Order 已是拓扑序；缺则退回声明序）
		order := sp.Order
		if len(order) == 0 {
			for _, svc := range sp.Services {
				order = append(order, svc.Name)
			}
		}
		final := cocoonTreePropagate(base, sp, order)
		for _, name := range order {
			svc, ok := cocoonTreeService(sp, name)
			if !ok {
				continue
			}
			h, why := final[name], ""
			for _, dep := range svc.DependsOn {
				if final[dep] == treeDead && h != treeDead {
					why = "依赖 " + dep + " 已死"
				}
			}
			nodes = append(nodes, cocoonTreeNode{
				ID: name, Version: m.Version, Kind: "service", Health: h, PID: m.PID,
				Ports: m.Ports, Deps: svc.DependsOn, Why: why,
			})
			for _, dep := range svc.DependsOn {
				edges = append(edges, cocoonTreeEdge{From: name, To: dep, Required: true})
			}
		}
	}
	return nodes, edges, warns
}

// cocoonTreePropagate —— 沿拓扑序把依赖态传播到下游。
// 规则（设计稿 §23.4）：自身 dead 就是 dead；required 依赖 dead ⇒ 下游 stale（能力不全）；
// 任一依赖 unknown 且自身 healthy ⇒ unknown（✗ 不许把"判不了"报成健康）。
func cocoonTreePropagate(base map[string]string, sp *cocoon.Spec, order []string) map[string]string {
	final := make(map[string]string, len(base))
	for _, name := range order {
		svc, ok := cocoonTreeService(sp, name)
		if !ok {
			continue
		}
		h := base[name]
		for _, dep := range svc.DependsOn {
			dh := final[dep]
			switch {
			case dh == treeDead && h != treeDead:
				h = treeStale
			case dh == treeUnknown && h == treeHealthy:
				h = treeUnknown
			}
		}
		final[name] = h
	}
	return final
}

func cocoonTreeService(sp *cocoon.Spec, name string) (cocoon.ServiceSpec, bool) {
	for _, s := range sp.Services {
		if s.Name == name {
			return s, true
		}
	}
	return cocoon.ServiceSpec{}, false
}

// cocoonTreeServiceHealth —— 单服务基线态：无 Readiness ⇒ unknown（判不了，✗ 不报 healthy）。
func cocoonTreeServiceHealth(m *cocoon.Meta, svc cocoon.ServiceSpec, cocoonAlive bool) string {
	if !cocoonAlive {
		// ★ 2026-12-14（Mr2109 定 · 设计 v0.7 §6 / O20）：
		//   **没有 pid 不等于挂了** —— fake 等后端本来就不供进程（status 里 alive=false 并注"本后端不供进程"）。
		//   以前这里一律 dead ⇒ 实测示例虫茧两服务明明没事却全标 ✗（判据面在编结论）。
		//   口径：拿不到 pid ⇒ unknown（判不了）；有 pid 但进程没了 ⇒ dead（真挂）。
		if m.PID <= 0 {
			return treeUnknown
		}
		return treeDead
	}
	if svc.Readiness == nil || svc.Readiness.Port <= 0 {
		return treeUnknown
	}
	host, ok := m.Ports[svc.Readiness.Port]
	if !ok || host <= 0 {
		return treeUnknown
	}
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", host), 300*time.Millisecond)
	if err != nil {
		return treeDead
	}
	_ = c.Close()
	return treeHealthy
}

func cocoonTreeCocoonHealth(m *cocoon.Meta) string {
	if m.PID <= 0 {
		return treeDead
	}
	if !childTreeAlive(m.PID) {
		return treeDead
	}
	return treeHealthy
}
