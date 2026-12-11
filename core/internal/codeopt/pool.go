package codeopt

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Pool manages the candidate pool with capacity, dedup, eviction, and TTL sweep.
type Pool struct {
	dir string
	cap int
}

// OpenPool opens or creates the pool at dir. cap<=0 defaults to 500.
func OpenPool(dir string, cap int) (*Pool, error) {
	if cap <= 0 {
		cap = 500
	}
	candDir := filepath.Join(dir, "candidates")
	if err := os.MkdirAll(candDir, 0755); err != nil {
		return nil, err
	}
	return &Pool{dir: dir, cap: cap}, nil
}

// Put adds a candidate. Returns (accepted, reason, err).
// Dedup by DedupKey: if already exists => (false, "dup", nil).
// Over capacity => evict lowest value_score, log, then accept.
func (p *Pool) Put(c Candidate) (bool, string, error) {
	if err := c.Validate(); err != nil {
		return false, "", err
	}

	key := c.DedupKey()

	// Check dedup: scan existing candidates for same DedupKey.
	existing, err := p.List()
	if err != nil {
		return false, "", err
	}
	for _, e := range existing {
		if e.DedupKey() == key {
			return false, "dup", nil
		}
	}

	// Check capacity: evict lowest value_score if at cap.
	if len(existing) >= p.cap {
		lowest := existing[0]
		for _, e := range existing {
			if e.ValueScore < lowest.ValueScore {
				lowest = e
			}
		}
		// Remove lowest from candidates dir.
		candPath := filepath.Join(p.dir, "candidates", lowest.ID+".json")
		if err := os.Remove(candPath); err != nil {
			return false, "", err
		}
		p.logLine("evict", lowest.ID, fmt.Sprintf("value_score=%d", lowest.ValueScore))
	}

	// Save the new candidate.
	if _, err := SaveCandidate(p.dir, c); err != nil {
		return false, "", err
	}
	return true, "", nil
}

// List returns all candidates in the pool.
func (p *Pool) List() ([]Candidate, error) {
	return ListCandidates(p.dir)
}

// Next returns the highest value_score candidate (desc), tie-break by created_at asc.
func (p *Pool) Next() (Candidate, bool, error) {
	cands, err := p.List()
	if err != nil {
		return Candidate{}, false, err
	}
	if len(cands) == 0 {
		return Candidate{}, false, nil
	}
	// 只出「可落码」的候选 —— applied/rejected 是终态，绝不能再被领走（R2 审阅 #5）。
	ready := make([]Candidate, 0, len(cands))
	for _, c := range cands {
		if c.Status == "pooled" || c.Status == "pending" {
			ready = append(ready, c)
		}
	}
	if len(ready) == 0 {
		return Candidate{}, false, nil
	}
	sort.SliceStable(ready, func(i, j int) bool {
		if ready[i].ValueScore != ready[j].ValueScore {
			return ready[i].ValueScore > ready[j].ValueScore
		}
		return ready[i].CreatedAt < ready[j].CreatedAt
	})
	return ready[0], true, nil
}

// MarkApplied sets status to "applied" and adds commit_sha, preserving other fields.
func (p *Pool) MarkApplied(id, commitSHA string) error {
	return p.patchStatus(id, "applied", map[string]string{"commit_sha": commitSHA})
}

// MarkRejected sets status to "rejected" and adds reason, preserving other fields.
func (p *Pool) MarkRejected(id, reason string) error {
	return p.patchStatus(id, "rejected", map[string]string{"reason": reason})
}

// Sweep moves candidates older than ttlDays to candidates/archived/.
// ttlDays<=0 defaults to 90. Returns count archived.
func (p *Pool) Sweep(now time.Time, ttlDays int) (int, error) {
	if ttlDays <= 0 {
		ttlDays = 90
	}
	cutoff := now.Add(-time.Duration(ttlDays) * 24 * time.Hour)

	candDir := filepath.Join(p.dir, "candidates")
	archDir := filepath.Join(candDir, "archived")
	if err := os.MkdirAll(archDir, 0755); err != nil {
		return 0, err
	}

	entries, err := os.ReadDir(candDir)
	if err != nil {
		return 0, err
	}

	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(candDir, e.Name()))
		if err != nil {
			continue
		}
		var c Candidate
		if err := json.Unmarshal(data, &c); err != nil {
			continue
		}
		created, err := time.Parse(time.RFC3339, c.CreatedAt)
		if err != nil {
			continue
		}
		if created.Before(cutoff) {
			src := filepath.Join(candDir, e.Name())
			dst := filepath.Join(archDir, e.Name())
			if err := os.Rename(src, dst); err != nil {
				return count, err
			}
			p.logLine("archive", c.ID, fmt.Sprintf("age_days=%d", int(now.Sub(created).Hours()/24)))
			count++
		}
	}
	return count, nil
}

// patchStatus reads the candidate JSON as a map, updates status + extra fields, writes back.
func (p *Pool) patchStatus(id, status string, extra map[string]string) error {
	path := filepath.Join(p.dir, "candidates", id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	m["status"] = status
	for k, v := range extra {
		m[k] = v
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

// logLine appends a JSONL line to <dir>/../pool.log.
func (p *Pool) logLine(action, id, reason string) {
	logPath := filepath.Join(p.dir, "..", "pool.log")
	entry := map[string]string{
		"ts":     time.Now().UTC().Format(time.RFC3339),
		"action": action,
		"id":     id,
		"reason": reason,
	}
	line, _ := json.Marshal(entry)
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(line)
	f.Write([]byte("\n"))
}
