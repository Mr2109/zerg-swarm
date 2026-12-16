package cocoon

import (
	"fmt"
	"sort"
)

// App 表示一个应用及其依赖关系
type PlanApp struct {
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Dependencies []string `json:"dependencies"`
}

// UpgradeStep 表示升级计划中的一个步骤
type UpgradeStep struct {
	App         PlanApp  `json:"app"`
	Checkpoints []string `json:"checkpoints"`
}

// UpgradePlan 表示完整的升级计划
type UpgradePlan struct {
	Steps []UpgradeStep `json:"steps"`
}

// BuildUpgradePlan 根据应用列表构建拓扑排序的升级计划
// 返回按依赖顺序排列的升级步骤（先被依赖者）
func BuildUpgradePlan(apps []PlanApp) (*UpgradePlan, error) {
	// 构建应用映射
	appMap := make(map[string]*PlanApp)
	for i := range apps {
		appMap[apps[i].Name] = &apps[i]
	}

	// 计算每个应用的入度（被依赖数）
	inDegree := make(map[string]int)
	for _, app := range apps {
		if _, ok := inDegree[app.Name]; !ok {
			inDegree[app.Name] = 0
		}
		for range app.Dependencies {
			inDegree[app.Name]++
		}
	}

	// 构建邻接表（依赖者 -> 被依赖者）
	adjacency := make(map[string][]string)
	for _, app := range apps {
		for _, dep := range app.Dependencies {
			adjacency[dep] = append(adjacency[dep], app.Name)
		}
	}

	// 拓扑排序（Kahn 算法）
	var queue []string
	for name, degree := range inDegree {
		if degree == 0 {
			queue = append(queue, name)
		}
	}

	// 排序队列以保证确定性输出
	sort.Strings(queue)

	var sortedNames []string
	for len(queue) > 0 {
		// 取出第一个元素
		current := queue[0]
		queue = queue[1:]
		sortedNames = append(sortedNames, current)

		// 减少依赖当前应用的节点的入度
		for _, neighbor := range adjacency[current] {
			inDegree[neighbor]--
			if inDegree[neighbor] == 0 {
				queue = append(queue, neighbor)
				// 重新排序以保持确定性
				sort.Strings(queue)
			}
		}
	}

	// 检查是否有环（如果排序后的数量不等于总应用数）
	if len(sortedNames) != len(apps) {
		return nil, fmt.Errorf("依赖关系中存在环，无法生成升级计划")
	}

	// 构建升级步骤
	steps := make([]UpgradeStep, 0, len(sortedNames))
	for _, name := range sortedNames {
		app := appMap[name]
		step := UpgradeStep{
			App: *app,
			Checkpoints: []string{
				fmt.Sprintf("验证 %s 服务健康", app.Name),
				fmt.Sprintf("检查 %s 依赖可用性", app.Name),
			},
		}
		steps = append(steps, step)
	}

	return &UpgradePlan{Steps: steps}, nil
}

// ValidatePlan 验证升级计划的完整性
func ValidatePlan(plan *UpgradePlan) error {
	if plan == nil {
		return fmt.Errorf("升级计划为空")
	}

	if len(plan.Steps) == 0 {
		return fmt.Errorf("升级计划中没有步骤")
	}

	// 检查每个步骤是否都有检查点
	for i, step := range plan.Steps {
		if len(step.Checkpoints) == 0 {
			return fmt.Errorf("步骤 %d (%s) 缺少健康检查点", i+1, step.App.Name)
		}
	}

	return nil
}
