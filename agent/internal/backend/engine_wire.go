package backend

import (
	"log"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Mr2109/zerg-swarm/agent/internal/engine"
	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// ── 引擎驱动层接线（T-5，2026-10-31）─────────────────────────────────
//
// 目标：声明了 `engine:` 的模型，入口与 argv **整份**由引擎定义给出；
// 未声明 engine 的模型继续走 modeladapter + cmd 那条老路，行为逐字不变。
//
// 为什么用「声明了才切」而不是「一律切」：二十多枚在跑的模型都走老路，
// 一次性换掉等于同时改所有机器的启动参数 —— 出了偏差极难定位。
// 新路只对**显式声明**的模型生效，等于逐个模型迁移、随时可回退。

var (
	engineOnce  sync.Once
	engineCache map[string]*engine.EngineSpec
)

// engineSpecs 返回可用引擎定义：**盘上优先，内置兜底**。
// 盘上目录读失败（坏 YAML / 权限）不静默吞掉 —— 记日志并按内置走，
// 这样「引擎定义写错了」在日志里看得见，而不是变成「引擎查不到」。
func engineSpecs() map[string]*engine.EngineSpec {
	engineOnce.Do(func() {
		disk, err := engine.Loader{}.LoadAll()
		if err != nil {
			log.Printf("[engine] 读引擎定义目录失败（按内置定义继续）：%v", err)
			disk = nil
		}
		engineCache = engine.Merge(engine.BuiltinSpecs(), disk)
	})
	return engineCache
}

// engineSpecFor 取一份引擎定义；未知 id ⇒ 报错（调用方拒起，不回落默认引擎）。
func engineSpecFor(id string) (*engine.EngineSpec, error) {
	return engine.Get(engineSpecs(), id)
}

// engineCtxFor 把模型条目 + 蛋展开根拼成占位符真值表。
//
// 两处兜底口径：
//   - ctx：模型没写就用引擎定义的 caps.ctx_default（仍为 0 ⇒ 占位符报错、拒起）。
//   - served_model：模型没写就用引擎定义里的 caps.served_model（引擎自报名是引擎的知识）。
func engineCtxFor(entry *registry.ModelEntry, spec *engine.EngineSpec, port int, eggDir string) engine.PlaceholderCtx {
	ctxLen := 0
	served := ""
	if entry != nil {
		ctxLen = entry.Ctx
		served = strings.TrimSpace(entry.ServedModel)
	}
	if ctxLen == 0 && spec != nil {
		ctxLen = spec.Caps.CtxDefault
	}
	if served == "" && spec != nil {
		served = strings.TrimSpace(spec.Caps.ServedModel)
	}
	manifest := ""
	if entry != nil {
		manifest = strings.TrimSpace(entry.Manifest)
	}
	if manifest != "" && eggDir != "" && !filepath.IsAbs(manifest) {
		manifest = filepath.Join(eggDir, manifest)
	}
	return engine.PlaceholderCtx{
		Egg:         eggDir,
		File:        entryFile(entry),
		Port:        port,
		Ctx:         ctxLen,
		ServedModel: served,
		ModelDir:    eggDir,
		Manifest:    manifest,
	}
}

func entryFile(entry *registry.ModelEntry) string {
	if entry == nil {
		return ""
	}
	return entry.File
}

// engineArgv 若该模型声明了 engine，则解析出入口与 argv。
//
// 返回 ok=false 表示「没声明 engine，走老路」——这不是错误，是兼容路径。
// 返回 err≠nil 表示「声明了 engine 但解析不出来」——必须拒起。
func engineArgv(entry *registry.ModelEntry, port int, eggDir string) (path string, args []string, ok bool, err error) {
	if entry == nil {
		return "", nil, false, nil
	}
	id := strings.TrimSpace(entry.Engine)
	if id == "" {
		return "", nil, false, nil
	}
	// `raw`（原 cmd-only）= 逃生门：命令行完全由卵自己的 `cmd:` 决定，引擎定义不参与拼装。
	// 所以它**不进驱动层**，直接回落老路（老路对 cmd-only 已是「不注入任何适配器参数」）。
	// 这样 raw 的语义只有一处实现，不会出现两套「谁拼 argv」。
	if id == "raw" {
		return "", nil, false, nil
	}
	spec, err := engineSpecFor(id)
	if err != nil {
		return "", nil, true, err
	}
	res, rerr := engine.Resolve(spec, engineCtxFor(entry, spec, port, eggDir))
	if rerr != nil {
		return "", nil, true, rerr
	}
	return res.Entry, res.Argv, true, nil
}

// firstEggDir 取调用方传入的蛋展开根（buildEngineArgv 是变参，只有 0 或 1 个）。
func firstEggDir(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	return dirs[0]
}

// engineSpecOf 取该模型声明（或 backend 可映射）到的引擎定义；没有则 ok=false。
func engineSpecOf(entry *registry.ModelEntry) (*engine.EngineSpec, bool) {
	if entry == nil {
		return nil, false
	}
	id, err := entry.EngineIDOf()
	if err != nil {
		return nil, false
	}
	spec, serr := engineSpecFor(id)
	if serr != nil {
		return nil, false
	}
	return spec, true
}

// probeReadyFor 就绪判定：**有引擎定义 ⇒ 先过引擎自己的 ready 闸，再过功能预检**。
//
// 为什么保留功能预检：ready 闸只证明「端口/进程到了位置」，
// 而历史上最坑的一次是「装好了、端口也应答、一生成就崩」（rocm prefill failed）。
// 所以两闸串联，不是二选一 —— 引擎闸管「怎么算到了位置」，功能预检管「真的能出字」。
func probeReadyFor(entry *registry.ModelEntry, modelName string, port int, eggDir string) error {
	// 孵化路径拿不到蛋展开根（那边是空间内路径）：此时**跳过引擎就绪闸**，
	// 只保留功能预检 —— 宁可少一道闸，也不要拿空 {egg} 去拼一个必然失败的 URL。
	if spec, ok := engineSpecOf(entry); ok && entry != nil && strings.TrimSpace(entry.Engine) != "" && eggDir != "" {
		if err := engine.Probe(spec, engineCtxFor(entry, spec, port, eggDir), probeTimeout()); err != nil {
			return err
		}
	}
	return probeInferencePath(port, probePathFor(entry), servedModelOf(entry, modelName), probeTimeout())
}

// stopPlanFor 取该模型的停机计划：声明了引擎 ⇒ 按引擎定义（信号名/优雅期/停机命令）；
// 没声明 ⇒ 引擎包的缺省（TERM + DefaultGrace，与旧行为一致）。
func stopPlanFor(entry *registry.ModelEntry) engine.StopPlan {
	if entry != nil && strings.TrimSpace(entry.Engine) != "" {
		if spec, ok := engineSpecOf(entry); ok {
			return engine.StopPlanOf(spec)
		}
	}
	return engine.StopPlanOf(nil)
}

// slotsKindOf 该模型引擎的槽位面（openai / llama / none）；未声明引擎 ⇒ 空（按未知处理）。
//
// 「none」不是「判不了」：它表示这个引擎**没有槽位这个概念**（rec 的 OpenAI 面不摆 /slots）。
// 观测面据此如实标「不支持」，而不是每台机器上都报一条退码 8。
func slotsKindOf(entry *registry.ModelEntry) string {
	if entry == nil || strings.TrimSpace(entry.Engine) == "" {
		return ""
	}
	if spec, ok := engineSpecOf(entry); ok {
		return strings.TrimSpace(spec.Caps.SlotsKind)
	}
	return ""
}
