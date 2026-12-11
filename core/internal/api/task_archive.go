package api

// task_archive.go — 任务目录归档器（2026-08-20 设计——Mr2109定）
// 生命周期: 活跃（执行中）→ 30 天归档（tar.gz 压缩）→ 90 天删除
// 归档索引: /var/zerg/archive/index.jsonl（可检索——UI 显示已归档）

import (
	"encoding/json"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var (
	archiveDir   = filepath.Join(statepath.RuntimeLogDir(), "zerg-archive")                // 归档目录（压缩包）
	archiveIndex = filepath.Join(statepath.RuntimeLogDir(), "zerg-archive", "index.jsonl") // 归档索引
	archiveAfter = 30 * 24 * time.Hour                                                     // 30 天归档（Mr2109定）
	deleteAfter  = 90 * 24 * time.Hour                                                     // 归档保留 90 天删除（Mr2109定——GitHub 默认标准）
)

// tasksRoot 任务目录根（活跃——可写路径）。
// 待修补 #36: 每次调用解析（statepath.TaskRoot() 读 ZERG_TASK_ROOT，默认 /tmp/zerg-tasks）——
// 不在包初始化时冻结，否则运行期改配置（或测试隔离切根）不生效。
func tasksRoot() string { return statepath.TaskRoot() }

// RunTaskArchive 归档器——扫描任务目录:
// 1. 任务目录最后修改 > 30 天 → 归档（tar.gz 压缩 + 索引 + 删活跃目录）
// 2. 归档文件 > 90 天 → 删除（+ 索引标记）
func RunTaskArchive() {
	os.MkdirAll(archiveDir, 0o755)
	now := time.Now()
	archived := 0
	deleted := 0

	// 1. 归档过期任务目录
	entries, err := os.ReadDir(tasksRoot())
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dirPath := filepath.Join(tasksRoot(), e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) >= archiveAfter {
			// ★ 2026-11-17：只归档 done（Mr2109 定：失败不算完成，不进归档）。
			if st := taskStatusFromState(e.Name()); st != StatusDone {
				log.Printf("⏭️ archive: 跳过 %s（状态 %q，不归档）", e.Name(), st)
				continue
			}
			if archiveTaskDir(dirPath, e.Name()) {
				archived++
			}
		}
	}

	// 2. 删除过期归档（> 90 天）
	archEntries, err := os.ReadDir(archiveDir)
	if err == nil {
		for _, e := range archEntries {
			if !e.IsDir() && filepath.Ext(e.Name()) == ".gz" {
				info, err := e.Info()
				if err != nil {
					continue
				}
				if now.Sub(info.ModTime()) >= deleteAfter {
					os.Remove(filepath.Join(archiveDir, e.Name()))
					markIndexDeleted(e.Name())
					deleted++
				}
			}
		}
	}

	if archived > 0 || deleted > 0 {
		log.Printf("🗄️ task archive: %d archived + %d deleted (archive at 30 days / delete at 90 days — set by Lao Dao)\n", archived, deleted)
	}
}

// taskStatusFromState 从任务账（zerg-tasks.json）按 id 查状态 —— 归档前判「是不是 done」。
// 只读；账里没有这个 id ⇒ 返回空串（调用侧按「非 done」处理，宁可不归档也不误归）。
func taskStatusFromState(taskID string) string {
	buf, err := os.ReadFile(tasksReadPath())
	if err != nil {
		return ""
	}
	var data persistedTasks
	if err := json.Unmarshal(buf, &data); err != nil {
		return ""
	}
	if t, ok := data.History[taskID]; ok && t != nil {
		return t.Status
	}
	for _, t := range data.Queue {
		if t != nil && t.ID == taskID {
			return t.Status
		}
	}
	if t, ok := data.Running[taskID]; ok && t != nil {
		return t.Status
	}
	if t, ok := data.Waiting[taskID]; ok && t != nil {
		return t.Status
	}
	return ""
}

// archiveTaskDir 归档任务目录（tar.gz 压缩 + 索引 + 删活跃目录）
func archiveTaskDir(dirPath, taskID string) bool {
	archivePath := filepath.Join(archiveDir, taskID+".tar.gz")
	cmd := exec.Command("tar", "-czf", archivePath, "-C", tasksRoot(), taskID)
	if err := cmd.Run(); err != nil {
		log.Printf("⚠️ archive failed %s: %v\n", taskID, err)
		return false
	}
	// 写索引（摘要——任务名/时间/大小——可检索）
	info, _ := os.Stat(archivePath)
	indexEntry := map[string]interface{}{
		"task_id":  taskID,
		"archived": time.Now().Format(time.RFC3339),
		"size":     info.Size(),
		"expires":  time.Now().Add(deleteAfter).Format(time.RFC3339),
	}
	if b, err := json.Marshal(indexEntry); err == nil {
		f, err := os.OpenFile(archiveIndex, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			f.Write(append(b, '\n'))
			f.Close()
		}
	}
	// 删活跃目录（归档后——省空间）
	os.RemoveAll(dirPath)
	log.Printf("🗄️ task %s archived (%d bytes)\n", taskID, info.Size())
	return true
}

// markIndexDeleted 索引标记删除（90 天归档删除）
func markIndexDeleted(archiveName string) {
	// 简单: 索引追加删除标记（不重写大索引——防 IO）
	taskID := archiveName[:len(archiveName)-len(".tar.gz")]
	f, err := os.OpenFile(archiveIndex, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(map[string]interface{}{
		"task_id": taskID,
		"deleted": time.Now().Format(time.RFC3339),
	})
	f.Write(append(b, '\n'))
}
