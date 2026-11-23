// guard_single_impl_test.go —— 第④步：防回潮门。
//
// 病（本轮刚治的）：同一格式有两份「解包实现」—— core 的 zegExtractV2 与 agent 的 eggpkg，
// 修一边忘一边 ⇒ 同一种蛋在两处行为不同（本机展得开、edge-node 展不开这类故障的根）。
//
// 判据（可红）：
//  1. `shared/eggpkg` **之外**（`core/`、`agent/`）不许再定义解包函数
//     （名字以 `zegExtract` 开头，或叫 `ExpandEgg(`）—— 只许调共享包；
//  2. 允许清单只放「规格读端/写入端」文件：它们只读段表或写蛋，不负责把段**解到目录**。
//
// 边界（如实写）：本门按**函数名与文件**判，不做语义级「谁在解析 EROFS」分析；
// 语义级扫描留作后续（此处不装作已经覆盖）。
package eggpkg

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// extractImplMarkers —— 出现即视为「又写了一份解包实现」。
var extractImplMarkers = []string{
	"func zegExtract", // core 侧原来的名字族
	"func ExpandEgg(", // 共享包里的名字，别处再定义就是第二份
}

func TestNoSecondExtractImpl(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	repo := filepath.Join(filepath.Dir(thisFile), "..", "..")
	sharedDir := filepath.Join(repo, "shared", "eggpkg")

	var bad []string
	for _, root := range []string{filepath.Join(repo, "core"), filepath.Join(repo, "agent")} {
		_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() || !strings.HasSuffix(p, ".go") {
				return nil
			}
			if strings.HasPrefix(p, sharedDir) {
				return nil
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return nil
			}
			s := string(b)
			for _, m := range extractImplMarkers {
				if strings.Contains(s, m) {
					rel, _ := filepath.Rel(repo, p)
					bad = append(bad, rel+" 含 "+m)
					break
				}
			}
			return nil
		})
	}
	if len(bad) > 0 {
		t.Fatalf("解包实现只许有一份（shared/eggpkg），发现第二处：\n  %s", strings.Join(bad, "\n  "))
	}
}
