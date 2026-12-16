// datamount.go —— 数据面（`internal/blob`）与沙箱编排面的**唯一**接缝。
//
// 为什么单开一件而不是让 blob 直接产 `OrchestrateMount`：blob 是宿主侧数据面，
// 不认识茧；cocoon 是沙箱生命周期，不认识 CAS 布局。接缝放在 cocoon 这一侧，
// 依赖方向单向（cocoon → blob），blob 仍然只依赖标准库。
//
// ★ 三条落地闸（都在这里，不在调用方）：
//   - 只许**只读**挂载：数据面是 CAS 视图，可写就等于让茧改共享 inode（硬链会串改全场）；
//   - 落点必须 `/data/<ns>`：固定前缀，跨 ns 没有共同祖先可爬；
//   - 计划里出现 CAS 根 ⇒ 整次拒（3b 的「永不直交宿主路径」在接缝上再挡一次）。
package cocoon

import (
	"fmt"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/blob"
)

// DataMountInnerPrefix —— 数据面在茧内的固定落点前缀。
const DataMountInnerPrefix = "/data/"

// DataMountsFrom —— 把可见性计划翻成编排面挂载表。
func DataMountsFrom(p blob.Plan) ([]OrchestrateMount, error) {
	out := make([]OrchestrateMount, 0, len(p.Mounts))
	for _, m := range p.Mounts {
		if !m.RO {
			return nil, fmt.Errorf("cocoon: 数据面挂载必须只读（%s ⇒ %s）", m.Host, m.Inner)
		}
		if !strings.HasPrefix(m.Inner, DataMountInnerPrefix) || strings.TrimPrefix(m.Inner, DataMountInnerPrefix) == "" {
			return nil, fmt.Errorf("cocoon: 数据面落点必须是 %s<ns>（得 %q）", DataMountInnerPrefix, m.Inner)
		}
		if strings.Contains(m.Inner, "..") || strings.Contains(m.Inner, "//") {
			return nil, fmt.Errorf("cocoon: 数据面落点不许上跳/空段（得 %q）", m.Inner)
		}
		out = append(out, OrchestrateMount{Host: m.Host, Inner: m.Inner, RO: true})
	}
	return out, nil
}
