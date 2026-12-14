// workbench_map_api.go —— 工作台 S4「全局迭代地图」的唯一数据出口（2026-12-13）。
//
// 目的（设计稿 S4）：**一张图看出哪条线卡住** —— 缺口 → 任务 → 提交三段连起来。
//
// 口径（不让前端各算一套）：
//   - 缺口：真源 `<状态目录>/zerg-cli-gaps.jsonl`（与 `zerg gap ls` / `/api/gaps` 同源）
//   - 任务：`<状态目录>/zerg-tasks.json`（主控持久化快照；只读，不抢调度器锁）
//   - 提交：`git log --name-only` 最近 N 条；任务提交由 subject `zerg(task-…) 第N步` 关联
//   - 卡住（stuck）三条判据，命中即列进 `stuck[]` 并给可读原因：
//     ① 任务处在非终态且停 >15min（不动）
//     ② 任务显示有步数但零提交（干了没落盘）
//     ③ 缺口「仍缺」且没有任何任务在跟（没人接）
//     ✗ 不猜：关联不上就写空数组，不按标题相似度硬连。
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// MapTask —— 地图上的任务节点。
type MapTask struct {
	ID      string   `json:"id"`
	Slice   string   `json:"slice,omitempty"`
	Status  string   `json:"status"`
	Machine string   `json:"machine,omitempty"`
	Steps   int      `json:"steps"`
	Done    int      `json:"done"`
	Commits []string `json:"commits,omitempty"`
	Stuck   string   `json:"stuck,omitempty"` // 非空 = 卡住原因
	// GapID —— 提交面 `--gap` 显式关联（✗ 不按 slice 子串猜 —— 实测全 0 关联）
	GapID     string    `json:"gap_id,omitempty"`
	CreatedAt time.Time `json:"-"`
	// UpdatedAt 只用于判「停多久」与排序，不走 JSON（时间格式由 At 一类的字段负责）
	UpdatedAt time.Time `json:"-"`
}

// MapGap —— 地图上的缺口节点。
type MapGap struct {
	ID      string   `json:"id"`
	Prio    string   `json:"prio,omitempty"`
	State   string   `json:"state"`
	Symptom string   `json:"symptom,omitempty"`
	Tasks   []string `json:"tasks,omitempty"`
	Stuck   string   `json:"stuck,omitempty"`
}

// MapCommit —— 提交节点。
type MapCommit struct {
	SHA     string   `json:"sha"`
	Subject string   `json:"subject"`
	At      string   `json:"at,omitempty"`
	Files   int      `json:"files"`
	Tasks   []string `json:"tasks,omitempty"`
}

// WorkbenchMap —— `GET /api/workbench/map` 的整体形状。
type WorkbenchMap struct {
	GeneratedAt string         `json:"generated_at"`
	Gaps        []MapGap       `json:"gaps"`
	Tasks       []MapTask      `json:"tasks"`
	Commits     []MapCommit    `json:"commits"`
	Stuck       []string       `json:"stuck"`
	Counts      map[string]int `json:"counts"`
}

// stuckIdleFor —— 非终态停多久算卡住（与停滞提示同一口径）。
const stuckIdleFor = 15 * time.Minute

var mapTerminal = map[string]bool{
	"done": true, "failed": true, "cancelled": true, "terminated": true, "superseded": true,
}

// WorkbenchMapHandler —— GET /api/workbench/map[?commits=20]
func (h *Handlers) WorkbenchMapHandler(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	out := WorkbenchMap{
		GeneratedAt: now.Format(time.RFC3339),
		Gaps:        []MapGap{},
		Tasks:       []MapTask{},
		Commits:     []MapCommit{},
		Stuck:       []string{},
		Counts:      map[string]int{},
	}

	// ① 任务（持久化快照）
	tasks := loadMapTasks()
	// ② 提交（git log）
	n := 20
	if v := r.URL.Query().Get("commits"); v != "" {
		if k, err := mapAtoi(v, 1, 100); err == nil {
			n = k
		}
	}
	commits := loadMapCommits(n)

	// 提交 ↔ 任务：subject 里带 `zerg(task-XXX)`
	byTask := map[string][]string{}
	for _, c := range commits {
		for _, id := range taskIDsInSubject(c.Subject) {
			byTask[id] = append(byTask[id], c.SHA)
		}
	}
	// 缺口 ↔ 任务：任务 slice 里点名缺口 id（提交面 `--gap` 会写进 slice/描述，按 id 子串匹配）
	gaps := loadMapGaps()

	for i := range tasks {
		t := &tasks[i]
		t.Commits = byTask[t.ID]
		// ★ 实测（2026-12-13）：任务在**自己的树**里每步提交，主仓 log 里看不到 ⇒ 一律判「零提交」
		//   （地图上 52479000/30423000 就是假红）。有结账步却没匹配到提交时，去任务树里查。
		if len(t.Commits) == 0 && t.Done > 0 {
			t.Commits = commitsInWorktree(t.ID, 3)
		}
		if why := mapTaskStuck(t, now); why != "" {
			t.Stuck = why
			out.Stuck = append(out.Stuck, "任务 "+shortID(t.ID)+"："+why)
		}
	}

	haveTask := map[string]bool{}
	byGap := map[string]bool{}
	for _, g := range gaps {
		byGap[strings.ToUpper(strings.TrimSpace(g.ID))] = true
	}
	for _, t := range tasks {
		// ★ 2026-12-13：关联只认**显式 gap_id**（提交面 `--gap`）。原来按 slice 子串匹配，
		//   实测全 0 —— 任务 slice 是 `audit-nonce` 这种，从不含缺口号 ⇒ 那一列纯装饰。
		if t.GapID == "" {
			continue
		}
		for gi := range gaps {
			if strings.EqualFold(gaps[gi].ID, t.GapID) {
				gaps[gi].Tasks = append(gaps[gi].Tasks, t.ID)
				haveTask[gaps[gi].ID] = true
			}
		}
	}
	for gi := range gaps {
		if gaps[gi].State != "仍缺" {
			continue
		}
		if len(gaps[gi].Tasks) == 0 {
			gaps[gi].Stuck = "没人接（零任务）"
			out.Stuck = append(out.Stuck, "缺口 "+gaps[gi].ID+"：没人接")
		}
	}

	sort.SliceStable(gaps, func(i, j int) bool { return gaps[i].ID > gaps[j].ID })
	out.Gaps, out.Tasks, out.Commits = gaps, tasks, commits
	out.Counts["gaps_open"] = countState(gaps, "仍缺")
	out.Counts["tasks_total"] = len(tasks)
	out.Counts["tasks_live"] = countLiveTasks(tasks)
	out.Counts["commits"] = len(commits)
	out.Counts["stuck"] = len(out.Stuck)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// mapTaskStuck —— 任务是否卡住（空串 = 不卡）。
func mapTaskStuck(t *MapTask, now time.Time) string {
	if mapTerminal[strings.ToLower(t.Status)] {
		return ""
	}
	// ★ 2026-12-13：只盯最近 12 小时建的任务 —— 老账里的 paused 不是"卡住"，
	//   而是历史遗留；混进来会把「卡住 29 条」这种噪音当结论（和停滞提示同一口径）。
	if !t.CreatedAt.IsZero() && now.Sub(t.CreatedAt) > 12*time.Hour {
		return ""
	}
	if strings.EqualFold(t.Status, "running") {
		return "" // running 由步滞留判据管，不在这里重复报
	}
	age := now.Sub(t.UpdatedAt)
	if age >= stuckIdleFor {
		return "停在 " + strings.ToLower(t.Status) + " " + shortDur(age)
	}
	if t.Steps > 0 && len(t.Commits) == 0 && t.Done > 0 {
		return "有步已结账但零提交（干了没落盘）"
	}
	return ""
}

func countState(g []MapGap, want string) int {
	n := 0
	for _, x := range g {
		if x.State == want {
			n++
		}
	}
	return n
}

// countLiveTasks —— 在飞 = 正在动（running/queued/retry/waiting_retry）。
// ★ 2026-12-13：原来把 paused 也算进来 ⇒ 界面显示「在飞 21」而实际 0 条在跑，字眼骗人。
func countLiveTasks(ts []MapTask) int {
	n := 0
	for _, t := range ts {
		switch strings.ToLower(t.Status) {
		case "running", "queued", "retry", "waiting_retry":
			n++
		}
	}
	return n
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[len(id)-8:]
	}
	return id
}

func shortDur(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}

// taskIDsInSubject —— 从提交标题里抽任务 id（`zerg(task-1797…) 第2步`）。
func taskIDsInSubject(s string) []string {
	var out []string
	for {
		i := strings.Index(s, "task-")
		if i < 0 {
			return out
		}
		s = s[i:]
		j := len("task-")
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > len("task-") {
			out = append(out, s[:j])
		}
		s = s[j:]
	}
}

func loadMapGaps() []MapGap {
	buf, err := os.ReadFile(statepath.File("zerg-cli-gaps.jsonl"))
	if err != nil {
		return nil
	}
	out := []MapGap{}
	for _, line := range strings.Split(string(buf), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var g struct {
			ID      string `json:"id"`
			State   string `json:"state"`
			Prio    string `json:"prio"`
			Symptom string `json:"symptom"`
		}
		if json.Unmarshal([]byte(line), &g) != nil || g.ID == "" {
			continue
		}
		out = append(out, MapGap{ID: g.ID, State: g.State, Prio: g.Prio, Symptom: g.Symptom})
	}
	return out
}

// mapTaskRec —— 任务快照里本视图要用的格（✗ 用 api.Task 全量解：字段太杂且随时会变）。
type mapTaskRec struct {
	ID        string
	Slice     string
	Status    string
	Machine   string
	Steps     int
	Done      int
	UpdatedAt time.Time
}

func loadMapTasks() []MapTask {
	buf, err := os.ReadFile(statepath.File("zerg-tasks.json"))
	if err != nil {
		return nil
	}
	var raw map[string]any
	if json.Unmarshal(buf, &raw) != nil {
		return nil
	}
	var recs []map[string]any
	for _, key := range []string{"queue", "running", "waiting", "history"} {
		switch v := raw[key].(type) {
		case []any:
			for _, x := range v {
				if m, ok := x.(map[string]any); ok {
					recs = append(recs, m)
				}
			}
		case map[string]any:
			for _, x := range v {
				if m, ok := x.(map[string]any); ok {
					recs = append(recs, m)
				}
			}
		}
	}
	out := []MapTask{}
	for _, m := range recs {
		id, _ := m["id"].(string)
		if id == "" {
			continue
		}
		t := MapTask{ID: id}
		t.Slice, _ = m["slice_id"].(string)
		t.Status, _ = m["status"].(string)
		t.Machine, _ = m["machine"].(string)
		t.GapID, _ = m["gap_id"].(string)
		if cr, _ := m["created_at"].(string); cr != "" {
			if ts, err := time.Parse(time.RFC3339, cr); err == nil {
				t.CreatedAt = ts
			}
		}
		if st, ok := m["steps"].([]any); ok {
			t.Steps = len(st)
			for _, s := range st {
				if sm, ok := s.(map[string]any); ok {
					if done, _ := sm["done"].(bool); done {
						t.Done++
					}
				}
			}
		}
		if up, _ := m["updated_at"].(string); up != "" {
			if ts, err := time.Parse(time.RFC3339, up); err == nil {
				t.UpdatedAt = ts
			}
		}
		out = append(out, t)
	}
	// 新的在前（地图关心“最近在动”的线）
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

// commitsInWorktree —— 任务树里最近 n 条提交（任务每步自己提交，主仓 log 看不到）。
func commitsInWorktree(taskID string, n int) []string {
	wt := filepath.Join(os.Getenv("HOME"), "zerg-wt", "task-"+taskID)
	if st, err := os.Stat(wt); err != nil || !st.IsDir() {
		return nil
	}
	cmd := exec.Command("git", "-C", wt, "log", "-n", mapItoa(n), "--pretty=format:%h")
	outb, err := cmd.Output()
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(outb)), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func loadMapCommits(n int) []MapCommit {
	root := stepRepoRoot()
	if root == "" {
		return nil
	}
	// ★ 2026-12-14（Mr2109 实测：迭代地图里 10 笔合并提交全是「0 件 ↔任务」）：
	//   合并提交默认 `git log --name-only` **不列任何文件**（三路合并无单一父可 diff）⇒ 件数恒 0。
	//   加 `--diff-merges=first-parent`：合并提交按"与第一父的差异"列件，件数才是真实的改动面。
	cmd := exec.Command("git", "-C", root, "log", "-n", mapItoa(n), "--diff-merges=first-parent", "--pretty=format:%H\x1f%ct\x1f%s", "--name-only")
	outb, err := cmd.Output()
	if err != nil {
		return nil
	}
	var out []MapCommit
	var cur *MapCommit
	for _, line := range strings.Split(string(outb), "\n") {
		if strings.Contains(line, "\x1f") {
			parts := strings.SplitN(line, "\x1f", 3)
			if len(parts) != 3 {
				continue
			}
			c := MapCommit{SHA: parts[0], Subject: parts[2]}
			if sec, perr := mapAtoi(parts[1], 0, 1<<40); perr == nil {
				c.At = time.Unix(int64(sec), 0).Format(time.RFC3339)
			}
			c.Tasks = taskIDsInSubject(c.Subject)
			out = append(out, c)
			cur = &out[len(out)-1]
			continue
		}
		if cur != nil && strings.TrimSpace(line) != "" {
			cur.Files++
		}
	}
	return out
}

func mapAtoi(s string, lo, hi int) (int, error) {
	n := 0
	if s == "" {
		return 0, os.ErrInvalid
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, os.ErrInvalid
		}
		n = n*10 + int(r-'0')
		if n > hi {
			return 0, os.ErrInvalid
		}
	}
	if n < lo {
		return 0, os.ErrInvalid
	}
	return n, nil
}

func mapItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
