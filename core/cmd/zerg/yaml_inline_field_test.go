// yaml_inline_field_test.go —— GAP-20261019-12 的判据件。
//
// 病（实测）：`agent deploy ms01` 拼出 `open "/Volumes/…/bin"/zerg-agentd.new: no such file or
// directory` —— 因为 yamlInlineField 是手搓按行解析，把 YAML 行内映射里的引号当成取值。
// 两态：① 双/单引号成对 ⇒ 剥掉；② 不带引号 / 不成对 ⇒ 原样（✗ 不猜）。
package main

import "testing"

func TestYAMLInlineFieldUnquotes(t *testing.T) {
	cases := []struct{ body, key, want string }{
		{`{ name: ms01, prefix: "/Volumes/AHZ/00 项目/模型类/Zerg/bin", api: "http://127.0.0.1:8580" }`, "prefix", "/Volumes/AHZ/00 项目/模型类/Zerg/bin"},
		{`{ name: x3, ssh: g01@10.0.0.2, prefix: /home/g01/zerg/bin }`, "prefix", "/home/g01/zerg/bin"},
		{`{ name: m, prefix: '/opt/zerg/bin' }`, "prefix", "/opt/zerg/bin"},
		{`{ name: m, prefix: "/opt/a }`, "prefix", `"/opt/a`}, // 不成对 ⇒ 原样
		{`{ name: ms01 }`, "prefix", ""},
	}
	for _, c := range cases {
		if got := yamlInlineField(c.body, c.key); got != c.want {
			t.Errorf("yamlInlineField(%q, %q) = %q，期望 %q", c.body, c.key, got, c.want)
		}
	}
}
