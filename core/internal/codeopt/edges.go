package codeopt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrToolMissing is returned when a required tool (deadcode/callgraph) is not found.
var ErrToolMissing = errors.New("codeopt: tool missing")

// HasInbound reports whether symbol has inbound edges in pkg's call graph.
// Returns (hasInbound, evidence, err); evidence describes the judgment basis (deadcode output lines / callgraph edge count).
func HasInbound(pkg, symbol string) (bool, string, error) {
	// First check if symbol is in deadcode output (if it's dead, it has no inbound edges)
	deadFuncs, err := DeadFuncs(pkg)
	if err != nil {
		return false, "", fmt.Errorf("deadcode check failed: %w", err)
	}

	// Check if symbol is in deadcode list
	for _, fn := range deadFuncs {
		if fn == symbol {
			return false, fmt.Sprintf("symbol %q found in deadcode output (unreachable)", symbol), nil
		}
	}

	// Symbol is not dead, check callgraph for inbound edges
	inbound, evidence, err := callgraphInbound(pkg, symbol)
	if err != nil {
		return false, "", err
	}

	return inbound, evidence, nil
}

// DeadFuncs returns unreachable function names in pkg (parsed from deadcode output).
func DeadFuncs(pkg string) ([]string, error) {
	bin, err := findTool("deadcode")
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "-test", "-json", "./...")
	cmd.Dir = pkg

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	if err != nil {
		// If exit code is non-zero but we have output, still try to parse
		if stdout.Len() == 0 {
			// Complete failure: return error with first 300 chars of stderr
			errMsg := stderr.String()
			if len(errMsg) > 300 {
				errMsg = errMsg[:300]
			}
			return nil, fmt.Errorf("deadcode failed: %w (stderr: %s)", err, errMsg)
		}
		// Non-zero exit but has output: continue parsing
	}

	// Parse JSON output
	var pkgs []struct {
		Name  string `json:"Name"`
		Path  string `json:"Path"`
		Funcs []struct {
			Name     string `json:"Name"`
			Position struct {
				File string `json:"File"`
				Line int    `json:"Line"`
			} `json:"Position"`
		} `json:"Funcs"`
	}

	if err := json.Unmarshal(stdout.Bytes(), &pkgs); err != nil {
		return nil, fmt.Errorf("failed to parse deadcode output: %w", err)
	}

	var funcs []string
	for _, p := range pkgs {
		for _, f := range p.Funcs {
			funcs = append(funcs, f.Name)
		}
	}

	return funcs, nil
}

// callgraphInbound checks callgraph for inbound edges to symbol.
func callgraphInbound(pkg, symbol string) (bool, string, error) {
	bin, err := findTool("callgraph")
	if err != nil {
		return false, "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "-algo", "cha", "./...")
	cmd.Dir = pkg

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	if err != nil {
		errMsg := stderr.String()
		if len(errMsg) > 300 {
			errMsg = errMsg[:300]
		}
		return false, "", fmt.Errorf("callgraph failed: %w (stderr: %s)", err, errMsg)
	}

	// Parse callgraph output: caller\tedge\tcallee
	// Look for edges where callee matches symbol
	inboundCount := 0
	lines := strings.Split(stdout.String(), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		callee := parts[2]
		// Check if callee matches symbol (could be package.Symbol or just Symbol)
		if strings.HasSuffix(callee, "."+symbol) || callee == symbol {
			inboundCount++
		}
	}

	if inboundCount > 0 {
		return true, fmt.Sprintf("callgraph found %d inbound edge(s) to %q", inboundCount, symbol), nil
	}

	return false, fmt.Sprintf("callgraph found 0 inbound edges to %q", symbol), nil
}

// findTool locates a tool binary: first in PATH, then in $HOME/go/bin.
func findTool(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", ErrToolMissing
	}

	p := filepath.Join(home, "go", "bin", name)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p, nil
	}

	return "", ErrToolMissing
}
