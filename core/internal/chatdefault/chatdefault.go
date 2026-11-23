// Package chatdefault —— 对话默认模型的**可运行时改写**存储（单一真源）。
//
// 病（Mr2109 2026-11-23 定）：对话默认模型原先由 env / 网关 live / 内置兜底三级解析，
// 结果在进程内 `sync.Once` 缓存一次 ⇒ **换模型必须重启主控**；而且 agent 侧还另有一套
// 「本机默认模型」（env ZERG_DEFAULT_MODEL > 注册表 default: true + 自动上钉 + 拒装驱逐），
// 于是「本机一个默认、edge-node 另一个默认」这种机器级概念凭空长出来了。
//
// 口径（写死）：
//   - 全系统只有**一个**对话默认模型，落 `<状态目录>/chat-default-model.json`；
//   - 该文件是**权威**：改它即改默认，不需要重启任何进程（读侧按 mtime+size 变化重读）；
//   - 机器级默认（agent 的 default_pin / 注册表 default: true）**已删除**，不再有第二处。
package chatdefault

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// FileName 落点文件名（状态目录下）。
const FileName = "chat-default-model.json"

// Stored 文件内容：模型名 + 审计三格（谁、何时、来源）。
type Stored struct {
	// Model 旧单键（向后兼容）：语义= sub 的兜底。旧件只有此键。
	Model string `json:"model"`
	// Main 主对话默认模型（T5 新增）；空=未设。
	Main string `json:"main,omitempty"`
	// Sub 子对话默认模型（T5 新增）；空=未设。
	Sub       string `json:"sub,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`
	Note      string `json:"note,omitempty"`
}

// Path 返回落点绝对路径（状态目录随 `ZERG_STATE_DIR` 变化）。
func Path() string { return statepath.File(FileName) }

// cache 按 mtime+size 失效的进程内副本。
//
// 为什么可以缓存：读的是本机一个小 json（几十字节），每次对话请求现读也不贵；但对话是热路径，
// 用 mtime+size 挡掉重复 `ReadFile` 同时**保证**「改了立刻生效」（两者任一变化即重读）。
var (
	mu       sync.Mutex
	cacheMod time.Time
	cacheSz  int64
	cacheVal Stored
	cacheOK  bool
)

// Read 读默认模型。第二个返回值 = 文件是否存在且可用（不存在 ⇒ false，调用方回落到 env/live/内置）。
func Read() (Stored, bool) {
	p := Path()
	if p == "" {
		return Stored{}, false
	}
	fi, err := os.Stat(p)
	if err != nil {
		mu.Lock()
		cacheOK = false
		mu.Unlock()
		return Stored{}, false
	}
	mu.Lock()
	if cacheOK && fi.ModTime().Equal(cacheMod) && fi.Size() == cacheSz {
		v := cacheVal
		mu.Unlock()
		return v, true
	}
	mu.Unlock()

	b, err := os.ReadFile(p)
	if err != nil {
		return Stored{}, false
	}
	var s Stored
	if err := json.Unmarshal(b, &s); err != nil {
		return Stored{}, false
	}
	s.Model = strings.TrimSpace(s.Model)
	if s.Model == "" {
		return Stored{}, false
	}
	mu.Lock()
	cacheMod, cacheSz, cacheVal, cacheOK = fi.ModTime(), fi.Size(), s, true
	mu.Unlock()
	return s, true
}

// Model 便捷读：只要名字（空 = 未设）。
func Model() string {
	if s, ok := Read(); ok {
		return s.Model
	}
	return ""
}

// readStored 直接读盘（绕过进程内缓存），用于 SetLane 写后读回校验。
func readStored() (Stored, bool) {
	p := Path()
	if p == "" {
		return Stored{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Stored{}, false
	}
	var s Stored
	if err := json.Unmarshal(b, &s); err != nil {
		return Stored{}, false
	}
	s.Main = strings.TrimSpace(s.Main)
	s.Sub = strings.TrimSpace(s.Sub)
	s.Model = strings.TrimSpace(s.Model)
	return s, true
}

// lanes 是 lane 的闭集。
var lanes = map[string]bool{"main": true, "sub": true}

// Lane 返回 lane 名（trim）。非法 lane ⇒ 空串。
func Lane(lane string) string {
	lane = strings.TrimSpace(lane)
	if !lanes[lane] {
		return ""
	}
	return lane
}

// GetLane 读指定 lane 的值；空则返回空串（绝不把另一 lane 冒充过来）。
func GetLane(lane string) (string, error) {
	if Lane(lane) == "" {
		return "", fmt.Errorf("非法 lane: %q（仅 main|sub）", lane)
	}
	s, ok := readStored()
	if !ok {
		return "", nil
	}
	switch lane {
	case "main":
		return s.Main, nil
	case "sub":
		return s.Sub, nil
	}
	return "", fmt.Errorf("非法 lane: %q", lane)
}

// GetEffective 返回 lane 实际生效的模型名：
//   - main 空 ⇒ 回落到 sub；
//   - sub 空 ⇒ 回落到旧单键 model。
func GetEffective(lane string) (string, error) {
	l := Lane(lane)
	if l == "" {
		return "", fmt.Errorf("非法 lane: %q（仅 main|sub）", lane)
	}
	s, ok := readStored()
	if !ok {
		return "", nil
	}
	if l == "main" {
		if s.Main != "" {
			return s.Main, nil
		}
		if s.Sub != "" {
			return s.Sub, nil
		}
		return s.Model, nil
	}
	// sub
	if s.Sub != "" {
		return s.Sub, nil
	}
	return s.Model, nil
}

// SetLane 写指定 lane 的模型名（原子写 + 写后读回校验）。
// lane 空名/非法名均拒写。空模型名也拒写。
func SetLane(lane string, model string) error {
	model = strings.TrimSpace(model)
	if model == "" {
		return fmt.Errorf("模型名不能为空")
	}
	l := Lane(lane)
	if l == "" {
		return fmt.Errorf("非法 lane: %q（仅 main|sub）", lane)
	}
	p := Path()
	if p == "" {
		return fmt.Errorf("状态目录不可用")
	}
	cur, _ := readStored()
	switch l {
	case "main":
		cur.Main = model
	case "sub":
		cur.Sub = model
	}
	// model 保留（旧件不抹）
	cur.Model = strings.TrimSpace(cur.Model)
	if cur.UpdatedAt == "" {
		cur.UpdatedAt = time.Now().Format(time.RFC3339)
	}
	cur.UpdatedBy = "lane"
	b, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	mu.Lock()
	cacheOK = false
	mu.Unlock()
	// 回读确认
	got, ok := readStored()
	if !ok {
		return fmt.Errorf("写后读不回")
	}
	want, _ := GetLane(l)
	if want != got.Sub && want != got.Main {
		return fmt.Errorf("写后回读不符：期望 lane=%q 值=%q，读到 main=%q sub=%q", l, want, got.Main, got.Sub)
	}
	return nil
}

// Write 原子写（tmp → rename），并在写后回读确认。
//
// 为什么必须原子：对话是热路径，读到半截 json 会被判「无默认」而静默回落 —— 那正是要消灭的无声行为。
func Write(model, by, note string) error {
	model = strings.TrimSpace(model)
	if model == "" {
		return fmt.Errorf("模型名不能为空")
	}
	p := Path()
	if p == "" {
		return fmt.Errorf("状态目录不可用，落点算不出来")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	s := Stored{Model: model, UpdatedAt: time.Now().Format(time.RFC3339), UpdatedBy: by, Note: note}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	mu.Lock()
	cacheOK = false
	mu.Unlock()
	// 回读确认（写成功 ≠ 生效）
	got, ok := Read()
	if !ok || got.Model != model {
		return fmt.Errorf("写后回读不符：期望 %q，读到 %q（ok=%v）", model, got.Model, ok)
	}
	return nil
}

// Clear 删除该文件（回到 env > 网关 live > 内置 的解析）。
func Clear() error {
	p := Path()
	if p == "" {
		return fmt.Errorf("状态目录不可用")
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	mu.Lock()
	cacheOK = false
	mu.Unlock()
	return nil
}
