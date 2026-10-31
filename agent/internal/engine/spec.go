package engine

import (
	"fmt"
	"strings"
)

// EngineSpec 是一份**引擎定义**：虫族装载面认识的全部引擎差异都收在这里。
//
// 为什么要有它（2026-10-31 拍板）：虫族未来要接的引擎不止 llama.cpp 一种。
// 每接一个引擎，过去都要在装载流程里改三处 —— 参数怎么拼、就绪怎么判、怎么停。
// rec（MLX 运行时）接入时连撞三堵墙就是证据：它不认 `-m`、就绪判据不是 /health、
// 内存账是 mmap 按需分页而不是 RSS。
//
// 所以把「引擎」抽成一个显式对象：装载面只认一套驱动协议
// （prepare → start → probe → stop → metrics → account），
// 具体旗标/探针/停机方式全部由本结构给出。**新增一个引擎 = 加一份定义，不动主流程。**
//
// 字段语义见各字段注释；闭集校验见 Validate。
type EngineSpec struct {
	// ID 引擎标识，模型侧用 `engine: <id>` 引用。非空。
	ID string `yaml:"id" json:"id"`
	// Version 引擎版本（如 "0.1.1"）。仅用于展示与排障，不参与任何判定。
	Version string `yaml:"version,omitempty" json:"version,omitempty"`
	// Home 引擎根目录。可用 {egg}（蛋展开根）等占位符。
	// 例："{egg}/engine/engine" —— 引擎随蛋分发时，蛋解开就在这儿。
	Home string `yaml:"home,omitempty" json:"home,omitempty"`
	// Entry 可执行入口。缺省时由装载面用 Home + 约定名推导（见驱动实现）。
	Entry string `yaml:"entry,omitempty" json:"entry,omitempty"`

	// Serve 起服务的方式。
	Serve ServeSpec `yaml:"serve" json:"serve"`

	// Ready 就绪判据。**三档**：http / tcp / cmd。
	// 为什么不能只看端口：端口通 ≠ 能出字（历史上撞过「装好了、端口也应答、一生成就崩」）。
	Ready ReadySpec `yaml:"ready" json:"ready"`

	// Stop 停机方式。默认 signal TERM + grace。
	Stop StopSpec `yaml:"stop,omitempty" json:"stop,omitempty"`

	// Metrics 用量口径：决定吞吐/用量从哪儿取。
	Metrics MetricsSpec `yaml:"metrics,omitempty" json:"metrics,omitempty"`

	// Account 内存会计口径。★ 最容易读错的一格：
	// mmap（rec/MLX）的 RSS 只有几百 MB，而权重二十多 GB 全在页缓存里 ——
	// 按 RSS 判预算会严重低估它对磁盘的压力。调度面必须按这一格选口径。
	Account AccountSpec `yaml:"account,omitempty" json:"account,omitempty"`

	// Caps 能力与上限。
	Caps CapsSpec `yaml:"caps,omitempty" json:"caps,omitempty"`
}

// ServeSpec 起服务的 argv（不含可执行文件本身，那在 Entry）。
type ServeSpec struct {
	// Argv 参数模板。占位符：{egg} {file} {port} {ctx} {home} {served_model} {model_dir} {manifest}
	// ★ 缺值即报错，不静默替换成空串 —— 空串会让引擎「看起来起来了」，实际跑错路径。
	Argv []string `yaml:"argv" json:"argv"`
}

// ReadySpec 就绪判据。
type ReadySpec struct {
	// Kind 闭集：http | tcp | cmd。
	Kind string `yaml:"kind" json:"kind"`
	// URL http 档的探测地址，例 "http://127.0.0.1:{port}/v1/models"。
	URL string `yaml:"url,omitempty" json:"url,omitempty"`
	// ExpectStatus http 档期望的状态码；0 表示任意 2xx。
	ExpectStatus int `yaml:"expect_status,omitempty" json:"expect_status,omitempty"`
	// TimeoutS 就绪等待上限（秒）；0 表示用装载面的默认值。
	TimeoutS int `yaml:"timeout_s,omitempty" json:"timeout_s,omitempty"`
}

// StopSpec 停机方式。
type StopSpec struct {
	// Kind 闭集：signal | cmd。
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`
	// Signal signal 档用的信号名（TERM/INT/KILL）。
	Signal string `yaml:"signal,omitempty" json:"signal,omitempty"`
	// GraceS 优雅等待秒数，超时后兜底强杀。
	GraceS int `yaml:"grace_s,omitempty" json:"grace_s,omitempty"`
	// Cmd cmd 档用的停机命令（引擎自带的停机入口）。
	Cmd []string `yaml:"cmd,omitempty" json:"cmd,omitempty"`
}

// MetricsSpec 用量口径。
type MetricsSpec struct {
	// Kind 闭集：openai_usage | llama_timings。
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`
}

// AccountSpec 内存会计口径。
type AccountSpec struct {
	// Kind 闭集：mmap | wired | gtt。
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`
	// Note 人读的说明（写清为什么这么记账，避免下一个人按错的口径判预算）。
	Note string `yaml:"note,omitempty" json:"note,omitempty"`
}

// CapsSpec 能力与上限。
type CapsSpec struct {
	Parallel    int    `yaml:"parallel,omitempty" json:"parallel,omitempty"`
	CtxDefault  int    `yaml:"ctx_default,omitempty" json:"ctx_default,omitempty"`
	CtxMax      int    `yaml:"ctx_max,omitempty" json:"ctx_max,omitempty"`
	SlotsKind   string `yaml:"slots_kind,omitempty" json:"slots_kind,omitempty"`
	ServedModel string `yaml:"served_model,omitempty" json:"served_model,omitempty"`
}

// 闭集常量 —— 集中一处，判据与文档都从这里取，避免两边各写一份漂掉。
const (
	ReadyHTTP = "http"
	ReadyTCP  = "tcp"
	ReadyCmd  = "cmd"

	StopSignal = "signal"
	StopCmd    = "cmd"

	AccountMmap  = "mmap"
	AccountWired = "wired"
	AccountGTT   = "gtt"

	SlotsOpenAI = "openai"
	SlotsLlama  = "llama"
	SlotsNone   = "none"
)

// Validate 按闭集校验一份引擎定义。
//
// 为什么一律返回错误而不补默认值：引擎定义的每一格都决定**进程怎么起**。
// 猜一个默认值的结果是「看起来起来了、跑错了」，比直接拒起难查得多。
func (s *EngineSpec) Validate() error {
	if s == nil {
		return fmt.Errorf("引擎定义为空")
	}
	if strings.TrimSpace(s.ID) == "" {
		return fmt.Errorf("引擎定义缺 id")
	}
	if s.Ready.Kind == "" {
		return fmt.Errorf("引擎 %s：ready.kind 未声明（闭集 http|tcp|cmd）", s.ID)
	}
	switch s.Ready.Kind {
	case ReadyHTTP, ReadyTCP, ReadyCmd:
	default:
		return fmt.Errorf("引擎 %s：ready.kind=%q 不在闭集（http|tcp|cmd）", s.ID, s.Ready.Kind)
	}
	if s.Ready.Kind == ReadyHTTP && strings.TrimSpace(s.Ready.URL) == "" {
		return fmt.Errorf("引擎 %s：ready.kind=http 但 url 为空 —— 拒（没有地址就没有就绪判据）", s.ID)
	}
	if s.Stop.Kind != "" {
		switch s.Stop.Kind {
		case StopSignal, StopCmd:
		default:
			return fmt.Errorf("引擎 %s：stop.kind=%q 不在闭集（signal|cmd）", s.ID, s.Stop.Kind)
		}
	}
	if s.Account.Kind != "" {
		switch s.Account.Kind {
		case AccountMmap, AccountWired, AccountGTT:
		default:
			return fmt.Errorf("引擎 %s：account.kind=%q 不在闭集（mmap|wired|gtt）", s.ID, s.Account.Kind)
		}
	}
	if s.Caps.SlotsKind != "" {
		switch s.Caps.SlotsKind {
		case SlotsOpenAI, SlotsLlama, SlotsNone:
		default:
			return fmt.Errorf("引擎 %s：caps.slots_kind=%q 不在闭集（openai|llama|none）", s.ID, s.Caps.SlotsKind)
		}
	}
	return nil
}
