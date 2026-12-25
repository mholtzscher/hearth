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
	switch name {
	case "HEARTH_BLOOD_WHATSAPP", "HEARTH_BLOOD_ACCUWEATHER", "HEARTH_BLOOD_ECOWITT", "HEARTH_BLOOD_DISCORD":
	default:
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
	output processOutput
	err    error
	redact []string
	joined sync.Once
}

// processOutput signals complete lines without exposing partial credentials.
type processOutput struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	notify chan struct{}
}

func (o *processOutput) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n, err := o.buf.Write(data)
	if bytes.IndexByte(data, '\n') >= 0 {
		select {
		case o.notify <- struct{}{}:
		default:
		}
	}
	return n, err
}

// WaitForOutput waits for a match in complete, redacted lines until exit or cancellation.
func (p *Process) WaitForOutput(ctx context.Context, match func(string) bool) bool {
	for {
		if match(p.completeLines()) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-p.done:
			return match(p.completeLines())
		case <-p.output.notify:
		}
	}
}

func (p *Process) completeLines() string {
	text := p.sanitized()
	return text[:strings.LastIndexByte(text, '\n')+1]
}

// Start passes synthetic credentials only. Keep secrets out of YAML.
func Start(t *testing.T, binary string, provider *Provider, yaml string, env map[string]string) *Process {
	t.Helper()
	return StartRedacted(t, binary, provider, yaml, env)
}

// StartRedacted also masks synthetic file secrets in output without exporting them to the child.
func StartRedacted(
	t *testing.T, binary string, provider *Provider, yaml string, env map[string]string, secrets ...string,
) *Process {
	t.Helper()
	if provider == nil || provider.ProxyURL == "" || provider.CAFile == "" {
		t.Fatal("missing synthetic provider")
	}
	environment := []string{"HTTPS_PROXY=" + provider.ProxyURL, "SSL_CERT_FILE=" + provider.CAFile}
	var redact []string
	for _, secret := range secrets {
		if secret != "" {
			redact = append(redact, secret)
		}
	}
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
		environment = append(environment, name+"="+value)
		if value != "" && !strings.HasPrefix(name, "OTEL_") {
			redact = append(redact, value)
		}
	}
	return startProcess(t, binary, yaml, environment, redact)
}

// StartBrokerOnly runs an adapter with file configuration and no inherited environment.
func StartBrokerOnly(t *testing.T, binary, yaml string) *Process {
	t.Helper()
	return startProcess(t, binary, yaml, []string{}, nil)
}

func startProcess(t *testing.T, binary, yaml string, environment, redact []string) *Process {
	t.Helper()
	if !filepath.IsAbs(binary) {
		t.Fatal("expected absolute adapter path")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	// The test context is canceled before cleanup; Stop owns graceful shutdown.
	cmd := exec.CommandContext(context.WithoutCancel(t.Context()), binary, "--config", path)
	cmd.Dir = dir
	cmd.Env = environment
	p := &Process{cmd: cmd, redact: redact, done: make(chan struct{})}
	p.output.notify = make(chan struct{}, 1)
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
			t.Errorf("adapter exit: %v", p.err)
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
	p.output.mu.Lock()
	text := p.output.buf.String()
	p.output.mu.Unlock()
	for _, value := range p.redact {
		text = strings.ReplaceAll(text, value, "[redacted]")
	}
	return text
}
