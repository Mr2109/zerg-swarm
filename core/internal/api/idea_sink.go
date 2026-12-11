package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// idea_sink.go —— 建议-02：任务路收口时把「参与者建议」落进候选池。
//
// 为什么要有：壳侧采集（cmd/zerg · chat_suggest_sweep.go）只在**人用 CLI 跑对话**时触发；
// 任务执行体是服务端 runChatTask 起的会话，没有那层壳 ⇒ 任务路的建议一条都没进池
// （实测池内 33 条全部 source=egg 来自对话路，任务路零写入）。

// ideaCand —— 一条待落池的建议（want=去掉「建议N：」后的正文）。
type ideaCand struct {
	want   string
	origin string
}

var ideaSinkMu sync.Mutex

// ideaLineRe —— 正文里的 `建议1：…` / `建议2: …`（全角半角冒号都认）。
var ideaLineRe = regexp.MustCompile(`(?m)^\s*建议\s*[1-9１-９]\s*[：:]\s*(.+?)\s*$`)

// ideaSinkParse —— 从一段正文里抽建议条目（去重、去空、去「无」）。
func ideaSinkParse(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range ideaLineRe.FindAllStringSubmatch(content, -1) {
		t := strings.TrimSpace(m[1])
		if t == "" || t == "无" || t == "無" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// ideaSinkFP —— 与 `gap idea` 同口径的指纹（want|anchor；任务路没有 anchor ⇒ 空）。
func ideaSinkFP(want string) string {
	sum := sha256.Sum256([]byte(want + "|"))
	return hex.EncodeToString(sum[:])
}

// ideaSinkPoolPath —— 候选池件（唯一真源：statepath）。
func ideaSinkPoolPath() string { return statepath.File("zerg-cli-gap-candidates.jsonl") }

// sinkTaskIdeas —— 把某任务会话里 assistant 正文的「建议N：」落进候选池。
//
// 幂等键与 `gap idea add` 同口径：`(source=egg, fp)`；同 fp 只把 seen+1 并补 origin。
// 返回 (新增条数, 命中已有条数)。
func sinkTaskIdeas(task *Task) (int, int) {
	if task == nil || strings.TrimSpace(task.SessionID) == "" {
		return 0, 0
	}
	store, err := chat.OpenChatStore()
	if err != nil || store == nil {
		return 0, 0
	}
	msgs, err := store.ListMessages(task.SessionID)
	if err != nil || len(msgs) == 0 {
		return 0, 0
	}
	var cands []ideaCand
	for _, m := range msgs {
		if m == nil || m.Role != "assistant" || strings.TrimSpace(m.Content) == "" {
			continue
		}
		for _, w := range ideaSinkParse(m.Content) {
			cands = append(cands, ideaCand{want: w, origin: task.ID + "#" + itoa64(m.ID)})
		}
	}
	if len(cands) == 0 {
		return 0, 0
	}
	return ideaSinkWrite(cands, task.ID)
}

// ideaSinkWrite —— 锁内读池、按 (egg,fp) 幂等合并、追加新行。抽出来便于单测。
func ideaSinkWrite(cands []ideaCand, taskID string) (int, int) {
	ideaSinkMu.Lock()
	defer ideaSinkMu.Unlock()

	path := ideaSinkPoolPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, 0
	}
	// 先扫现有 fp（只认 source=egg 的行）
	have := map[string]int{} // fp → 行号（0-based）
	var lines []string
	if b, rerr := os.ReadFile(path); rerr == nil {
		for _, ln := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			lines = append(lines, ln)
			var row map[string]any
			if json.Unmarshal([]byte(ln), &row) == nil {
				if src, _ := row["source"].(string); src == "egg" {
					if fp, _ := row["fp"].(string); fp != "" {
						have[fp] = len(lines) - 1
					}
				}
			}
		}
	}

	added, touched := 0, 0
	now := time.Now().UTC().Format(time.RFC3339)
	seq := len(lines)
	for _, c := range cands {
		fp := ideaSinkFP(c.want)
		if idx, ok := have[fp]; ok {
			// 已有：seen+1 + 补 origin（不改 want）
			var row map[string]any
			if json.Unmarshal([]byte(lines[idx]), &row) == nil {
				if s, _ := row["seen"].(float64); s > 0 {
					row["seen"] = s + 1
				} else {
					row["seen"] = 2.0
				}
				if o, _ := row["origin"].(string); o == "" {
					row["origin"] = c.origin
				}
				if b, merr := json.Marshal(row); merr == nil {
					lines[idx] = string(b)
					touched++
				}
			}
			continue
		}
		seq++
		row := map[string]any{
			"cid":        "CAND-" + time.Now().Format("20060102") + "-T" + itoa64(int64(seq)),
			"source":     "egg",
			"raw":        c.want,
			"want":       c.want,
			"created_at": now,
			"ttl_days":   14.0,
			"status":     "pending",
			"fp":         fp,
			"seen":       1.0,
			"origin":     c.origin,
		}
		b, merr := json.Marshal(row)
		if merr != nil {
			continue
		}
		lines = append(lines, string(b))
		have[fp] = len(lines) - 1
		added++
	}
	if added == 0 && touched == 0 {
		return 0, 0
	}
	tmp := path + ".tmp"
	if werr := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); werr != nil {
		return 0, 0
	}
	if rerr := os.Rename(tmp, path); rerr != nil {
		return 0, 0
	}
	return added, touched
}

// itoa64 —— 小工具（避免为一个数字再引 strconv 到本文件之外的地方）。
func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	// ★ 2026-12-09（判据件抓到的边界）：原实现只有 `for v > 0` ⇒ **负数返回空串**，
	//   把「不可能发生」当成保证；真出现时是**静默空值**（落盘/TSV 里一列凭空消失）。
	//   改为按无符号幅值 + 前置负号，i64 最小值的绝对值也用 `-(v+1)+1` 避开溢出。
	neg := v < 0
	var u uint64
	if neg {
		u = uint64(-(v + 1)) + 1
	} else {
		u = uint64(v)
	}
	var buf [21]byte
	i := len(buf)
	for u > 0 {
		i--
		buf[i] = byte('0' + u%10)
		u /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
