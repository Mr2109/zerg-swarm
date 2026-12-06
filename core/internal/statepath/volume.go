package statepath

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// VolumeKeyOf —— 路径所在卷的 dev 号（同卷判定用 · 任务 1795230134491705000）。
// 路径本身不存在时取父目录（目标尚未创建也能判卷）；两侧都取不到 ⇒ 调用方按 false 处理（fail-closed）。
func VolumeKeyOf(p string) (uint64, error) {
	if p == "" {
		return 0, fmt.Errorf("statepath: 空路径无法判卷")
	}
	// 路径（或其父链）可能尚未创建 ⇒ 逐级向上找第一个存在的祖先。
	for i := 0; i < 16; i++ {
		if _, err := os.Stat(p); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return 0, err
		}
		parent := filepath.Dir(p)
		if parent == p {
			return 0, fmt.Errorf("statepath: 路径 %q 全链不存在，无法判卷", p)
		}
		p = parent
	}
	fi, err := os.Stat(p)
	if err != nil {
		return 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("statepath: 取不到 %s 的卷信息", p)
	}
	return uint64(st.Dev), nil
}

// SameVolume —— 两路径是否同卷。任一侧判不出 ⇒ false（fail-closed，宁可报不同卷也不放行）。
// 用途：状态目录与落件目标必须同卷（跨卷 rename 不是原子的，半截件会留坑）。
func SameVolume(a, b string) bool {
	ka, ea := VolumeKeyOf(a)
	kb, eb := VolumeKeyOf(b)
	return ea == nil && eb == nil && ka == kb
}
