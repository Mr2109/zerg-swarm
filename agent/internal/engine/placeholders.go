package engine

import (
	"fmt"
	"sort"
	"strings"
)

// PlaceholderCtx 是展开占位符时**可用的全部真值**。
//
// 为什么用显式结构而不是 map[string]string：
// 键名拼错在 map 里是「静默查不到 → 展开成空串」，而空串会让引擎带着空路径起来；
// 显式结构让拼错的键在编译期就报错。
type PlaceholderCtx struct {
	Egg         string // {egg}         蛋展开根（目录）
	File        string // {file}        主权重文件（llama 的 -m）
	Port        int    // {port}        分配到的端口
	Ctx         int    // {ctx}         上下文长度
	Home        string // {home}        引擎根（已由 Expand 从 spec.Home 解析出来）
	ServedModel string // {served_model} 引擎自报的模型名
	ModelDir    string // {model_dir}   模型目录（rec 的 --model-dir）
	Manifest    string // {manifest}    权重清单文件路径（rec 的 --manifest）
}

// 占位符取值：值为空**不是**「展开成空串」，而是**报错**。
//
// 理由：这些值全部决定进程怎么起。空串的后果是「起来的不是你要的那个模型」，
// 比直接拒起难查一个数量级（rec 那次 --model-dir 指错就会被当成另一个模型目录）。
type placeholderVal struct {
	key string
	val string
	// ok 为 false 表示这个占位符在这里**没有真值**（调用方必须报错）。
	ok bool
}

func (c PlaceholderCtx) lookup(key string) (placeholderVal, bool) {
	switch key {
	case "egg":
		return placeholderVal{"egg", c.Egg, c.Egg != ""}, true
	case "file":
		return placeholderVal{"file", c.File, c.File != ""}, true
	case "port":
		return placeholderVal{"port", fmt.Sprint(c.Port), c.Port > 0}, true
	case "ctx":
		return placeholderVal{"ctx", fmt.Sprint(c.Ctx), c.Ctx > 0}, true
	case "home":
		return placeholderVal{"home", c.Home, c.Home != ""}, true
	case "served_model":
		return placeholderVal{"served_model", c.ServedModel, c.ServedModel != ""}, true
	case "model_dir":
		return placeholderVal{"model_dir", c.ModelDir, c.ModelDir != ""}, true
	case "manifest":
		return placeholderVal{"manifest", c.Manifest, c.Manifest != ""}, true
	}
	return placeholderVal{}, false
}

// ExpandString 展开一个字符串里的占位符。
//
// 两条硬规矩：
//  1. **未知占位符**（{foo}）⇒ 报错。静默保留原文会让引擎收到字面量 "{foo}" 参数。
//  2. **已知但无值** ⇒ 报错，并说清是哪一格没给。
func (c PlaceholderCtx) ExpandString(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '{' {
			b.WriteByte(s[i])
			i++
			continue
		}
		end := strings.IndexByte(s[i:], '}')
		if end < 0 {
			// 没有闭合：按字面量处理（路径里出现孤立的 '{' 是合法的）
			b.WriteByte(s[i])
			i++
			continue
		}
		key := s[i+1 : i+end]
		v, known := c.lookup(key)
		if !known {
			return "", fmt.Errorf("未知占位符 {%s}（可用：%s）", key, strings.Join(PlaceholderNames(), ", "))
		}
		if !v.ok {
			return "", fmt.Errorf("占位符 {%s} 没有真值 —— 拒（空串会让引擎带着空路径起来）", key)
		}
		b.WriteString(v.val)
		i += end + 1
	}
	return b.String(), nil
}

// ExpandList 逐项展开 argv。
func (c PlaceholderCtx) ExpandList(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, a := range in {
		v, err := c.ExpandString(a)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// PlaceholderNames 返回全部受支持的占位符名（排序），用于报错信息与文档。
func PlaceholderNames() []string {
	names := []string{"ctx", "egg", "file", "home", "manifest", "model_dir", "port", "served_model"}
	sort.Strings(names)
	return names
}

// Resolved 一份引擎定义解析后的结果：入口与 argv 都已是**最终形态**。
type Resolved struct {
	Entry string
	Argv  []string
	Home  string
}

// Resolve 把一份引擎定义解析成最终可执行的入口 + argv。
//
// 顺序有讲究：**先解析 Home，再解析 Entry 与 Argv** ——
// Entry/Argv 里大量使用 {home}，若一起解析会拿不到 home 的值。
// 这也是 rec 那次踩过的坑：入口在蛋内 {egg}/engine/engine/rec-mlx，而 argv 里还要用 {home}。
func Resolve(spec *EngineSpec, c PlaceholderCtx) (*Resolved, error) {
	if spec == nil {
		return nil, fmt.Errorf("引擎定义为空")
	}
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	home := spec.Home
	if strings.TrimSpace(home) != "" {
		h, err := c.ExpandString(home)
		if err != nil {
			return nil, fmt.Errorf("引擎 %s 的 home 展开失败：%w", spec.ID, err)
		}
		home = h
	}
	c.Home = home

	entry := spec.Entry
	if strings.TrimSpace(entry) == "" {
		return nil, fmt.Errorf("引擎 %s：entry 为空 —— 拒（没有入口就没有可执行物）", spec.ID)
	}
	e, err := c.ExpandString(entry)
	if err != nil {
		return nil, fmt.Errorf("引擎 %s 的 entry 展开失败：%w", spec.ID, err)
	}

	argv, err := c.ExpandList(spec.Serve.Argv)
	if err != nil {
		return nil, fmt.Errorf("引擎 %s 的 argv 展开失败：%w", spec.ID, err)
	}
	return &Resolved{Entry: e, Argv: argv, Home: home}, nil
}
