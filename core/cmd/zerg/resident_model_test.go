package main

import "testing"

// TestMachineHasResidentModel —— 「已在该状态」必须按**驻留**判，不按**声明**判（GAP-20261125-05）。
//
// 病态：卸载后 models 仍含该模型、model 格为空、backend_state=idle，
// 旧逻辑只看 models ⇒ 报"已在该状态"⇒ agent load 永远装不上、也永不冷启。
func TestMachineHasResidentModel(t *testing.T) {
	// ① 声明有 + 正在跑 ⇒ 是驻留
	running := jsonObj{"models": []any{"a-model", "b-model"}, "model": "b-model", "backend_state": "running"}
	if !machineHasResidentModel(running, "b-model") {
		t.Fatal("model 格=目标 且声明清单含它 ⇒ 应判已驻留")
	}
	// ② 声明有 + model 格空（已卸载）⇒ 不是驻留（这正是实测病态）
	unloaded := jsonObj{"models": []any{"a-model", "b-model"}, "model": "", "backend_state": "idle"}
	if machineHasResidentModel(unloaded, "b-model") {
		t.Fatal("model 格为空 ⇒ 未驻留，不许报「已在该状态」（否则 load 永远装不上）")
	}
	// ③ 跑的是别的模型 ⇒ 不是驻留
	other := jsonObj{"models": []any{"a-model", "b-model"}, "model": "a-model"}
	if machineHasResidentModel(other, "b-model") {
		t.Fatal("当前跑的是别的模型 ⇒ 不算驻留")
	}
	// ④ 空快照 / 空模型名 ⇒ 不误判
	if machineHasResidentModel(nil, "b-model") {
		t.Fatal("空快照不该判驻留")
	}
	if machineHasResidentModel(running, "  ") {
		t.Fatal("空模型名不该判驻留")
	}
}
