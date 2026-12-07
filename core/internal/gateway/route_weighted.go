// route_weighted.go —— 按机权重加权随机（GAP-20261207-06 第二步）。
//
// 背景：`pickRoute` 原先「同档同分取列表靠前者」⇒ fleet.yaml 里第一条永远先被压满，
// 与「按机吞吐加权分流」的设计不符。权重取 `ModelCandidate.TokPerSec`（实测 decode t/s，
// 由标定写入），缺失/非正 ⇒ 按 1 处理（等权，绝不因为「没标定」把候选排掉）。
//
// 选路语义保持既有优先级不变：
//  1. 机器种类档（tier）小者优先 —— 只有最小 tier 的候选进入池子；
//  2. 池内取打分最高者 —— 只有最高分的候选进入池子；
//  3. 池内多个 ⇒ 按 TokPerSec 加权随机（本文件唯一的改动点）。
package gateway

import (
	"math/rand"
	"os"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

// EnvRouteWeighted 开关：1/on/true 才按吞吐加权随机；缺省关 ⇒ 选路逐字回到原逻辑。
const EnvRouteWeighted = "ZERG_ROUTE_WEIGHTED"

// routeWeightedEnabled 读开关（每次现读，便于测试注入 os.Setenv）。
func routeWeightedEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvRouteWeighted))) {
	case "1", "on", "true", "yes":
		return true
	}
	return false
}

// routeCand 一个参与选路的候选及其排序键（tier 小优先、score 大优先）。
type routeCand struct {
	cand  config.ModelCandidate
	tier  int
	score int
	memGB int
}

// pickWeightedByScore 在「最小 tier + 最高 score」的池子里按 TokPerSec 加权随机。
// 池内只有一个 ⇒ 直接返回它（行为与原先逐字一致）。
// 返回 ok=false 仅在输入为空时（调用方保留既有 best 兜底逻辑）。
func pickWeightedByScore(cs []routeCand, rnd *rand.Rand) (routeCand, bool) {
	if len(cs) == 0 {
		return routeCand{}, false
	}
	minTier := cs[0].tier
	for _, c := range cs {
		if c.tier < minTier {
			minTier = c.tier
		}
	}
	bestScore := cs[0].score
	for _, c := range cs {
		if c.tier == minTier && c.score > bestScore {
			bestScore = c.score
		}
	}
	pool := make([]routeCand, 0, len(cs))
	total := 0.0
	for _, c := range cs {
		if c.tier != minTier || c.score != bestScore {
			continue
		}
		w := c.cand.TokPerSec
		if w <= 0 {
			w = 1 // 未标定 ⇒ 等权，不许把候选排掉
		}
		pool = append(pool, c)
		total += w
	}
	if len(pool) == 0 {
		return routeCand{}, false
	}
	if len(pool) == 1 {
		return pool[0], true
	}
	if rnd == nil {
		rnd = rand.New(rand.NewSource(rand.Int63())) //nolint:gosec // 选路不需要密码学随机
	}
	r := rnd.Float64() * total
	for _, c := range pool {
		w := c.cand.TokPerSec
		if w <= 0 {
			w = 1
		}
		r -= w
		if r <= 0 {
			return c, true
		}
	}
	return pool[len(pool)-1], true
}
