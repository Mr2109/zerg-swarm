// egg_v2_extract.go —— v2 蛋解包（本机 macOS 也能用：不解挂载、只读段表 + 按 off/size 取文件）。
//
// 为什么要有它：本机卵库 272G 都是 v2 布局，v3 只能直挂 Linux EROFS ⇒
// 没有这条路径，本机永远升不了 v3（只能把整库搬到 Linux 主机转，代价不可接受）。
//
// ★ 复用纪律（GAP-20261122-03）：解析一律走 core 自己的 `zegParseIndex`（v1/v2 全支持，
// 带 `LinkTarget` 与 `zegRefusePath` 路径安全），本件只负责**写出**，不再自造一份段表解析。
package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// zegEggLayoutOf —— 读头判布局（1=v1 前缀 / 2=v2 段表 / 3=v3 镜像）。
func zegEggLayoutOf(eggPath string) (int, error) {
	f, err := os.Open(eggPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	h := make([]byte, 8)
	if _, err := io.ReadFull(f, h); err != nil {
		return 0, err
	}
	if string(h[0:4]) != zegMagic {
		return 0, fmt.Errorf("不是蛋件（magic=%q）", string(h[0:4]))
	}
	return int(binary.LittleEndian.Uint32(h[4:8])), nil
}
