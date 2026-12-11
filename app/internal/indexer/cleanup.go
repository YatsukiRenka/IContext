package indexer

import (
	"context"
	"errors"
	"strings"
)

func (indexer *Indexer) startChild(environment []string, diagnostics *diagnostics) (*process, error) {
	command := indexer.options.Command(indexEnvironment(environment))
	if command != nil {
		command.Stderr = diagnostics
	}
	return startProcess(command)
}

func (indexer *Indexer) clearPartial(run *job, environment []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), indexer.options.CleanupTimeout)
	defer cancel()
	diagnostics := &diagnostics{path: indexer.options.StderrLogPath, events: indexer.events}
	defer diagnostics.Close()
	diagnostics.Header(run.path, "clear_index")
	child, err := indexer.startChild(environment, diagnostics)
	if err != nil {
		return errors.New("cannot start MCP for partial index cleanup")
	}
	stop := context.AfterFunc(ctx, child.Close)
	client := newRPC(child)
	defer func() { stop(); child.Close(); close(client.stop); <-client.done }()
	if err := client.initialize(ctx); err != nil {
		return err
	}
	arguments := map[string]string{"path": run.path}
	result, err := client.tool(ctx, "clear_index", arguments)
	if err != nil {
		return err
	}
	if cleanupNeedsReconcile(result) {
		// MCP does not count indexfailed entries as clearable. A status query
		// reconciles the surviving collection before retrying the same clear.
		if _, err := client.tool(ctx, "get_indexing_status", arguments); err != nil {
			return err
		}
		result, err = client.tool(ctx, "clear_index", arguments)
	}
	if err != nil {
		return err
	}
	if result.failed() || cleanupNeedsReconcile(result) {
		return errors.New(indexer.diagnostic("clear_index failed", result.text()))
	}
	return nil
}

func cleanupNeedsReconcile(result toolResult) bool {
	text := result.text()
	return strings.Contains(text, "No codebases are currently indexed or being indexed.") || strings.Contains(text, "is not indexed or being indexed.")
}
