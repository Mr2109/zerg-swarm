package chat

import (
	"os"
	"path/filepath"
	"testing"
)

// 判据（2026-11-24）：思考上限必须来自**部署注册表真值**，不是写死的镜像常量。
// 现场：Mr2109 example-35b-v2 引擎 argv 是 `--reasoning-budget 16384`，镜像常量 4096
// ⇒ 正文额度多算 12288，思考吃光正文、finish=length、零落件。
func TestLoadEngineThinkCapsFromDeploymentYAML(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "agent_models.yaml")
	body := `
example-35b-v2:
  cmd: ["/opt/homebrew/bin/llama-server", "-m", "{file}", "-c", "262144", "--reasoning-budget", "16384", "--port", "8081"]
glm-flash:
  cmd: ["llama-server", "--reasoning-budget=2048"]
plain-model:
  cmd: ["llama-server", "-c", "8192"]
str-cmd-model:
  cmd: "/opt/homebrew/bin/llama-server -m {file} --reasoning-budget 8192 -c 32768"
`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	resetEngineThinkCapsForTest()
	defer resetEngineThinkCapsForTest()

	n, err := LoadEngineThinkCapsFromYAML(p)
	if err != nil {
		t.Fatalf("读部署注册表失败: %v", err)
	}
	// ★ 关键：第三种模型把 cmd 写成**一条字符串**（真实文件 line 57 就是这样）。
	//   类型化解码会因它把整份 YAML 解崩 ⇒ 一条都登记不上。必须容错。
	if n != 3 {
		t.Fatalf("应登记 3 条（三个模型带该旗标，含字符串形态），实得 %d", n)
	}

	// 空格分隔写法
	if v, ok := LookupEngineThinkCap("example-35b-v2"); !ok || v != 16384 {
		t.Fatalf("example-35b-v2 应为 16384，实得 %d/ok=%v", v, ok)
	}
	// 等号写法
	if v, ok := LookupEngineThinkCap("glm-flash"); !ok || v != 2048 {
		t.Fatalf("glm-flash 应为 2048，实得 %d/ok=%v", v, ok)
	}
	// 字符串形态的 cmd 也要能取到
	if v, ok := LookupEngineThinkCap("str-cmd-model"); !ok || v != 8192 {
		t.Fatalf("字符串形态 cmd 应取到 8192，实得 %d/ok=%v", v, ok)
	}
	// 没写旗标 ⇒ 不登记（不猜）
	if v, ok := LookupEngineThinkCap("plain-model"); ok {
		t.Fatalf("没声明 --reasoning-budget 的模型不该被登记，实得 %d", v)
	}
}

// 判据：登记了真值后，一轮预算的「思考上限」必须用真值，正文额度按真值扣。
func TestBudgetUsesRegisteredEngineThinkCap(t *testing.T) {
	resetEngineThinkCapsForTest()
	defer resetEngineThinkCapsForTest()
	t.Setenv("ZERG_ENGINE_THINK_CAP", "")

	// 用临时部署注册表（真机文件会随机器变化，判据不能依赖它）
	dir := t.TempDir()
	yml := filepath.Join(dir, "agent_models.yaml")
	if err := os.WriteFile(yml, []byte("example-35b-v2:\n  cmd: [\"llama-server\", \"--reasoning-budget\", \"12345\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_AGENT_MODELS_YAML", yml)

	plan, err := chatBudgetFor("example-35b-v2", 4000) // 提示约 1000 token
	if err != nil {
		t.Fatalf("预算不该拒发: %v", err)
	}
	if plan.ThinkCap != 12345 {
		t.Fatalf("思考上限应取部署真值 12345，实得 %d（来源 %s）", plan.ThinkCap, plan.CapSrc)
	}
	if plan.BodyRoom != plan.MaxTokens-plan.ThinkCap {
		t.Fatalf("正文可得口径不一致：BodyRoom=%d MaxTokens=%d ThinkCap=%d", plan.BodyRoom, plan.MaxTokens, plan.ThinkCap)
	}
}

// 判据：环境变量最高优先（换机/灰度用），压过注册表。
func TestEnvOverridesEngineThinkCap(t *testing.T) {
	resetEngineThinkCapsForTest()
	defer resetEngineThinkCapsForTest()
	RegisterEngineThinkCap("example-35b-v2", 16384)
	t.Setenv("ZERG_ENGINE_THINK_CAP", "2048")
	if v := chatEngineThinkCapFor("example-35b-v2"); v != 2048 {
		t.Fatalf("环境变量应压过注册表，实得 %d", v)
	}
}
