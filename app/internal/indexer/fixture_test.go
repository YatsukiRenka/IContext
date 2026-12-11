package indexer

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const helperFlag = "ICONTEXT_INDEXER_HELPER"

func TestMain(main *testing.M) {
	if os.Getenv(helperFlag) == "server" {
		os.Exit(serveFakeMCP())
	}
	if os.Getenv(helperFlag) == "descendant" {
		for {
			time.Sleep(time.Hour)
		}
	}
	if os.Getenv(helperFlag) == "owner" {
		os.Exit(runFakeOwner())
	}
	os.Exit(main.Run())
}

func fixtureCommand(environment []string, scenario, snapshot, path string) *exec.Cmd {
	executable, _ := os.Executable()
	command := exec.Command(executable)
	command.Env = append(os.Environ(), environment...)
	command.Env = append(command.Env, helperFlag+"=server", "ICONTEXT_INDEXER_SCENARIO="+scenario,
		"ICONTEXT_INDEXER_SNAPSHOT="+snapshot, "ICONTEXT_INDEXER_PATH="+path)
	hideTestCommand(command)
	return command
}

func serveFakeMCP() int {
	scenario := os.Getenv("ICONTEXT_INDEXER_SCENARIO")
	snapshot, path := os.Getenv("ICONTEXT_INDEXER_SNAPSHOT"), os.Getenv("ICONTEXT_INDEXER_PATH")
	pids := []int{os.Getpid()}
	if scenario == "tree" || scenario == "tree_failed" {
		command := fixtureCommand(nil, "", snapshot, path)
		command.Env = append(command.Env, helperFlag+"=descendant")
		if command.Start() != nil {
			return 90
		}
		pids = append(pids, command.Process.Pid)
	}
	data, _ := json.Marshal(pids)
	if os.WriteFile(snapshot+".pids", data, 0600) != nil {
		return 91
	}
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	initialized, notified := false, false
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string `json:"protocolVersion"`
				Name            string `json:"name"`
				Arguments       struct {
					Path  string `json:"path"`
					Force bool   `json:"force"`
				} `json:"arguments"`
			} `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			return 92
		}
		respond := func(result any) { encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}) }
		switch request.Method {
		case "initialize":
			if request.Params.ProtocolVersion != protocolVersion {
				return 93
			}
			initialized = true
			respond(map[string]any{"protocolVersion": protocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fake", "version": "1"}})
		case "notifications/initialized":
			notified = true
		case "tools/call":
			if !initialized || !notified || request.Params.Arguments.Path != path {
				return 94
			}
			if request.Params.Name == "clear_index" {
				os.WriteFile(snapshot+".clear-called", []byte(path), 0600)
				if scenario == "clear_failed" {
					respond(fakeTool("Error: clear failed "+os.Getenv("MILVUS_TOKEN"), true))
					continue
				}
				if scenario == "clear_hang" {
					continue
				}
				if scenario == "clear_reconcile" {
					if _, err := os.Stat(snapshot + ".status-called"); err != nil {
						respond(fakeTool("No codebases are currently indexed or being indexed.", false))
						continue
					}
				}
				os.Remove(snapshot)
				respond(fakeTool("Successfully cleared codebase '"+path+"'", false))
				continue
			}
			if request.Params.Name == "get_indexing_status" {
				os.WriteFile(snapshot+".status-called", []byte("yes"), 0600)
				respond(fakeTool("Error: indexing failed with "+os.Getenv("MILVUS_TOKEN"), false))
				continue
			}
			if request.Params.Name != "index_codebase" {
				return 95
			}
			if scenario == "stderr_failed" || scenario == "tree_failed" {
				for line := 1; line <= 45; line++ {
					fmt.Fprintf(os.Stderr, "stderr-%02d %s\n", line, os.Getenv("MILVUS_TOKEN"))
				}
				respond(fakeTool("Error: fixture failure "+os.Getenv("MILVUS_TOKEN"), true))
				continue
			}
			if scenario == "clear_failed" || scenario == "clear_hang" || scenario == "clear_reconcile" {
				writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexing", Files: 2, Chunks: 64, Updated: "partial"})
				respond(fakeTool("Error: fixture partial failure", true))
				continue
			}
			if scenario == "rpc_error" {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32603, "message": os.Getenv("MILVUS_TOKEN")}})
				continue
			}
			if scenario == "tool_error" || scenario == "error_text" {
				fmt.Fprintln(os.Stderr, os.Getenv("MILVUS_TOKEN"))
				respond(fakeTool("Error: cannot index using "+os.Getenv("MILVUS_TOKEN"), scenario == "tool_error"))
				continue
			}
			if scenario == "already" && !request.Params.Arguments.Force {
				writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexed", Files: 3, Chunks: 12, Updated: "old"})
				respond(fakeTool("Codebase '"+path+"' is already indexed. Use force=true to re-index.", true))
				continue
			}
			if scenario == "force" && !request.Params.Arguments.Force {
				respond(fakeTool("Error: fixture expected force=true", true))
				continue
			}
			encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/message", "params": map[string]any{"data": "ignore this notification"}})
			respond(fakeTool("Started background indexing", false))
			if scenario == "exit" {
				return 7
			}
			if scenario == "interrupted_exit" {
				writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexfailed", Percent: 55, ErrorMessage: "Indexing was interrupted (MCP server restarted)"})
				return 7
			}
			go fakeProgress(scenario, snapshot, path)
		default:
			return 96
		}
	}
	return 0
}

func fakeTool(text string, failed bool) any {
	return map[string]any{"isError": failed, "content": []map[string]string{{"type": "text", "text": text}}}
}

func fakeProgress(scenario, snapshot, path string) {
	if scenario == "interrupted_stall" {
		return
	}
	if scenario == "interrupted_stderr" {
		writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexfailed", Percent: 55, Updated: "external-restart", ErrorMessage: "Indexing was interrupted (MCP server restarted)"})
		for count := 1; count <= 8; count++ {
			fmt.Fprintf(os.Stderr, "[BACKGROUND-INDEX] Processed %d/9 files\n", count)
			time.Sleep(50 * time.Millisecond)
		}
		writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexed", Files: 9, Chunks: 24, Updated: "complete"})
		return
	}
	if scenario == "tree" || scenario == "hang" {
		writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexing", Percent: 20, Updated: "running"})
		return
	}
	if scenario == "malformed" {
		os.WriteFile(snapshot, []byte("{partial"), 0600)
	}
	if scenario == "v1" {
		os.WriteFile(snapshot, []byte("{\"indexedCodebases\":[\"old\"],\"codebases\":{},\"formatVersion\":\"v1\"}"), 0600)
	}
	if scenario == "snapshot_failed" {
		writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexfailed", Percent: 35, Updated: "failed"})
		return
	}
	if scenario == "force" || scenario == "missing" || scenario == "malformed" || scenario == "v1" {
		time.Sleep(180 * time.Millisecond)
	}
	for _, percent := range []float64{10, 45, 80} {
		writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexing", Percent: percent, Files: int64(percent / 10), Chunks: int64(percent / 2), Updated: fmt.Sprint(percent)})
		time.Sleep(80 * time.Millisecond)
	}
	writeFakeSnapshot(snapshot, path, snapshotEntry{Status: "indexed", Files: 9, Chunks: 24, Updated: "complete"})
}

func writeFakeSnapshot(snapshot, path string, entry snapshotEntry) {
	data, _ := json.Marshal(map[string]any{"formatVersion": "v2", "codebases": map[string]snapshotEntry{path: entry}})
	os.WriteFile(snapshot, data, 0600)
}

func fakePIDs(snapshot string) []int {
	data, _ := os.ReadFile(snapshot + ".pids")
	var pids []int
	json.Unmarshal(data, &pids)
	return pids
}

func runFakeOwner() int {
	path, snapshot := os.Getenv("ICONTEXT_INDEXER_PATH"), os.Getenv("ICONTEXT_INDEXER_SNAPSHOT")
	indexer := New(Options{
		Ready:        func() Readiness { return Readiness{true, true, true} },
		SnapshotPath: snapshot, ProfilePath: filepath.Dir(path),
		LookPath:     func(name string) (string, error) { return name, nil },
		Command:      func(environment []string) *exec.Cmd { return fixtureCommand(environment, "tree", snapshot, path) },
		PollInterval: 10 * time.Millisecond,
	})
	if indexer.Start(context.Background(), []string{path}, false) != nil {
		return 97
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if len(fakePIDs(snapshot)) == 2 && strings.Contains(indexer.Status().State, "indexing") {
			return 0
		}
		time.Sleep(5 * time.Millisecond)
	}
	return 98
}
