package sources

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"sync"
	"time"

	"github.com/thezzisu/msu2driver/internal/config"
)

// ContextInfo carries generic runtime presentation metadata delivered to sources
// via env vars on start and via stdin NDJSON {"type":"context",...} on live changes.
type ContextInfo struct {
	Theme     string `json:"theme,omitempty"`
	Scheme    string `json:"scheme,omitempty"` // dark | light
	View      string `json:"view,omitempty"`
	Character string `json:"character,omitempty"`
}

type contextMessage struct {
	Type string `json:"type"`
	ContextInfo
}

type entry struct {
	name     string
	priority int
	ttl      time.Duration
	data     map[string]any
	updated  time.Time
}

// Manager supervises external stream (NDJSON) and poll (JSON) command data sources.
type Manager struct {
	mu      sync.RWMutex
	entries map[string]entry
	ctxInfo ContextInfo
	pipes   map[string]io.WriteCloser
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	onLog   func(format string, args ...any)
}

// New creates a Manager. onLog may be nil.
func New(onLog func(format string, args ...any)) *Manager {
	if onLog == nil {
		onLog = func(string, ...any) {}
	}
	return &Manager{
		entries: map[string]entry{},
		pipes:   map[string]io.WriteCloser{},
		onLog:   onLog,
	}
}

// Start launches all enabled sources in the background until Stop is called.
func (m *Manager) Start(parent context.Context, cfgSources map[string]config.Source) {
	m.StartWithContext(parent, cfgSources, ContextInfo{})
}

// StartWithContext launches all enabled sources with initial generic runtime context metadata.
func (m *Manager) StartWithContext(parent context.Context, cfgSources map[string]config.Source, info ContextInfo) {
	m.mu.Lock()
	m.ctxInfo = info
	m.mu.Unlock()

	ctx, cancel := context.WithCancel(parent)
	m.cancel = cancel
	for name, s := range cfgSources {
		if !s.IsEnabled() || len(s.Command) == 0 {
			continue
		}
		var ttl time.Duration
		if s.TTL != "" {
			ttl, _ = time.ParseDuration(s.TTL)
		}
		m.mu.Lock()
		m.entries[name] = entry{
			name:     name,
			priority: s.EffectivePriority(),
			ttl:      ttl,
		}
		m.mu.Unlock()

		src := s
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			if src.Mode == "stream" {
				m.runStream(ctx, src, ttl)
			} else {
				m.runPoll(ctx, src, ttl)
			}
		}()
	}
}

// UpdateContext broadcasts a new context message to all running stream sources when it changes.
func (m *Manager) UpdateContext(info ContextInfo) {
	m.mu.Lock()
	if m.ctxInfo == info {
		m.mu.Unlock()
		return
	}
	m.ctxInfo = info
	targets := make([]io.WriteCloser, 0, len(m.pipes))
	for _, w := range m.pipes {
		targets = append(targets, w)
	}
	m.mu.Unlock()

	line, err := json.Marshal(contextMessage{Type: "context", ContextInfo: info})
	if err != nil {
		return
	}
	line = append(line, '\n')
	for _, w := range targets {
		_, _ = w.Write(line)
	}
}

// Stop signals all child sources to exit gracefully (closing stdin first) and waits for cleanup.
func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
	m.wg.Wait()
}

// MergeInto merges all non-expired source payloads into dst from lowest priority to highest.
func (m *Manager) MergeInto(now time.Time, dst map[string]any) {
	m.mu.RLock()
	active := make([]entry, 0, len(m.entries))
	for _, e := range m.entries {
		if len(e.data) == 0 {
			continue
		}
		if e.ttl > 0 && now.Sub(e.updated) > e.ttl {
			continue
		}
		active = append(active, e)
	}
	m.mu.RUnlock()

	sort.Slice(active, func(i, j int) bool {
		if active[i].priority != active[j].priority {
			return active[i].priority < active[j].priority
		}
		return active[i].name < active[j].name
	})
	for _, e := range active {
		for k, v := range e.data {
			dst[k] = v
		}
	}
}

func (m *Manager) setData(name string, pri int, ttl time.Duration, data map[string]any) {
	m.mu.Lock()
	m.entries[name] = entry{
		name:     name,
		priority: pri,
		ttl:      ttl,
		data:     data,
		updated:  time.Now(),
	}
	m.mu.Unlock()
}

func (m *Manager) currentContext() ContextInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.ctxInfo
}

func (m *Manager) buildEnv(src config.Source) []string {
	info := m.currentContext()
	env := os.Environ()
	if info.Theme != "" {
		env = append(env, "MSU2_THEME="+info.Theme)
	}
	if info.Scheme != "" {
		env = append(env, "MSU2_COLOR_SCHEME="+info.Scheme)
	}
	if info.View != "" {
		env = append(env, "MSU2_VIEW="+info.View)
	}
	if info.Character != "" {
		env = append(env, "MSU2_CHARACTER="+info.Character)
	}
	for k, v := range src.Env {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}
	return env
}

func (m *Manager) buildCmd(src config.Source) *exec.Cmd {
	cmd := exec.Command(src.Command[0], src.Command[1:]...)
	if src.Cwd != "" {
		cmd.Dir = src.Cwd
	}
	cmd.Env = m.buildEnv(src)
	return cmd
}

func (m *Manager) runStream(ctx context.Context, src config.Source, ttl time.Duration) {
	backoff := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := m.runOneStream(ctx, src, ttl)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > 15*time.Second {
			backoff = time.Second
		}
		// Give parent context a short grace window so console Ctrl+C doesn't log a spurious restart.
		select {
		case <-ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
		if err != nil {
			m.onLog("source %s stream error: %v; restarting in %s", src.Name, err, backoff)
		} else {
			m.onLog("source %s stream exited; restarting in %s", src.Name, backoff)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
			if backoff > 15*time.Second {
				backoff = 15 * time.Second
			}
		}
	}
}

func (m *Manager) runOneStream(ctx context.Context, src config.Source, ttl time.Duration) error {
	cmd := m.buildCmd(src)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &limitedWriter{buf: &stderrBuf, max: 1024}
	if err := cmd.Start(); err != nil {
		return err
	}

	m.mu.Lock()
	m.pipes[src.Name] = stdin
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.pipes, src.Name)
		m.mu.Unlock()
	}()

	done := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 16*1024), 512*1024)
		for sc.Scan() {
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 {
				continue
			}
			var payload map[string]any
			if err := json.Unmarshal(line, &payload); err != nil {
				m.onLog("source %s invalid NDJSON line: %v", src.Name, err)
				continue
			}
			m.setData(src.Name, src.EffectivePriority(), ttl, payload)
		}
		done <- cmd.Wait()
	}()

	select {
	case err := <-done:
		if err != nil && stderrBuf.Len() > 0 {
			return fmt.Errorf("%w (%s)", err, bytes.TrimSpace(stderrBuf.Bytes()))
		}
		return err
	case <-ctx.Done():
		// Graceful cross-platform shutdown: close stdin to signal EOF first.
		_ = stdin.Close()
		select {
		case <-done:
			return nil
		case <-time.After(600 * time.Millisecond):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			<-done
			return nil
		}
	}
}

func (m *Manager) runPoll(ctx context.Context, src config.Source, ttl time.Duration) {
	interval := 5 * time.Second
	if src.Interval != "" {
		if d, err := time.ParseDuration(src.Interval); err == nil && d > 0 {
			interval = d
		}
	}
	timeout := 10 * time.Second
	if src.Timeout != "" {
		if d, err := time.ParseDuration(src.Timeout); err == nil && d > 0 {
			timeout = d
		}
	}

	pollOnce := func() {
		pctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(pctx, src.Command[0], src.Command[1:]...)
		if src.Cwd != "" {
			cmd.Dir = src.Cwd
		}
		cmd.Env = m.buildEnv(src)
		out, err := cmd.Output()
		if err != nil {
			if ctx.Err() == nil {
				m.onLog("source %s poll error: %v", src.Name, err)
			}
			return
		}
		var payload map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(out), &payload); err != nil {
			m.onLog("source %s invalid JSON output: %v", src.Name, err)
			return
		}
		m.setData(src.Name, src.EffectivePriority(), ttl, payload)
	}

	pollOnce()
	tk := time.NewTicker(interval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			pollOnce()
		}
	}
}

type limitedWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	orig := len(p)
	if w.buf.Len() < w.max {
		rem := w.max - w.buf.Len()
		if len(p) > rem {
			p = p[:rem]
		}
		_, _ = w.buf.Write(p)
	}
	return orig, nil
}

var _ io.Writer = (*limitedWriter)(nil)
