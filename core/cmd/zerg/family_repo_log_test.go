package main

import "testing"

// TestRepoLogParsing —— `repo log` 的两条纯函数（缺口 GAP-20261125-08 · 只读历史面）。
//
// 口径：人面缺省是 `git log --oneline` 同观感（整行原文）；`--oneline=false` 出四段
// （sha / author / date / subject），subject 可含空格，author 要剥掉 `<email>` 后缀。
func TestRepoLogParsing(t *testing.T) {
	// ① 缺省 oneline 形态：整行当 subject，sha 取首段
	if r := repoLogRow("0e7ff7130 压缩链四处断点治本"); r["sha"] != "0e7ff7130" {
		t.Fatalf("oneline 首段应作 sha，实得 %q", r["sha"])
	}

	// ② 四段形态（subject 含空格）
	line := "0e7ff7130abcdef Mr2109 <mr@x.io> Thu Nov 25 22:00:00 2026 +0800 压缩链四处断点治本 + 门禁登记"
	r := repoLogRow(line)
	if r["sha"] != "0e7ff7130abcdef" {
		t.Fatalf("sha 抽取错：%q", r["sha"])
	}
	if r["author"] != "Mr2109" {
		t.Fatalf("author 应剥掉 <email>，实得 %q", r["author"])
	}
	if r["subject"] == "" {
		t.Fatal("subject 不该为空")
	}

	// ③ 拆行：尾部空行不许算成一条
	if got := repoLogCount("a\nb\n\n"); got != 2 {
		t.Fatalf("尾部空行不该计入，实得 %d", got)
	}
	if got := repoLogSplit(""); got != nil {
		t.Fatalf("空输入应回 nil，实得 %v", got)
	}
	if got := repoLogCount(""); got != 0 {
		t.Fatalf("空输入应回 0，实得 %d", got)
	}
}
