package api

import (
	"log"
	"strings"
)

// zergEnvAllow —— 允许透传给子代理的 ZERG_*（GAP · Q-186 / 任务 1795235226720386000）。
//
// 口径（Mr2109 2026-12-06 定）：**只放路径类**。ZERG_* 里其余键都是路由/身份/任务态
// （ZERG_ROUTE_PINS / ZERG_SUBTASK / ZERG_TASK_DIR / ZERG_SESSION* / ZERG_PIN* …），
// 误传会悄悄改变子代理行为；路径类缺了有默认值，传错才危险 ⇒ 白名单是唯一闭环。
var zergEnvAllow = map[string]bool{
	"ZERG_HOME":                 true,
	"ZERG_STATE_DIR":            true,
	"ZERG_FS_WRITE_EXTRA_ROOTS": true,
	"ZERG_FS_EXTRA_ROOTS":       true, // 兼容旧名
}

// filterAgentEnv 过滤子代理环境：ZERG_* 只留白名单，其余原样保留（PATH/HOME/LANG 等）。
// 丢掉的键名记一行日志，便于事后追「谁想传什么进来」。
func filterAgentEnv(env []string) []string {
	out := make([]string, 0, len(env))
	dropped := make([]string, 0, 4)
	for _, kv := range env {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		if strings.HasPrefix(key, "ZERG_") && !zergEnvAllow[key] {
			dropped = append(dropped, key)
			continue
		}
		out = append(out, kv)
	}
	if len(dropped) > 0 {
		log.Printf("🧼 scheduler: 子代理环境过滤 丢 %d 项 ZERG_*（%s）", len(dropped), strings.Join(dropped, ","))
	}
	return out
}
