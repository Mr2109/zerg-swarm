package main

import (
	"strings"
	"testing"
)

// TestSeedIdemCoversEveryCommand 钉住命令树「四字段一条不漏」不变式（seedIdem）：
// 调用 seedIdem() 之后，每条 command 的 idem 非 nil、kind 非空；
// 危险档（c.danger != nil）的 Danger 文案里必须出现 --yes。
func TestSeedIdemCoversEveryCommand(t *testing.T) {
	seedIdem()

	if len(commands) == 0 {
		t.Fatal("commands 为空：命令树未装配，判据失去意义")
	}

	dangerCount := 0
	for _, c := range commands {
		name := strings.Join(c.path, " ")

		// 断言 1：没有一条 idem == nil（一条不漏）
		if c.idem == nil {
			t.Errorf("命令 %q：idem 为 nil —— seedIdem 漏补", name)
		}
		// 断言 2：没有一条 kind == ""
		if c.kind == "" {
			t.Errorf("命令 %q：kind 为空 —— seedIdem 漏派生", name)
		}
		// 断言 3：危险档的 defaultIdem 派生 Danger 文案含 --yes
		if c.danger == nil {
			continue
		}
		dangerCount++
		spec := defaultIdem(c)
		if spec == nil {
			t.Errorf("命令 %q：defaultIdem 返回 nil", name)
			continue
		}
		if !strings.Contains(spec.Danger, "--yes") {
			t.Errorf("命令 %q：危险档 Danger 文案 %q 不含 --yes", name, spec.Danger)
		}
	}

	if dangerCount == 0 {
		t.Errorf("遍历 %d 条命令里没有一条 danger != nil —— 断言 3 未被真正执行", len(commands))
	}
	t.Logf("遍历 %d 条命令，其中危险档 %d 条", len(commands), dangerCount)
}
