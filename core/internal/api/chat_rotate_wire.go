// chat_rotate_wire.go — P95 会话自动换血在**对话轮入口**的接线（task-1793899372328337000）。
//
// 入口：`POST /api/chat/sessions/{id}/send`（流式主路径 → SendMessage）与
//
//	`POST /api/chat/sessions/{id}/send-tool`（非流式 → SendMessageTool）。
//
// 两处都在「会话租约拿到之后、写用户消息之前」调 rotateTurn（判读数时本轮消息还没入库）。
//
// 语义（硬约束）：
//
//	· 阈值内 ⇒ 返回零值，调用方一字不改（不建会话、不写消息、不落审计）；
//	· 换血失败 ⇒ 返回零值 + stderr 一行，**原会话继续**（绝不出现「切了一半」的会话）；
//	· 换血成功 ⇒ 本轮 id 换成新会话 id，用户正文接在交接头那条消息之后（同一条消息内，
//	  不产生两条连续 user 消息）。
package api

import (
	"log"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// rotateTurn — 轮次入口的换血判定。返回 nil = 不换。
func (h *ChatHandlers) rotateTurn(id string, reuse bool) *chat.Rotation {
	if h == nil || h.store == nil || h.rotator == nil {
		return nil
	}
	// 重生成（reuse_user_id>0）不换：那条路径复用既有消息并软删其后，换会话会把软删对象切断。
	if reuse {
		return nil
	}
	rot, err := h.rotator.MaybeRotate(id, chat.RotatePolicyFromEnv())
	if err != nil {
		// 就地继续：不切、不动本轮请求、不留半截会话（回滚已在 MaybeRotate 里做过）。
		log.Printf("[chat] 自动换血失败 ⇒ 不切，原会话 %s 就地继续：%v", id, err)
		return nil
	}
	return rot
}
