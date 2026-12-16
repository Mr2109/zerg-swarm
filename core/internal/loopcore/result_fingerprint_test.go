package loopcore

import "testing"

// ★ 2026-12-10（设计稿 v0.4 · D2）：指纹必须**只对内容敏感**，对噪声不敏感。
// 一评 S1：若指纹含时间戳/签名/id ⇒ 每轮必变 ⇒ 空转判据永不触发（比现状更弱）。
func TestResultFingerprintIgnoresNoise(t *testing.T) {
	base := "GAP-1 仍缺 · 3 条\n[SIG] abc123\nexec_id: 7f3a\nsigned_at: 2026-12-10T10:00:00Z"

	cases := []struct {
		name     string
		tool     string
		args     string
		result   string
		sameAs   string // 期望与哪一组同指纹（空 = 只判与其他都不同）
		wantSame bool
	}{
		{"同一结果、换签名行 ⇒ 同指纹", "zerg", "code show x", base, "zerg|code show x|" + base, true},
		{"同一结果、换时间戳 ⇒ 同指纹", "zerg", "code show x",
			"GAP-1 仍缺 · 3 条\n2026-12-10T11:22:33Z", "zerg|code show x|GAP-1 仍缺 · 3 条\n2026-12-09T01:02:03Z", true},
		{"同一结果、换耗时 ⇒ 同指纹", "zerg", "code show x", "用了 120ms 读完", "zerg|code show x|用了 45ms 读完", true},
		{"内容真变了 ⇒ 不同指纹", "zerg", "code show x", "GAP-1 仍缺 · 3 条", "zerg|code show x|GAP-1 仍缺 · 4 条", false},
		{"工具不同 ⇒ 不同指纹", "zerg", "code show x", "same", "zerg2|code show x|same", false},
	}
	for _, c := range cases {
		var got, other string
		if c.wantSame {
			// 把 sameAs 拆回三格
			var tool, args, res string
			parts := split3(c.sameAs)
			tool, args, res = parts[0], parts[1], parts[2]
			got = ResultFingerprint(c.tool, c.args, c.result)
			other = ResultFingerprint(tool, args, res)
		} else {
			parts := split3(c.sameAs)
			got = ResultFingerprint(c.tool, c.args, c.result)
			other = ResultFingerprint(parts[0], parts[1], parts[2])
		}
		if (got == other) != c.wantSame {
			t.Errorf("%s：got=%s other=%s wantSame=%v", c.name, got, other, c.wantSame)
		}
	}
}

// split3 —— 把 "tool|args|result" 拆回三格（result 里可能有 |，只切前两个）。
func split3(s string) [3]string {
	out := [3]string{}
	i := indexByte(s, '|')
	j := indexByte(s[i+1:], '|') + i + 1
	out[0] = s[:i]
	out[1] = s[i+1 : j]
	out[2] = s[j+1:]
	return out
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

// ★ 2026-12-10（VP1 审计漏洞回归）：本仓真实取证头是 `[EXEC x-<8hex>]` / `[SIG …]`，
// 必须整行剔除，否则随机 id 进哈希 ⇒ 指纹每轮必变 ⇒ 判据永不触发。
func TestResultFingerprintStripsEvidenceHeaders(t *testing.T) {
	a := "[EXEC x-1a2b3c4d]\n[SIG hmac-sha256:aaa]\n内容一样"
	b := "[EXEC x-9f8e7d6c]\n[SIG hmac-sha256:bbb]\n内容一样"
	if ResultFingerprint("zerg", "code show x", a) != ResultFingerprint("zerg", "code show x", b) {
		t.Fatalf("取证头不同但正文相同 ⇒ 指纹必须一致（否则空转判据永不触发）")
	}
	c := "[EXEC x-1a2b3c4d]\n[SIG hmac-sha256:aaa]\n内容变了"
	if ResultFingerprint("zerg", "code show x", a) == ResultFingerprint("zerg", "code show x", c) {
		t.Fatalf("正文变了 ⇒ 指纹必须不同")
	}
}
