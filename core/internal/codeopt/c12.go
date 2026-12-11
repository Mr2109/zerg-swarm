package codeopt

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ApplyRecord is a fact record of a code application (written by apply-candidate at apply time).
type ApplyRecord struct {
	CandidateID string `json:"candidate_id"`
	File        string `json:"file"`
	CommitSHA   string `json:"commit_sha"`
	AppliedAt   string `json:"applied_at"` // RFC3339
}

// RevertQuery checks whether a commit was reverted after `since`.
// Criterion: git log --since=<since> --grep="This reverts commit <sha>" — hit means reverted.
func RevertQuery(repoDir, commitSHA string, since time.Time) (reverted bool, evidence string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	grepPattern := fmt.Sprintf("This reverts commit %s", commitSHA)
	cmd := exec.CommandContext(ctx, "git", "-C", repoDir, "log", "--since="+since.Format(time.RFC3339), "--grep="+grepPattern)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return false, "", nil
		}
		return false, "", err
	}
	output := strings.TrimSpace(string(out))
	if output == "" {
		return false, "", nil
	}
	return true, output, nil
}

// AuditOutcome determines whether an apply record has "gone bad".
// Returns (bad, reason): bad=true means reason ∈ {"reverted", "gate_red"}.
func AuditOutcome(repoDir string, rec ApplyRecord, gateFn func(file string) (bool, string)) (bool, string, error) {
	appliedAt, err := time.Parse(time.RFC3339, rec.AppliedAt)
	if err != nil {
		return false, "", fmt.Errorf("invalid applied_at: %w", err)
	}

	reverted, _, err := RevertQuery(repoDir, rec.CommitSHA, appliedAt)
	if err != nil {
		return false, "", err
	}
	if reverted {
		return true, "reverted", nil
	}

	if gateFn != nil {
		ok, _ := gateFn(rec.File)
		if !ok {
			return true, "gate_red", nil
		}
	}

	return false, "", nil
}

// penaltyLine is one JSONL record in penalty.jsonl.
type penaltyLine struct {
	File   string  `json:"file"`
	Weight float64 `json:"weight"`
	Reason string  `json:"reason"`
	TS     string  `json:"ts"`
}

// PenalizeFile appends a penalty line to <dir>/penalty.jsonl.
// Weight rule: each penalty subtracts 0.2, floor 0.0; cumulative per file.
func PenalizeFile(dir, file, reason string) (newWeight float64, err error) {
	current, err := FileWeight(dir, file)
	if err != nil {
		return 0, err
	}
	// 保留两位小数 —— 否则 0.8-0.2=0.6000000000000001 会写进账并逐次漂移。
	newWeight = math.Round((current-0.2)*100) / 100
	if newWeight < 0.0 {
		newWeight = 0.0
	}

	p := penaltyLine{
		File:   file,
		Weight: newWeight,
		Reason: reason,
		TS:     time.Now().Format(time.RFC3339),
	}

	path := filepath.Join(dir, "penalty.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	line, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return 0, err
	}
	return newWeight, nil
}

// FileWeight reads the current weight for a file (no record ⇒ 1.0).
// Scans all lines in penalty.jsonl and takes the latest weight for that file.
func FileWeight(dir, file string) (float64, error) {
	path := filepath.Join(dir, "penalty.jsonl")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 1.0, nil
		}
		return 0, err
	}
	defer f.Close()

	var latest float64
	found := false
	dec := json.NewDecoder(f)
	for dec.More() {
		var p penaltyLine
		if err := dec.Decode(&p); err != nil {
			return 0, err
		}
		if p.File == file {
			latest = p.Weight
			found = true
		}
	}
	if !found {
		return 1.0, nil
	}
	return latest, nil
}
