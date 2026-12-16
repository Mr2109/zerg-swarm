package cocoon

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/blob"
)

// 正控：一个 ns ⇒ 一条只读挂载、落点 /data/<ns>。
func TestDataMountsFromPlan(t *testing.T) {
	m, err := DataMountsFrom(blob.Plan{Mounts: []blob.Mount{{Host: "/farm/app/view", Inner: "/data/app", RO: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 1 || m[0].Host != "/farm/app/view" || m[0].Inner != "/data/app" || !m[0].RO {
		t.Fatalf("转换结果不对：%+v", m)
	}
}

// 负控：可写挂载 / 非 /data 落点 / 上跳一律拒（接缝上的三道闸）。
func TestDataMountsRejectBadPlan(t *testing.T) {
	cases := []blob.Plan{
		{Mounts: []blob.Mount{{Host: "/farm/app", Inner: "/data/app", RO: false}}},
		{Mounts: []blob.Mount{{Host: "/cas/objects", Inner: "/data", RO: true}}},
		{Mounts: []blob.Mount{{Host: "/farm/app", Inner: "/etc/app", RO: true}}},
		{Mounts: []blob.Mount{{Host: "/farm/app", Inner: "/data/../etc", RO: true}}},
		{Mounts: []blob.Mount{{Host: "/farm/app", Inner: "/data//app", RO: true}}},
	}
	for i, p := range cases {
		if _, err := DataMountsFrom(p); err == nil {
			t.Fatalf("第 %d 例应拒：%+v", i, p)
		}
	}
}
