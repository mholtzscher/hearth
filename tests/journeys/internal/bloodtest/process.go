//go:build integration

package bloodtest

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	pipeTimeout = 2 * time.Second
	exitTimeout = 5 * time.Second
)

// Binary resolves a journey executable before Core setup.
func Binary(t *testing.T, name string) string {
	t.Helper()
	if name != "HEARTH_BLOOD_WHATSAPP" && name != "HEARTH_BLOOD_ACCUWEATHER" {
		t.Fatal("unsupported Blood binary variable")
	}
	path := os.Getenv(name)
	if path == "" && os.Getenv("HEARTH_BLOOD_REQUIRED") != "1" {
		t.Skipf("set %s to the adapter executable", name)
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("%s must be set to an absolute path", name)
	}
	return path
}

// Process owns one adapter until Stop or Wait returns.
type Process struct {
	cmd    *exec.Cmd
	done   chan struct{}
	output bytes.Buffer
	err    error
	redact []string
	joined sync.Once
}

// Start passes synthetic credentials only. Keep secrets out of YAML.
func Start(t *testing.T, binary string, provider *Provider, yaml string, env map[string]string) *Process {
	t.Helper()
	if !filepath.IsAbs(binary) {
		t.Fatal("expected absolute adapter path")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if provider.ProxyURL == "" || provider.CAFile == "" {
		t.Fatal("missing synthetic provider")
	}
	// The test context is canceled before cleanup; Stop owns graceful shutdown.
	cmd := exec.CommandContext(context.WithoutCancel(t.Context()), binary, "--config", path)
	cmd.Dir = dir
	cmd.Env = []string{"HTTPS_PROXY=" + provider.ProxyURL, "SSL_CERT_FILE=" + provider.CAFile}
	p := &Process{cmd: cmd, done: make(chan struct{})}
	for name, value := range env {
		switch name {
		case "OTEL_EXPORTER_OTLP_ENDPOINT":
			addr, err := netip.ParseAddrPort(strings.TrimPrefix(value, "http://"))
			if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 || value != "http://"+addr.String() {
				t.Fatal("expected loopback HTTP collector")
			}
		case "OTEL_METRIC_EXPORT_INTERVAL":
		case "WHATSAPP_AGENT_TOKEN", "HEARTH_ACCUWEATHER_API_KEY":
		default:
			t.Fatalf("unsupported adapter variable %q", name)
		}
		cmd.Env = append(cmd.Env, name+"="+value)
		if value != "" && !strings.HasPrefix(name, "OTEL_") {
			p.redact = append(p.redact, value)
		}
	}
	cmd.Stdout, cmd.Stderr = &p.output, &p.output
	cmd.WaitDelay = pipeTimeout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() { p.Stop(t) })
	return p
}

// Stop requests graceful termination and reports unsuccessful exit.
func (p *Process) Stop(t *testing.T) {
	t.Helper()
	p.joined.Do(func() {
		if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		p.join(t)
		if p.err != nil {
			t.Errorf("adapter exit: %v: %s", p.err, p.sanitized())
		}
	})
}

// Wait expects spontaneous exit, e.g. from invalid configuration.
func (p *Process) Wait(t *testing.T) (string, error) {
	t.Helper()
	p.joined.Do(func() { p.join(t) })
	return p.sanitized(), p.err
}

func (p *Process) join(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(exitTimeout):
		t.Error("adapter exit timeout")
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

func (p *Process) sanitized() string {
	text := p.output.String()
	for _, value := range p.redact {
		text = strings.ReplaceAll(text, value, "[redacted]")
	}
	return text
}
