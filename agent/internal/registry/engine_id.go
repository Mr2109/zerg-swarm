package registry

import (
	"fmt"
	"strings"
)

// 引擎 id 的**兼容映射**：没写 `engine:` 字段的老登记册，按 backend 推出该用哪份引擎定义。
//
// 为什么保留这层映射而不是要求全部改登记册：
// 已有二十多枚模型都在跑，改登记册等于同时改所有机器的配置；
// 而 backend 与引擎本来就是一一对应的（llama-server 就是 llama.cpp 的进程名）。
// 新写法用 `engine:` 直接指定，老写法继续按 backend 映射 —— 两条路都通向同一份引擎定义。
var backendToEngine = map[string]string{
	"llama-server": "llama",
	"ds4-server":   "ds4",
	"cmd-only":     "raw",
}

// EngineIDOf 返回该模型应当使用的**引擎定义 id**。
//
// 优先级（高 → 低）：
//  1. `engine:` 字段（显式指定，2026-10-31 起的正路）；
//  2. `backend:` 的兼容映射（llama-server → llama、ds4-server → ds4、cmd-only → raw）；
//  3. 都没有 ⇒ **报错**。
//
// ✗ 绝不回落某个「默认引擎」：静默换成 llama.cpp 去起一个 MLX 蛋，
// 结果是进程起来了、参数全错、报一个跟真相无关的错 —— 比直接拒起难查得多。
func (m *ModelEntry) EngineIDOf() (string, error) {
	if m == nil {
		return "", fmt.Errorf("模型条目为空 —— 算不出引擎")
	}
	if id := strings.TrimSpace(m.Engine); id != "" {
		return id, nil
	}
	b := strings.TrimSpace(m.Backend)
	if b == "" {
		return "", fmt.Errorf("模型未声明 engine，也未声明 backend —— 拒（没有引擎就没有启动方式）")
	}
	if id, ok := backendToEngine[b]; ok {
		return id, nil
	}
	return "", fmt.Errorf("模型 backend=%q 对应不到已知引擎（可显式写 engine: <id>）", b)
}
