// 包 chat 的中枢变更集：把主对话已见的 round_id 与新收到的 ReceiptRef 做差集，
// 输出只新增的一批，并给出其 round_id 拼接后的 sha256 摘要。
package chat

import (
	"crypto/sha256"
	"encoding/hex"
)

// ReceiptRef 标识一次对话轮次与其溯源追踪。
type ReceiptRef struct {
	RoundID string `json:"round_id"`
	TraceID string `json:"trace_id"`
}

// ChangeSet 是只新增变更集：Fresh 为主对话尚未见过的那批 ReceiptRef，
// Count 为其数量，Digest 为 Fresh 内 round_id 拼接后的 sha256 前 16 位。
type ChangeSet struct {
	Fresh  []ReceiptRef `json:"fresh"`
	Count  int          `json:"count"`
	Digest string       `json:"digest"`
}

// BuildChangeSet 以 seenIDs 为主对话已见的 round_id 集合（可含重复），
// 从 cur 中筛出 round_id 不在其中者作为 Fresh：同一次输入里重复的 round_id
// 只保留第一次出现，顺序保持 cur 原序。Fresh 为空时 Digest 为 ""。
func BuildChangeSet(seenIDs []string, cur []ReceiptRef) ChangeSet {
	seen := make(map[string]struct{}, len(seenIDs))
	for _, id := range seenIDs {
		seen[id] = struct{}{}
	}

	fresh := make([]ReceiptRef, 0, len(cur))
	seenFresh := make(map[string]struct{})
	for _, r := range cur {
		if _, ok := seen[r.RoundID]; ok {
			continue
		}
		if _, ok := seenFresh[r.RoundID]; ok {
			continue
		}
		seenFresh[r.RoundID] = struct{}{}
		fresh = append(fresh, r)
	}

	count := len(fresh)
	var digest string
	if count > 0 {
		buf := make([]byte, 0, len(fresh)*8)
		for _, r := range fresh {
			buf = append(buf, r.RoundID...)
		}
		sum := sha256.Sum256(buf)
		digest = hex.EncodeToString(sum[:])[:16]
	}

	return ChangeSet{
		Fresh:  fresh,
		Count:  count,
		Digest: digest,
	}
}
