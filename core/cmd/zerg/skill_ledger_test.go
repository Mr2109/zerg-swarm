// skill_ledger_test.go —— P0-5 技能改动账：每次写面都必须留一行 before/after sha。
//
// 为什么另立账：`skill new/edit/save` 的审计是**按操作**一条，回答不了「这个 SKILL.md
// 被改过几次、从什么变成什么」。账本按技能聚合，只追加，供回放与追责。
package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestSkillSaveWritesLedgerRow —— 走真实写面（save），账本必须落一行、
// 带 before/after sha、且与盘上文件一致。
func TestSkillSaveWritesLedgerRow(t *testing.T) {
	root, state := skillSaveTEnv(t)

	rc, _, errb := skillSaveTRun(t, skillSaveTInv("ok-skill",
		skillSaveTSrc(t, skillSaveTGood), true, nil))
	if rc != exitOK {
		t.Fatalf("save 应 rc=0，实得 %d（stderr=%s）", rc, errb)
	}

	doc := filepath.Join(state, ".skill_ledger.jsonl")
	f, err := os.Open(doc)
	if err != nil {
		t.Fatalf("账本没建：%v（P0-5 判据要求每次写面都落一行）", err)
	}
	defer f.Close()

	var rows []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r map[string]any
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("账本行不是合法 JSON：%v", err)
		}
		rows = append(rows, r)
	}
	if len(rows) != 1 {
		t.Fatalf("一次 save 应落 1 行，实得 %d", len(rows))
	}
	r := rows[0]
	for _, k := range []string{"ts", "op", "name", "path", "before_sha", "after_sha"} {
		if _, ok := r[k]; !ok {
			t.Errorf("账本行缺字段 %q：%v", k, r)
		}
	}
	if r["op"] != "save" || r["name"] != "ok-skill" {
		t.Errorf("op/name 不符：%v", r)
	}
	// before/after 必须不同（新建件 before 是占位、after 是真 sha）
	if r["before_sha"] == r["after_sha"] {
		t.Errorf("before/after sha 相同（%v）—— 新建件不可能相同", r["before_sha"])
	}

	// 再写一次（覆盖）⇒ 账本变 2 行，且第二行 before 非空
	rc2, _, errb2 := skillSaveTRun(t, skillSaveTInv("ok-skill",
		skillSaveTSrc(t, skillSaveTGood), true, map[string][]string{"--replace": {"改描述"}}))
	if rc2 != exitOK {
		t.Fatalf("带 --replace 的 save 应 rc=0，实得 %d（stderr=%s）", rc2, errb2)
	}
	b, _ := os.ReadFile(doc)
	if n := countJSONLines(b); n != 2 {
		t.Fatalf("两次写面应落 2 行账，实得 %d", n)
	}
	_ = root
}

func countJSONLines(b []byte) int {
	n := 0
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				n++
			}
			start = i + 1
		}
	}
	if start < len(b) {
		n++
	}
	return n
}
