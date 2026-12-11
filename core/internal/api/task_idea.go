package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// ideaPoolName 执行者意见候选池（与 CLI `gap idea` 共用同一个件、同一种行格式）。
const ideaPoolName = "zerg-cli-gap-candidates.jsonl"

type taskIdeaRow struct {
	CID       string `json:"cid"`
	Source    string `json:"source"`
	Raw       string `json:"raw"`
	CreatedAt string `json:"created_at"`
	TTLDays   int    `json:"ttl_days"`
	Status    string `json:"status"`
	FP        string `json:"fp"`
}

// sweepTaskSuggestions 任务收口时把正文里的「建议N：…」落进候选池。
//
// 与 CLI 侧 chatSuggestSweep 同一口径：source/raw，fp = sha256(source\x00raw)[:12]，
// status=pending、ttl=7 天；同 fp 已存在 ⇒ 跳过（幂等，跑几次都只一行）。
// 只增不改、失败只打日志（收口不能被它拖住）。
func sweepTaskSuggestions(task *Task, content string) {
	if task == nil || strings.TrimSpace(content) == "" {
		return
	}
	var raws []string
	for _, line := range strings.Split(content, "\n") {
		l := strings.TrimSpace(line)
		// ★ IDEA-0B（2026-12-10 · Mr2109 拍「记意见只能是缺陷和优化」）：
		//   任务收口这条采集路与 CLI 侧 `chatSuggestSweep` 同口径 —— **只认「障碍：」**。
		//   旧「建议N」是宪法强填格式（每轮必给 3 条）的产物，实测 87% 是无落点套话；
		//   主池 1355 条里绝大多数来自它。上游已断源，这里作下游兜底：不收、不写池。
		if !strings.HasPrefix(l, "障碍") {
			continue
		}
		if len([]rune(l)) < 4 {
			continue
		}
		raws = append(raws, l)
	}
	if len(raws) == 0 {
		return
	}

	path := statepath.File(ideaPoolName)
	existing := map[string]bool{}
	todayCount := 0
	day := time.Now().Format("20060102")
	if b, err := os.ReadFile(path); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(l) == "" {
				continue
			}
			var r taskIdeaRow
			if json.Unmarshal([]byte(l), &r) != nil {
				continue
			}
			if r.FP != "" {
				existing[r.FP] = true
			}
			if strings.Contains(r.CID, day) {
				todayCount++
			}
		}
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Printf("⚠️ scheduler: 意见池打不开（%v）⇒ 本任务建议未落池", err)
		return
	}
	defer f.Close()

	added := 0
	for _, raw := range raws {
		sum := sha256.Sum256([]byte("task\x00" + raw))
		fp := hex.EncodeToString(sum[:])[:12]
		if existing[fp] {
			continue
		}
		todayCount++
		row := taskIdeaRow{
			CID:       fmt.Sprintf("CAND-%s-%02d", day, todayCount),
			Source:    "task",
			Raw:       raw,
			CreatedAt: time.Now().Format(time.RFC3339),
			TTLDays:   7,
			Status:    "pending",
			FP:        fp,
		}
		data, err := json.Marshal(row)
		if err != nil {
			continue
		}
		if _, err := f.Write(append(data, '\n')); err != nil {
			log.Printf("⚠️ scheduler: 意见池写入失败：%v", err)
			return
		}
		existing[fp] = true
		added++
	}
	if added > 0 {
		log.Printf("🧾 scheduler: task %s 的建议已落池 %d 条", task.ID, added)
	}
}
