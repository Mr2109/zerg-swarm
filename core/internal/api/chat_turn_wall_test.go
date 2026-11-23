// chat_turn_wall_test.go —— GAP-20261123-06 的判据（服务器侧单轮墙钟）。
//
// 病：客户端断开/超时没被感知时，handler 永不返回 ⇒ chatSessionBusy 的 defer 不执行
// ⇒ `/api/internal/chat/active-turns` 只增不减 ⇒ `core restart` 被僵尸 entry 永久拦住。
//
// 判据：
//  1. 默认 = 45 分钟（不小于 CLI 默认 --timeout 25m，别把正常长轮掐掉）；
//  2. ZERG_CHAT_TURN_MAX=90s ⇒ 生效；
//  3. 非法值（"abc" / "0" / "-5m"）⇒ 回落 45 分钟（✗ 因环境变量写错就变成无上限）。
package api

import (
	"testing"
	"time"
)

func TestChatTurnMaxWall(t *testing.T) {
	const def = 45 * time.Minute

	t.Setenv("ZERG_CHAT_TURN_MAX", "")
	if got := chatTurnMaxWall(); got != def {
		t.Fatalf("① 默认应为 %v，实得 %v", def, got)
	}

	t.Setenv("ZERG_CHAT_TURN_MAX", "90s")
	if got := chatTurnMaxWall(); got != 90*time.Second {
		t.Fatalf("② 环境变量应生效（90s），实得 %v", got)
	}

	for _, bad := range []string{"abc", "0", "-5m", " "} {
		t.Setenv("ZERG_CHAT_TURN_MAX", bad)
		if got := chatTurnMaxWall(); got != def {
			t.Fatalf("③ 非法值 %q 应回落默认 %v，实得 %v", bad, def, got)
		}
	}
}
