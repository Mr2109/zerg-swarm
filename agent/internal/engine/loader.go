package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Loader 从磁盘装载引擎定义。
//
// 为什么要有装载器而不是把四个内置定义硬编码成 Go 常量：
// 换引擎版本、加一台机器的专用引擎，都不该重新编译整个子端。
// 定义是数据 —— 放盘上，改一个字就能生效；代码里只保留「读 + 校验」这一件事。
//
// 目录约定：<root>/*.yaml，文件名不重要，**id 字段才是主键**（一份文件一个引擎）。
type Loader struct {
	// Root 引擎定义目录（缺省 ~/.zerg/engines）。
	Root string
}

// EngineDirEnv 覆盖引擎定义目录的环境变量。
const EngineDirEnv = "ZERG_ENGINE_DIR"

// DefaultEngineDir 返回引擎定义目录：环境变量优先，否则 ~/.zerg/engines。
func DefaultEngineDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv(EngineDirEnv)); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("拿不到 HOME，也无 %s —— 引擎定义目录算不出来", EngineDirEnv)
	}
	return filepath.Join(home, ".zerg", "engines"), nil
}

// LoadAll 读目录下全部 .yaml，按 id 建表。
//
// 三条硬规矩：
//  1. 坏 YAML ⇒ **报错**，不跳过（跳过会让「引擎明明存在却报查不到」，查起来更费劲）。
//  2. 同一 id 出现两次 ⇒ 报错（静默后者覆盖前者 = 定义在暗处生效）。
//  3. 每份都必须过 Validate。
func (l Loader) LoadAll() (map[string]*EngineSpec, error) {
	root := l.Root
	if strings.TrimSpace(root) == "" {
		r, err := DefaultEngineDir()
		if err != nil {
			return nil, err
		}
		root = r
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			// 目录不存在 ≠ 错误：一台从没配过引擎定义的机器，应该拿到空表而不是崩。
			return map[string]*EngineSpec{}, nil
		}
		return nil, fmt.Errorf("读引擎定义目录 %s 失败：%w", root, err)
	}
	out := map[string]*EngineSpec{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".yaml") {
			continue
		}
		p := filepath.Join(root, e.Name())
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil, fmt.Errorf("读 %s 失败：%w", p, rerr)
		}
		var spec EngineSpec
		if uerr := yaml.Unmarshal(raw, &spec); uerr != nil {
			return nil, fmt.Errorf("引擎定义 %s 解析失败：%w", p, uerr)
		}
		if verr := spec.Validate(); verr != nil {
			return nil, fmt.Errorf("引擎定义 %s 不合格：%w", p, verr)
		}
		if _, dup := out[spec.ID]; dup {
			return nil, fmt.Errorf("引擎 id %q 在目录 %s 里重复声明（各自独立文件也不行 —— 会有一个在暗处生效）", spec.ID, root)
		}
		out[spec.ID] = &spec
	}
	return out, nil
}

// IDs 返回全部引擎 id（排序后），用于展示与判据。
func IDs(m map[string]*EngineSpec) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ── 内置引擎定义 ────────────────────────────────────────────────────
//
// 为什么内置四份而不是只留空目录：新机器第一次跑，`~/.zerg/engines` 是空的；
// 没有内置定义的话，连 llama.cpp 都要人手写一份 YAML 才能起 —— 那是退步。
// 内置定义 = **缺省值**：盘上有同名 id 的定义文件时，那份赢（盘上优先）。

// BuiltinSpecs 返回四个内置引擎定义：llama / ds4 / rec-mlx / raw。
//
// 四条口径来自实物（2026-10-31）：
//   - llama：`-m <gguf>`，就绪看 /health；不钉权重，RSS 即所占用。
//   - ds4：与 llama 同形但入口是 ds4-server（另一台机器的专用二进制）。
//   - rec-mlx：MLX 运行时。全局参数在前、子命令在后；没有 /health；权重 mmap 按需分页。
//   - raw：逃生门。argv 原样执行，一切自理（就绪只探端口）。
func BuiltinSpecs() map[string]*EngineSpec {
	return map[string]*EngineSpec{
		"llama": {
			ID:      "llama",
			Version: "builtin",
			Serve:   ServeSpec{Argv: []string{"-m", "{file}", "--host", "127.0.0.1", "--port", "{port}"}},
			Ready:   ReadySpec{Kind: ReadyHTTP, URL: "http://127.0.0.1:{port}/health", ExpectStatus: 200},
			Stop:    StopSpec{Kind: StopSignal, Signal: "TERM", GraceS: 15},
			Metrics: MetricsSpec{Kind: "llama_timings"},
			Account: AccountSpec{Kind: AccountWired},
			Caps:    CapsSpec{SlotsKind: SlotsLlama},
		},
		"ds4": {
			ID:      "ds4",
			Version: "builtin",
			Serve:   ServeSpec{Argv: []string{"-m", "{file}", "--host", "127.0.0.1", "--port", "{port}"}},
			Ready:   ReadySpec{Kind: ReadyHTTP, URL: "http://127.0.0.1:{port}/health", ExpectStatus: 200},
			Stop:    StopSpec{Kind: StopSignal, Signal: "TERM", GraceS: 15},
			Metrics: MetricsSpec{Kind: "llama_timings"},
			Account: AccountSpec{Kind: AccountWired},
			Caps:    CapsSpec{SlotsKind: SlotsLlama},
		},
		"rec-mlx": {
			ID:      "rec-mlx",
			Version: "builtin",
			Home:    "{egg}",
			Entry:   "{egg}/engine/engine/rec-mlx",
			Serve: ServeSpec{Argv: []string{
				"--model-dir", "{egg}", "--manifest", "{manifest}",
				"--context-limit", "{ctx}", "--port", "{port}",
				// ★ 2026-10-31：**必须开工具调用**。rec 默认 grammar=none ⇒ 模型收到工具定义也不发
				//   tool_calls，只会用自然语言回「未查到」——对话在它上面跑真实任务时一次都调不动工具。
				// ✗ 不能用 `--grammar flint`：实测它会把参数压成它自己的形状
				//   （`{"command":"index"}`，把 `zerg help --` 前缀吃掉）⇒ 命令面按引号/前缀拒执。
				//   只开 `--enforce-tool-schemas` 时参数是完整正确的（`{"command":"zerg agent ls"}`）。
				"--enforce-tool-schemas",
				"serve", "{served_model}",
			}},
			// rec 没有 /health；它的 /v1/models 在只服务单模型时可能 404 ⇒ 用 tcp 档。
			Ready:   ReadySpec{Kind: ReadyTCP, URL: "127.0.0.1:{port}", TimeoutS: 180},
			Stop:    StopSpec{Kind: StopSignal, Signal: "TERM", GraceS: 10},
			Metrics: MetricsSpec{Kind: "openai_usage"},
			Account: AccountSpec{Kind: AccountMmap,
				Note: "权重 mmap 按需分页：RSS 只有几百 MB，二十多 GB 在页缓存；约束是磁盘可用 + 页缓存命中，不是内存占用"},
			Caps: CapsSpec{Parallel: 1, CtxDefault: 4096, CtxMax: 262144, SlotsKind: SlotsNone},
		},
		"raw": {
			ID:      "raw",
			Version: "builtin",
			Serve:   ServeSpec{Argv: nil},
			Ready:   ReadySpec{Kind: ReadyTCP, URL: "127.0.0.1:{port}"},
			Stop:    StopSpec{Kind: StopSignal, Signal: "TERM", GraceS: 10},
			Metrics: MetricsSpec{Kind: "openai_usage"},
			Caps:    CapsSpec{SlotsKind: SlotsOpenAI},
		},
	}
}

// Merge 合并「内置」与「盘上」两份定义，盘上优先（同名 id 覆盖内置）。
//
// 这样既能开箱即用，又允许一台机器对某个引擎做本地改写，而不用改代码。
func Merge(builtin, disk map[string]*EngineSpec) map[string]*EngineSpec {
	out := map[string]*EngineSpec{}
	for k, v := range builtin {
		out[k] = v
	}
	for k, v := range disk {
		out[k] = v
	}
	return out
}

// Get 取一份定义；查不到时返回错误（调用方据此拒起，**不回落默认引擎**）。
func Get(m map[string]*EngineSpec, id string) (*EngineSpec, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("未声明引擎 id")
	}
	s, ok := m[id]
	if !ok {
		return nil, fmt.Errorf("引擎 %q 查不到定义（已知：%s）", id, strings.Join(IDs(m), ", "))
	}
	return s, nil
}
