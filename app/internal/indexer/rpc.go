package indexer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
)

const protocolVersion = "2025-06-18"

type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	err error
}

type rpcClient struct {
	writer   io.Writer
	writeMu  sync.Mutex
	messages chan rpcMessage
	stop     chan struct{}
	done     chan struct{}
	exited   <-chan struct{}
	nextID   int
}

func newRPC(child *process) *rpcClient {
	client := &rpcClient{writer: child.stdin, messages: make(chan rpcMessage, 16), stop: make(chan struct{}), done: make(chan struct{}), exited: child.exited}
	go client.read(child.stdout)
	return client
}

func (client *rpcClient) read(reader io.Reader) {
	defer close(client.done)
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		var message rpcMessage
		if json.Unmarshal(scanner.Bytes(), &message) != nil {
			client.deliver(rpcMessage{err: errors.New("MCP returned invalid JSON-RPC")})
			return
		}
		if len(message.ID) != 0 && message.Method == "" && !client.deliver(message) {
			return
		}
	}
	client.deliver(rpcMessage{err: errors.New("MCP process closed its output")})
}

func (client *rpcClient) deliver(message rpcMessage) bool {
	select {
	case client.messages <- message:
		return true
	case <-client.stop:
		return false
	}
}

func (client *rpcClient) write(message any) error {
	client.writeMu.Lock()
	defer client.writeMu.Unlock()
	return json.NewEncoder(client.writer).Encode(message)
}

func (client *rpcClient) call(ctx context.Context, method string, params any, result any) error {
	client.nextID++
	id := client.nextID
	if err := client.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return errors.New("MCP request could not be sent")
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-client.exited:
			return errors.New("MCP process exited before the request completed")
		case message := <-client.messages:
			if message.err != nil {
				return message.err
			}
			if string(message.ID) != strconv.Itoa(id) {
				continue
			}
			if message.Error != nil {
				return errors.New(message.Error.Message)
			}
			if json.Unmarshal(message.Result, result) != nil {
				return errors.New("MCP returned an invalid result")
			}
			return nil
		}
	}
}

func (client *rpcClient) initialize(ctx context.Context) error {
	var result struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	params := map[string]any{"protocolVersion": protocolVersion, "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "icontext-client", "version": "1.0"}}
	if err := client.call(ctx, "initialize", params, &result); err != nil {
		return err
	}
	if result.ProtocolVersion != protocolVersion {
		return errors.New("MCP protocol version is incompatible")
	}
	return client.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
}

type toolResult struct {
	IsError bool `json:"isError"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

func (client *rpcClient) tool(ctx context.Context, name string, arguments any) (toolResult, error) {
	var result toolResult
	err := client.call(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments}, &result)
	return result, err
}

func (result toolResult) text() string {
	var texts []string
	for _, content := range result.Content {
		if content.Type == "text" {
			texts = append(texts, content.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func (result toolResult) failed() bool {
	return result.IsError || strings.HasPrefix(strings.ToLower(strings.TrimSpace(result.text())), "error:")
}
