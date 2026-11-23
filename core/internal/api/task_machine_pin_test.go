// task_machine_pin_test.go —— `task ls` 的 machine 列必须跟着钉机走（缺口：machine 列不随钉机更新）。
//
// 真因：任务记录里的 Machine 是建任务时的占位（调度器写死 "local"），
// 真实钉机只活在调度器的内存租约表 chatTaskMachineOf（带 TTL）。
// 判据（四条）：
//  1. 有未过期租约 ⇒ 列出的 machine = 租约那台；
//  2. 租约已过期 ⇒ 回落记录原值（✗ 拿过期租约冒充现役）；
//  3. 没租约 ⇒ 保留记录原值（✗ 编一台）；
//  4. 重新钉到另一台 ⇒ 列出的值随之变。
package api

import (
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

func TestTaskListMachineFollowsPin(t *testing.T) {
	s := &MasterScheduler{chatTaskMachineOf: map[string]machineLease{}}
	tasks := []store.TaskRequest{
		{ID: "task-1", Machine: "local"},
		{ID: "task-2", Machine: "local"},
		{ID: "task-3", Machine: "local"},
	}
	s.chatTaskMachineOf["task-1"] = machineLease{Machine: "edge-node", ExpireAt: time.Now().Add(time.Minute)}
	s.chatTaskMachineOf["task-2"] = machineLease{Machine: "Mr2109", ExpireAt: time.Now().Add(-time.Minute)}

	overlayTaskMachines(tasks, s)

	if tasks[0].Machine != "edge-node" {
		t.Fatalf("① 有未过期租约 ⇒ machine 应为 edge-node，实得 %q", tasks[0].Machine)
	}
	if tasks[1].Machine != "local" {
		t.Fatalf("② 租约过期 ⇒ 应回落记录原值 local，实得 %q（不许拿过期租约冒充）", tasks[1].Machine)
	}
	if tasks[2].Machine != "local" {
		t.Fatalf("③ 无租约 ⇒ 应保留记录原值 local，实得 %q", tasks[2].Machine)
	}

	// ④ 改钉到另一台 ⇒ 读数随之更新
	s.chatTaskMachineOf["task-1"] = machineLease{Machine: "Mr2109", ExpireAt: time.Now().Add(time.Minute)}
	overlayTaskMachines(tasks, s)
	if tasks[0].Machine != "Mr2109" {
		t.Fatalf("④ 改钉后应为 Mr2109，实得 %q", tasks[0].Machine)
	}
}
