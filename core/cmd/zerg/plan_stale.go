package main

// plan_stale.go —— 计划件**过期校验**（L1-T4a 基础能力）。
//
// 病：计划是「先算、后做」，可它算的时候读的那些件（被改的那个 `.go`、那条契约表、
// 那份基线）在计划到手之后还会被别人改。照着旧读数去做，判词「改成 X」落在一个
// 早就不是 Y 的件上 —— 改是改了，改错了地方，且事后看不出是「计划旧了」。
//
// 治法：计划落盘时把每一步依赖的件连同**那一刻的 sha256** 一起存进快照（`snapshot`），
// 执行前逐件现算一遍：值不同 ⇒ 计划过期；件不见了 ⇒ 也算过期（删件比改件更狠）。
// 逐件判、逐件报，✗ 不在第一处不符就停 —— 人要知道「一共旧了几件」。
//
// 口径：`path` 原样用（绝对路径 / 相对 cwd 的相对路径都收）；sha256 收大写也认（比前归一）。
// 空快照 ⇒ 交回错误（「没有可核的件」不能当成「全都对」）。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// planStaleEntry —— 快照里的一条：件 ＋ 计划生成时它的 sha256（小写十六进制）。
type planStaleEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// planStaleCheck —— 逐件现算 sha256 比对快照。全部相符 ⇒ nil；否则交回一条
// **逐件点名**的错误（「plan 生成后 <件> 已变（记录 A / 现值 B）」/「…已不存在」）。
func planStaleCheck(snapshot []planStaleEntry) error {
	if len(snapshot) == 0 {
		return errors.New("plan 快照为空 —— 没有可核的件（拒绝把「无可核」当「全都对」）")
	}
	var problems []string
	for i, e := range snapshot {
		p := strings.TrimSpace(e.Path)
		if p == "" {
			problems = append(problems, fmt.Sprintf("第 %d 条缺 path", i+1))
			continue
		}
		want := strings.ToLower(strings.TrimSpace(e.SHA256))
		if want == "" {
			problems = append(problems, fmt.Sprintf("%s 缺 sha256（记录为空）", p))
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				problems = append(problems, fmt.Sprintf("plan 生成后 %s 已不存在（记录 %s）", p, want))
				continue
			}
			problems = append(problems, fmt.Sprintf("plan 生成后 %s 读不出来（记录 %s）：%v", p, want, err))
			continue
		}
		sum := sha256.Sum256(b)
		got := hex.EncodeToString(sum[:])
		if got != want {
			problems = append(problems, fmt.Sprintf("plan 生成后 %s 已变（记录 %s / 现值 %s）", p, want, got))
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "；"))
	}
	return nil
}

// planStaleSnapshotOf —— 便捷构造：按路径清单**现读**造一份快照（计划落盘那一刻用）。
// 件读不出来 ⇒ 交回错误（快照不许带「读不到」的空洞，否则那份计划永远判不了 stale）。
func planStaleSnapshotOf(paths []string) ([]planStaleEntry, error) {
	out := make([]planStaleEntry, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, errors.New("快照路径为空")
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("造快照读不出 %s：%v", p, err)
		}
		sum := sha256.Sum256(b)
		out = append(out, planStaleEntry{Path: filepath.Clean(p), SHA256: hex.EncodeToString(sum[:])})
	}
	return out, nil
}
