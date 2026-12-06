package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

func modelCfg() *config.FleetConfig {
	return &config.FleetConfig{
		Fleet: map[string]config.FleetNode{
			"Mr2109": {Host: "127.0.0.1", Port: 8100},
			"pc02": {Host: "<worker-ip>", Port: 8100},
		},
		Models: map[string][]config.ModelCandidate{
			"qwen4-35b": {{Host: "Mr2109"}, {Host: "pc02"}, {Host: "local"}, {Host: "pc02"}},
		},
	}
}

func TestMachinesForModelDedupAndRoster(t *testing.T) {
	t.Setenv("ZERG_MODEL_LOCKS", filepath.Join(t.TempDir(), "none.json"))
	got := machinesForModel(modelCfg(), "qwen4-35b")
	if len(got) != 2 || got[0] != "Mr2109" || got[1] != "pc02" {
		t.Fatalf("应去重去 local、只留名册机，得到 %v", got)
	}
}

func TestMachinesForModelLockedToOther(t *testing.T) {
	p := filepath.Join(t.TempDir(), "model_locks.json")
	t.Setenv("ZERG_MODEL_LOCKS", p)
	body := `{"id":"model-locks.v1","locks":[{"machine":"Mr2109","model":"qwen38-strata-iq2xs"}]}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got := machinesForModel(modelCfg(), "qwen4-35b")
	if len(got) != 1 || got[0] != "pc02" {
		t.Fatalf("锁给别的模型的 Mr2109 应被剔除，得到 %v", got)
	}
}

func TestMachinesForModelExpiredLockIgnored(t *testing.T) {
	p := filepath.Join(t.TempDir(), "model_locks.json")
	t.Setenv("ZERG_MODEL_LOCKS", p)
	past := time.Now().Add(-time.Minute).Format(time.RFC3339)
	body := `{"id":"model-locks.v1","locks":[{"machine":"Mr2109","model":"qwen38-strata-iq2xs","expires_at":"` + past + `"}]}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := machinesForModel(modelCfg(), "qwen4-35b"); len(got) != 2 {
		t.Fatalf("过期锁不应剔除，得到 %v", got)
	}
}

func TestMachinesForModelBadFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "model_locks.json")
	t.Setenv("ZERG_MODEL_LOCKS", p)
	if err := os.WriteFile(p, []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := machinesForModel(modelCfg(), "qwen4-35b"); len(got) != 2 {
		t.Fatalf("坏件不应剔除，得到 %v", got)
	}
}
