package indexer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"icontext/internal/applog"
	"icontext/internal/config"
)

const (
	Idle           = "idle"
	Starting       = "starting"
	Indexing       = "indexing"
	Done           = "done"
	Failed         = "failed"
	Canceled       = "canceled"
	AlreadyIndexed = "already_indexed"
)

var ErrRunning = errors.New("\u6b64\u6587\u4ef6\u5939\u5df2\u5728\u961f\u5217\u4e2d\u6216\u6b63\u5728\u7d22\u5f15\u3002")

type Status struct {
	AutoRepair          bool       `json:"auto_repair"`
	AutoRepairEnabled   bool       `json:"auto_repair_enabled"`
	AutoRepairPaused    bool       `json:"auto_repair_paused"`
	AutoRepairRemaining int        `json:"auto_repair_remaining"`
	AutoRepairQueue     []string   `json:"auto_repair_queue"`
	State               string     `json:"state"`
	Path                string     `json:"path"`
	Percent             float64    `json:"percent"`
	Files               int64      `json:"files"`
	Chunks              int64      `json:"chunks"`
	Message             string     `json:"message"`
	StartedAt           *time.Time `json:"started_at"`
	FinishedAt          *time.Time `json:"finished_at"`
	Queue               []string   `json:"queue"`
	Recent              []Result   `json:"recent"`
	Details             []string   `json:"details"`
}

type Result struct {
	AutoRepair bool       `json:"auto_repair"`
	Path       string     `json:"path"`
	State      string     `json:"state"`
	Files      int64      `json:"files"`
	Chunks     int64      `json:"chunks"`
	Message    string     `json:"message"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Details    []string   `json:"details"`
}

type Readiness struct {
	Online bool
	Milvus bool
	Embed  bool
}

type Options struct {
	Settings              func() config.Client
	Ready                 func() Readiness
	Command               func(environment []string) *exec.Cmd
	SnapshotPath          string
	ProfilePath           string
	LookPath              func(string) (string, error)
	PollInterval          time.Duration
	Log                   func(string)
	KnownIndexed          func(context.Context, string) (int64, bool)
	StderrLogPath         string
	SaveIndexState        func(string, *config.IndexCompletion, bool) error
	SaveAutoRepairFailure func(config.AutoRepairFailure) error
	CleanupTimeout        time.Duration
	InterferenceTimeout   time.Duration
	Now                   func() time.Time
}

type Indexer struct {
	mu            sync.Mutex
	options       Options
	status        Status
	active        *job
	pending       []*job
	recent        []Result
	closed        bool
	updatePending bool
	events        *applog.Recorder
	historyMu     sync.Mutex
	history       map[string]indexHistory
	repair        autoRepairState
}

type job struct {
	ctx         context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	path        string
	force       bool
	autoRepair  bool
	mayWrite    bool
	startedAt   time.Time
	diagnostics *diagnostics
}

func New(options Options) *Indexer {
	if options.Settings == nil {
		options.Settings = config.DefaultClient
	}
	if options.Ready == nil {
		options.Ready = func() Readiness { return Readiness{} }
	}
	if options.Command == nil {
		options.Command = func(environment []string) *exec.Cmd {
			return mcpCommand(environment, options.Settings().Embedding.WithDefaults().MCPPackage)
		}
	}
	if options.ProfilePath == "" {
		options.ProfilePath, _ = os.UserHomeDir()
	}
	if options.SnapshotPath == "" && options.ProfilePath != "" {
		options.SnapshotPath = filepath.Join(options.ProfilePath, ".context", "mcp-codebase-snapshot.json")
	}
	if options.PollInterval <= 0 {
		options.PollInterval = 2 * time.Second
	}
	if options.CleanupTimeout <= 0 || options.CleanupTimeout > time.Minute {
		options.CleanupTimeout = time.Minute
	}
	if options.InterferenceTimeout <= 0 {
		options.InterferenceTimeout = 120 * time.Second
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Indexer{options: options, status: Status{State: Idle}, events: applog.NewRecorder(options.Log), history: make(map[string]indexHistory),
		repair: autoRepairState{enabled: options.Settings().AutoRepairEnabled, due: true}}
}

func mcpCommand(environment []string, packageName ...string) *exec.Cmd {
	name := packageName[0]
	command := exec.Command("cmd.exe", "/c", "npx", "-y", name)
	command.Env = append(os.Environ(), indexEnvironment(environment)...)
	return command
}

func indexEnvironment(environment []string) []string {
	return append(append([]string{}, environment...), "CLAUDE_CONTEXT_BACKGROUND_SYNC=false", "CLAUDE_CONTEXT_TRIGGER_WATCHER=false")
}

func checkReady(ready Readiness, embedding config.EmbeddingConfig) error {
	if !ready.Online {
		return errors.New("\u5ba2\u6237\u7aef\u672a\u8fde\u63a5\u670d\u52a1\u7aef\uff0c\u8fde\u63a5\u540e\u624d\u80fd\u6dfb\u52a0\u6216\u91cd\u5efa\u7d22\u5f15\u3002")
	}
	if !ready.Milvus || strings.TrimSpace(embedding.BaseURL) == "" && !ready.Embed {
		return errors.New("Milvus \u6216 Embedding \u672c\u5730\u7aef\u53e3\u672a\u5c31\u7eea\uff0c\u8bf7\u5728\u201c\u8fde\u63a5\u201d\u9875\u68c0\u67e5\u540e\u91cd\u8bd5\u3002")
	}
	return nil
}

func (indexer *Indexer) Cancel() {
	indexer.mu.Lock()
	run := indexer.active
	indexer.mu.Unlock()
	stopJob(run)
}

func (indexer *Indexer) Close() {
	indexer.mu.Lock()
	indexer.closed = true
	indexer.clearPending()
	run := indexer.active
	indexer.mu.Unlock()
	stopJob(run)
}

func stopJob(run *job) {
	if run != nil {
		run.cancel()
		<-run.done
	}
}

func (indexer *Indexer) Status() Status {
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	status := indexer.status
	status.Path = indexer.events.Redact(status.Path)
	status.Message = indexer.events.Redact(status.Message)
	status.Details = indexer.redactLines(status.Details)
	status.StartedAt, status.FinishedAt = cloneTime(status.StartedAt), cloneTime(status.FinishedAt)
	status.Queue = make([]string, 0, len(indexer.pending))
	status.AutoRepairQueue = []string{}
	status.AutoRepairEnabled, status.AutoRepairPaused = indexer.repair.enabled, indexer.repair.paused
	status.AutoRepairRemaining = 0
	if indexer.active != nil && indexer.active.autoRepair {
		status.AutoRepairRemaining++
	}
	for _, run := range indexer.pending {
		status.Queue = append(status.Queue, indexer.events.Redact(run.path))
		if run.autoRepair {
			status.AutoRepairQueue = append(status.AutoRepairQueue, indexer.events.Redact(run.path))
			status.AutoRepairRemaining++
		}
	}
	status.Recent = make([]Result, 0, len(indexer.recent))
	for _, result := range indexer.recent {
		result.Path, result.Message = indexer.events.Redact(result.Path), indexer.events.Redact(result.Message)
		result.StartedAt, result.FinishedAt = cloneTime(result.StartedAt), cloneTime(result.FinishedAt)
		result.Details = indexer.redactLines(result.Details)
		status.Recent = append(status.Recent, result)
	}
	return status
}

func (indexer *Indexer) redactLines(lines []string) []string {
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		result = append(result, indexer.events.Redact(line))
	}
	return result
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (indexer *Indexer) remember(settings config.Client) {
	indexer.events.Remember(settings.Milvus.Password, settings.Milvus.User+":"+settings.Milvus.Password,
		settings.ClientKeyPEM, settings.Relay.Token, settings.Relay.SecretKey)
	if settings.Embedding.APIKey != "" && settings.Embedding.APIKey != "local-tei" {
		indexer.events.Remember(settings.Embedding.APIKey)
	}
}

func (indexer *Indexer) finish(run *job, state, message string) {
	if run.autoRepair && state == Failed {
		if err := indexer.recordAutoRepairFailure(run.path, message); err != nil {
			indexer.events.Print("Auto repair cooldown could not be saved: " + err.Error())
			message += "\n\u65e0\u6cd5\u4fdd\u5b58\u81ea\u52a8\u4fee\u590d\u51b7\u5374\u8bb0\u5f55\u3002"
		}
	}
	now := indexer.options.Now()
	indexer.mu.Lock()
	indexer.status.State, indexer.status.Message = state, indexer.events.Redact(message)
	indexer.status.FinishedAt = &now
	if state == Failed || state == Canceled {
		indexer.status.Details = run.diagnostics.Lines()
	}
	if state == Done || state == AlreadyIndexed {
		indexer.status.Percent = 100
	}
	indexer.addRecent(Result{Path: run.path, AutoRepair: run.autoRepair, State: state, Files: indexer.status.Files, Chunks: indexer.status.Chunks, Message: indexer.status.Message, StartedAt: indexer.status.StartedAt, FinishedAt: &now, Details: indexer.status.Details})
	chunks := indexer.status.Chunks
	indexer.events.Print(fmt.Sprintf("Indexing end path=%q state=%s duration=%s chunks=%d message=%q", run.path, state, now.Sub(run.startedAt).Round(time.Millisecond), chunks, message))
	indexer.active = nil
	indexer.next()
	indexer.queueDrained()
	indexer.mu.Unlock()
	run.cancel()
	close(run.done)
}
