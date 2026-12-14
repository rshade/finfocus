package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	mcpPlaybookPrompt   = "implement-recommendations"
	mcpPlaybookURI      = "finfocus://skills/implement-recommendations"
	mcpEmbeddedPlaybook = "../../internal/cli/playbooks/implement-recommendations.md"
)

type mcpInitializeResult struct {
	Instructions string `json:"instructions"`
	Capabilities struct {
		Prompts   json.RawMessage `json:"prompts"`
		Resources json.RawMessage `json:"resources"`
	} `json:"capabilities"`
}

type mcpPromptList struct {
	Prompts []struct {
		Name      string `json:"name"`
		Title     string `json:"title"`
		Arguments []struct {
			Name     string `json:"name"`
			Required bool   `json:"required"`
		} `json:"arguments"`
	} `json:"prompts"`
}

type mcpPromptMessages struct {
	Messages []struct {
		Role    string `json:"role"`
		Content struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"messages"`
}

func staticMCPSchema(t *testing.T, env *mcpTestEnv) (json.RawMessage, json.RawMessage) {
	t.Helper()
	cmd := exec.Command(env.binary, "__schema", "--as=mcp")
	cmd.Env = env.environ()
	out, err := cmd.Output()
	require.NoError(t, err)
	var schema struct {
		Prompts   []map[string]json.RawMessage `json:"prompts"`
		Resources json.RawMessage              `json:"resources"`
	}
	require.NoError(t, json.Unmarshal(out, &schema))
	// __schema carries each prompt's template; prompts/list never does.
	for _, prompt := range schema.Prompts {
		require.Contains(t, prompt, "template")
		delete(prompt, "template")
	}
	prompts, err := json.Marshal(schema.Prompts)
	require.NoError(t, err)
	return prompts, schema.Resources
}

// TestMCPServer_ImplementRecommendationsForBothEntryPoints checks the prompt,
// the playbook resource, and the instructions on `mcp-server` and `--mcp`.
//
//nolint:tparallel // The subtests run in order: the parent compares both entry points' instructions after them.
func TestMCPServer_ImplementRecommendationsForBothEntryPoints(t *testing.T) {
	t.Parallel()

	env := newMCPTestEnv(t)
	playbook, err := os.ReadFile(mcpEmbeddedPlaybook)
	require.NoError(t, err)
	staticPrompts, staticResources := staticMCPSchema(t, env)

	var instructions []string
	for _, entry := range []string{"mcp-server", "--mcp"} { //nolint:paralleltest // Collects instructions compared after the loop.
		t.Run(entry, func(t *testing.T) {
			s := startMCPSession(t, env, entry)
			defer s.close()

			var init mcpInitializeResult
			require.NoError(t, json.Unmarshal(s.initResult, &init))
			assert.Contains(t, init.Instructions, mcpPlaybookPrompt)
			assert.Contains(t, init.Instructions, mcpPlaybookURI)
			assert.NotEmpty(t, init.Capabilities.Prompts, "prompts capability")
			assert.NotEmpty(t, init.Capabilities.Resources, "resources capability")
			instructions = append(instructions, init.Instructions)

			var prompts mcpPromptList
			rawPrompts := s.request("prompts/list", map[string]any{})
			require.NoError(t, json.Unmarshal(rawPrompts, &prompts))
			require.Len(t, prompts.Prompts, 1)
			assert.Equal(t, mcpPlaybookPrompt, prompts.Prompts[0].Name)
			var listed struct {
				Prompts json.RawMessage `json:"prompts"`
			}
			require.NoError(t, json.Unmarshal(rawPrompts, &listed))
			assert.JSONEq(t, string(staticPrompts), string(listed.Prompts), "prompts/list matches __schema --as=mcp")

			for name, args := range map[string]map[string]any{
				"no arguments": {},
				"all arguments": {
					"plan_path": "plan.json", "min_monthly_savings": "25", "action": "RIGHTSIZE,MODIFY", "limit": "3",
				},
			} {
				var got mcpPromptMessages
				require.NoError(t, json.Unmarshal(s.request("prompts/get", map[string]any{
					"name": mcpPlaybookPrompt, "arguments": args,
				}), &got), name)
				require.Len(t, got.Messages, 1, name)
				msg := got.Messages[0]
				assert.Equal(t, "user", msg.Role, name)
				assert.Contains(t, msg.Content.Text, mcpPlaybookURI, name)
				assert.NotContains(t, msg.Content.Text, "{{", name)
				for key, value := range args {
					assert.Contains(t, msg.Content.Text, key+": "+value.(string), name)
				}
			}

			_, rpcErr := s.exchange("prompts/get", map[string]any{
				"name": mcpPlaybookPrompt, "arguments": map[string]any{"region": "us-east-1"},
			})
			var invalid struct {
				Code int `json:"code"`
			}
			require.NoError(t, json.Unmarshal(rpcErr, &invalid), "an undeclared argument is an error")
			assert.Equal(t, -32602, invalid.Code, "invalid params")

			var resources struct {
				Resources json.RawMessage `json:"resources"`
			}
			require.NoError(t, json.Unmarshal(s.request("resources/list", map[string]any{}), &resources))
			assert.JSONEq(t, string(staticResources), string(resources.Resources))

			var read struct {
				Contents []struct {
					URI      string `json:"uri"`
					MIMEType string `json:"mimeType"`
					Text     string `json:"text"`
				} `json:"contents"`
			}
			require.NoError(
				t,
				json.Unmarshal(s.request("resources/read", map[string]any{"uri": mcpPlaybookURI}), &read),
			)
			require.Len(t, read.Contents, 1)
			assert.Equal(t, "text/markdown", read.Contents[0].MIMEType)
			assert.Equal(t, string(playbook), read.Contents[0].Text, "the playbook, byte for byte")
		})
	}
	require.Len(t, instructions, 2)
	assert.Equal(t, instructions[0], instructions[1], "every entry point sends the same instructions")
}

// TestMCPServer_ImplementRecommendationsOverHTTP checks the instructions and the
// prompt on the streamable HTTP transport.
func TestMCPServer_ImplementRecommendationsOverHTTP(t *testing.T) {
	t.Parallel()

	env := newMCPTestEnv(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := listener.Addr().String()
	require.NoError(t, listener.Close())

	ctx, cancel := context.WithTimeout(context.Background(), mcpSessionBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, env.binary, "mcp-server", "--transport=http", "--addr="+addr)
	cmd.Env = env.environ()
	cmd.Dir = env.workDir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	require.Eventually(t, func() bool {
		conn, dialErr := net.Dial("tcp", addr)
		if dialErr != nil {
			return false
		}
		_ = conn.Close()
		return true
	}, 30*time.Second, 50*time.Millisecond, "server listens; stderr:\n%s", &stderr)

	session := ""
	post := func(id int, method string, params map[string]any) json.RawMessage {
		t.Helper()
		msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id > 0 {
			msg["id"] = id
		}
		body, marshalErr := json.Marshal(msg)
		require.NoError(t, marshalErr)
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/", bytes.NewReader(body))
		require.NoError(t, reqErr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		resp, doErr := http.DefaultClient.Do(req)
		require.NoError(t, doErr)
		defer resp.Body.Close()
		if got := resp.Header.Get("Mcp-Session-Id"); got != "" {
			session = got
		}
		raw, readErr := io.ReadAll(resp.Body)
		require.NoError(t, readErr)
		if id == 0 {
			return nil
		}
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s: %s", method, raw)
		var out struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		require.NoError(t, json.Unmarshal(raw, &out), "%s: %s", method, raw)
		require.Empty(t, out.Error, method)
		return out.Result
	}

	var init mcpInitializeResult
	require.NoError(t, json.Unmarshal(post(1, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "finfocus-integration", "version": "1"},
	}), &init))
	assert.Contains(t, init.Instructions, mcpPlaybookURI)
	post(0, "notifications/initialized", map[string]any{})

	var prompts mcpPromptList
	require.NoError(t, json.Unmarshal(post(2, "prompts/list", map[string]any{}), &prompts))
	require.Len(t, prompts.Prompts, 1)
	assert.Equal(t, mcpPlaybookPrompt, prompts.Prompts[0].Name)
}
