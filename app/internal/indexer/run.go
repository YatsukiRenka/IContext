package indexer

import (
	"context"
	"fmt"
	"strings"
	"time"

	"icontext/internal/config"
	"icontext/internal/folders"
	"icontext/internal/mcpreg"
)

func (indexer *Indexer) run(run *job) {
	run.diagnostics = &diagnostics{path: indexer.options.StderrLogPath, events: indexer.events, now: indexer.options.Now}
	settings := indexer.options.Settings()
	indexer.remember(settings)
	run.diagnostics.Header(run.path, "index")
	indexer.events.Print(fmt.Sprintf("Indexing start path=%q state=%s duration=0s chunks=0", run.path, Starting))
	run.force = run.force || indexer.forcePaths([]string{run.path}, settings)[folders.Key(run.path)]
	environment, err := mcpreg.Environment(settings)
	if err != nil {
		run.diagnostics.Close()
		indexer.finish(run, Failed, "\u8bf7\u5148\u542f\u7528\u6709\u6548\u7684 Milvus \u548c Embedding \u672c\u5730\u7aef\u53e3\u3002")
		return
	}
	state, message := indexer.execute(run, environment)
	run.diagnostics.Close()
	message = indexer.finalize(run, state, message, environment)
	indexer.finish(run, state, message)
}

func (indexer *Indexer) finalize(run *job, state, message string, environment []string) string {
	if state == Done {
		indexer.mu.Lock()
		completion := config.IndexCompletion{Path: run.path, Files: indexer.status.Files, Chunks: indexer.status.Chunks, FinishedAt: indexer.options.Now()}
		indexer.mu.Unlock()
		if err := indexer.record(run.path, &completion, false); err != nil {
			indexer.events.Print("Index completion could not be saved: " + err.Error())
			return message + "\n" + "\u65e0\u6cd5\u4fdd\u5b58\u672c\u673a\u5b8c\u6210\u8bb0\u5f55\u3002"
		}
		return message
	}
	if !run.mayWrite || state != Failed && state != Canceled {
		return message
	}
	err := indexer.clearPartial(run, environment)
	if saveErr := indexer.record(run.path, nil, err != nil); saveErr != nil {
		indexer.events.Print("Index state could not be saved: " + saveErr.Error())
		message += "\n" + "\u65e0\u6cd5\u4fdd\u5b58\u672a\u5b8c\u6210\u8bb0\u5f55\uff0c\u8bf7\u52a1\u5fc5\u5f3a\u5236\u91cd\u5efa\u6b64\u7d22\u5f15\u3002"
	}
	if err != nil {
		indexer.events.Print(fmt.Sprintf("Partial index cleanup failed path=%q: %s", run.path, err))
		return message + "\n" + "\u90e8\u5206\u7d22\u5f15\u6e05\u7406\u5931\u8d25\uff0c\u5df2\u6807\u8bb0\u4e3a\u672a\u5b8c\u6210\uff1b\u4e0b\u6b21\u5c06\u5f3a\u5236\u91cd\u5efa\u3002"
	}
	return message + "\n" + "\u5df2\u6e05\u7406\u90e8\u5206\u7d22\u5f15\uff0c\u53ef\u91cd\u65b0\u6dfb\u52a0\u6b64\u6587\u4ef6\u5939\u3002"
}

func (indexer *Indexer) execute(run *job, environment []string) (string, string) {
	if run.ctx.Err() != nil {
		return canceledResult()
	}
	if err := checkReady(indexer.options.Ready(), indexer.options.Settings().Embedding); err != nil {
		return Failed, err.Error()
	}
	if !run.force {
		if entry, found := indexer.alreadyIndexed(run.ctx, run.path); found {
			indexer.progress(entry)
			return AlreadyIndexed, "\u6b64\u4ee3\u7801\u5e93\u5df2\u5efa\u7acb\u7d22\u5f15\uff0c\u5df2\u8df3\u8fc7\u5e76\u7ee7\u7eed\u961f\u5217\u3002"
		}
		if run.ctx.Err() != nil {
			return canceledResult()
		}
	}
	child, err := indexer.startChild(environment, run.diagnostics)
	if err != nil {
		return Failed, "\u65e0\u6cd5\u542f\u52a8\u7d22\u5f15\u670d\u52a1\uff0c\u8bf7\u68c0\u67e5 Node.js\u3001npx \u548c\u8f6f\u4ef6\u5305\u662f\u5426\u53ef\u7528\u3002"
	}
	stop := context.AfterFunc(run.ctx, child.Close)
	client := newRPC(child)
	defer func() {
		stop()
		child.Close()
		close(client.stop)
		<-client.done
	}()
	ctx, cancel := context.WithTimeout(run.ctx, 2*time.Minute)
	defer cancel()
	if err := client.initialize(ctx); err != nil {
		return indexer.callFailure(run, "\u7d22\u5f15\u670d\u52a1\u521d\u59cb\u5316\u5931\u8d25\u3002", err)
	}
	baseline := readSnapshot(indexer.options.SnapshotPath)[run.path]
	// Once sent, the call can write before its response or first snapshot arrives.
	run.mayWrite = true
	result, err := client.tool(ctx, "index_codebase", map[string]any{"path": run.path, "force": run.force})
	if err != nil {
		return indexer.callFailure(run, "\u542f\u52a8\u7d22\u5f15\u5931\u8d25\u3002", err)
	}
	if !run.force && strings.TrimSpace(result.text()) == "Codebase '"+run.path+"' is already indexed. Use force=true to re-index." {
		run.mayWrite = false
		indexer.progress(readSnapshot(indexer.options.SnapshotPath)[run.path])
		return AlreadyIndexed, "\u6b64\u4ee3\u7801\u5e93\u5df2\u5efa\u7acb\u7d22\u5f15\u3002\u5982\u9700\u91cd\u65b0\u6784\u5efa\uff0c\u8bf7\u542f\u7528\u201c\u5f3a\u5236\u91cd\u5efa\u201d\u3002"
	}
	if result.failed() {
		return Failed, indexer.diagnostic("\u542f\u52a8\u7d22\u5f15\u5931\u8d25\u3002", result.text())
	}
	indexer.mu.Lock()
	indexer.status.State, indexer.status.Message = Indexing, "\u6b63\u5728\u5904\u7406\u672c\u5730\u6587\u4ef6\u5e76\u751f\u6210\u8bed\u4e49\u7d22\u5f15\u2026"
	indexer.mu.Unlock()
	return indexer.poll(run, child, client, baseline)
}

func (indexer *Indexer) poll(run *job, child *process, client *rpcClient, baseline snapshotEntry) (string, string) {
	ticker := time.NewTicker(indexer.options.PollInterval)
	defer ticker.Stop()
	fresh := false
	progress := snapshotProgress{last: baseline}
	for {
		if run.ctx.Err() != nil {
			return canceledResult()
		}
		entry, found := readSnapshot(indexer.options.SnapshotPath)[run.path]
		fresh = fresh || found && entry != baseline
		if found && (fresh || interruptedSnapshot(entry)) {
			progress.observe(entry, indexer.options.Now())
			indexer.progress(entry)
			if state, message := indexer.pollSnapshot(run, child, client, entry, &progress); state != "" {
				return state, message
			}
		}
		select {
		case <-run.ctx.Done():
			return canceledResult()
		case <-child.exited:
			// The final snapshot may have been flushed immediately before exit.
			entry = readSnapshot(indexer.options.SnapshotPath)[run.path]
			if entry.Status == "indexed" && (fresh || entry != baseline) {
				indexer.progress(entry)
				return doneResult()
			}
			return Failed, "\u7d22\u5f15\u670d\u52a1\u5728\u5b8c\u6210\u524d\u9000\u51fa\uff0c\u8bf7\u91cd\u8bd5\u3002"
		case <-ticker.C:
		}
	}
}

func (indexer *Indexer) pollSnapshot(run *job, child *process, client *rpcClient, entry snapshotEntry, progress *snapshotProgress) (string, string) {
	if !interruptedSnapshot(entry) {
		return indexer.terminalSnapshot(run, client, entry)
	}
	select {
	case <-child.exited:
		return Failed, "\u7d22\u5f15\u670d\u52a1\u5728\u5b8c\u6210\u524d\u9000\u51fa\uff0c\u8bf7\u91cd\u8bd5\u3002"
	default:
	}
	lastProgress := progress.lastProgress
	if stderr := run.diagnostics.ProgressAt(); stderr.After(lastProgress) {
		lastProgress = stderr
	}
	if indexer.options.Now().Sub(lastProgress) >= indexer.options.InterferenceTimeout {
		return Failed, "\u5176\u4ed6 claude-context \u8fdb\u7a0b\u5e72\u6270\u4e86\u7d22\u5f15\u72b6\u6001\uff0c\u8fde\u7eed 120 \u79d2\u672a\u6536\u5230\u8fdb\u5ea6\u3002\u8bf7\u5173\u95ed\u5176\u4ed6 Claude Code \u6216 MCP \u68c0\u6d4b\u540e\u91cd\u8bd5\u3002"
	}
	return "", ""
}

func (indexer *Indexer) terminalSnapshot(run *job, client *rpcClient, entry snapshotEntry) (string, string) {
	switch entry.Status {
	case "indexed":
		return doneResult()
	case "indexfailed":
		if entry.ErrorMessage != "" {
			return Failed, indexer.diagnostic("\u7d22\u5f15\u5931\u8d25\u3002", entry.ErrorMessage)
		}
		ctx, cancel := context.WithTimeout(run.ctx, 10*time.Second)
		defer cancel()
		result, err := client.tool(ctx, "get_indexing_status", map[string]string{"path": run.path})
		if run.ctx.Err() != nil {
			return canceledResult()
		}
		if err == nil {
			return Failed, indexer.diagnostic("\u7d22\u5f15\u5931\u8d25\u3002", result.text())
		}
		return Failed, "\u7d22\u5f15\u5931\u8d25\uff0c\u8bf7\u68c0\u67e5\u8fde\u63a5\u540e\u91cd\u8bd5\u3002"
	}
	return "", ""
}

func (indexer *Indexer) callFailure(run *job, prefix string, err error) (string, string) {
	if run.ctx.Err() != nil {
		return canceledResult()
	}
	return Failed, indexer.diagnostic(prefix, err.Error())
}

func (indexer *Indexer) diagnostic(prefix, text string) string {
	text = indexer.events.Redact(strings.TrimSpace(text))
	characters := []rune(text)
	if len(characters) > 2000 {
		text = string(characters[:2000]) + "..."
	}
	if text == "" {
		return prefix
	}
	return prefix + "\n" + text
}

func canceledResult() (string, string) {
	return Canceled, "\u5df2\u53d6\u6d88\u7d22\u5f15\u3002"
}

func doneResult() (string, string) {
	return Done, "\u7d22\u5f15\u5b8c\u6210\uff0c\u53ef\u5728 Claude Code \u4e2d\u4f7f\u7528\u8bed\u4e49\u641c\u7d22\u3002"
}
