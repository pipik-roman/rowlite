package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pipik-roman/rowlite/internal/core"
)

func TestParseIndexArg(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected string
	}{
		{
			name:     "nil input",
			input:    nil,
			expected: "",
		},
		{
			name:     "string input",
			input:    "2..10",
			expected: "2..10",
		},
		{
			name:     "int input",
			input:    5,
			expected: "5",
		},
		{
			name:     "float64 input (json unmarshaling default for number)",
			input:    float64(3),
			expected: "3",
		},
		{
			name:     "slice of any",
			input:    []any{0, 2, 4},
			expected: "0,2,4",
		},
		{
			name:     "slice of int",
			input:    []int{1, 3, 5},
			expected: "1,3,5",
		},
		{
			name:     "slice of string",
			input:    []string{"0", "2", "4"},
			expected: "0,2,4",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseIndexArg(tt.input)
			if got != tt.expected {
				t.Errorf("parseIndexArg(%v) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestMCPConfigCache_WithETag(t *testing.T) {
	cache := NewTableConfigCache()
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "mcp_cache_test.md")
	content := "| id | title |\n| --- | --- |\n| 1 | Test |\n"
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	ctx := context.Background()

	// 1. Initial parse and cache
	cfg1, rows1, err := cache.GetOrParse(ctx, filePath, core.ContentModeAll)
	if err != nil {
		t.Fatalf("GetOrParse failed: %v", err)
	}
	if cfg1.ETag == "" {
		t.Errorf("expected non-empty ETag in TableConfig")
	}
	if len(rows1) != 1 {
		t.Errorf("expected 1 row, got %d", len(rows1))
	}

	// 2. Cache hit returns same ETag
	cfg2, _, err := cache.GetOrParse(ctx, filePath, core.ContentModeNone)
	if err != nil {
		t.Fatalf("GetOrParse cache hit failed: %v", err)
	}
	if cfg2.ETag != cfg1.ETag {
		t.Errorf("expected cached ETag %q, got %q", cfg1.ETag, cfg2.ETag)
	}

	// 3. Invalidate cache
	cache.Invalidate(filePath)
	if _, ok := cache.items[filePath]; ok {
		t.Errorf("expected item to be deleted from cache after Invalidate")
	}
}

func TestMCPCoerceRow(t *testing.T) {
	raw := map[string]any{
		"impressions": float64(103),
		"reactions":   4,
		"active":      true,
		"note":        nil,
	}
	coerced, err := core.CoerceRow(raw)
	if err != nil {
		t.Fatalf("CoerceRow failed: %v", err)
	}
	expected := map[string]string{
		"impressions": "103",
		"reactions":   "4",
		"active":      "true",
		"note":        "",
	}
	for k, want := range expected {
		if got := coerced[k]; got != want {
			t.Errorf("key %q: got %q, want %q", k, got, want)
		}
	}
}

func connectTestMCPClient(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()

	server := NewMcpServer()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "rowlite-test-client",
		Version: "1.0.0",
	}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server.Connect failed: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client.Connect failed: %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })

	return clientSession
}

func callMCPToolRaw(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, rawArgs string) (*mcp.CallToolResult, error) {
	t.Helper()
	return session.CallTool(ctx, &mcp.CallToolParams{
		Name:      name,
		Arguments: json.RawMessage(rawArgs),
	})
}

func mcpResultText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func TestMCPAppend_JSONPrimitivesAndPrecision(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "mcp_append_primitives.md")
	initial := "| id | impressions | rate | active | note |\n| --- | --- | --- | --- | --- |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	fileJSON, err := json.Marshal(filePath)
	if err != nil {
		t.Fatalf("json.Marshal(filePath) failed: %v", err)
	}

	// 1. Positive control: mixed primitives (int, float, bool, null)
	args1 := fmt.Sprintf(`{"file":%s,"row":{"id":1,"impressions":103,"rate":4.5,"active":true,"note":null}}`, fileJSON)
	res1, err := callMCPToolRaw(t, ctx, session, "rowlite_append", args1)
	if err != nil {
		t.Fatalf("rowlite_append mixed primitives transport error: %v", err)
	}
	if res1.IsError {
		t.Fatalf("rowlite_append mixed primitives returned tool error: %s", mcpResultText(res1))
	}

	// 2. Positive control: 64-bit integer (> 2^53 - 1) and large float without scientific notation
	args2 := fmt.Sprintf(`{"file":%s,"row":{"id":9007199254740993,"impressions":1000000.0,"rate":0,"active":false,"note":"big"}}`, fileJSON)
	res2, err := callMCPToolRaw(t, ctx, session, "rowlite_append", args2)
	if err != nil {
		t.Fatalf("rowlite_append large int transport error: %v", err)
	}
	if res2.IsError {
		t.Fatalf("rowlite_append large int returned tool error: %s", mcpResultText(res2))
	}

	dataAfterValid, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	content := string(dataAfterValid)
	if strings.Contains(content, "<nil>") {
		t.Errorf("table contains corrupted '<nil>' cell:\n%s", content)
	}
	if !strings.Contains(content, "| 1 | 103 | 4.5 | true |  |") {
		t.Errorf("expected coerced mixed-primitive row '| 1 | 103 | 4.5 | true |  |', got:\n%s", content)
	}
	if !strings.Contains(content, "| 9007199254740993 | 1000000 | 0 | false | big |") {
		t.Errorf("expected exact 64-bit integer row '| 9007199254740993 | 1000000 | 0 | false | big |', got:\n%s", content)
	}

	// 3. Negative controls: nested object and nested array rejected without mutating disk
	negativeCases := []struct {
		name    string
		rawArgs string
	}{
		{
			name:    "nested object",
			rawArgs: fmt.Sprintf(`{"file":%s,"row":{"id":2,"note":{"nested":true}}}`, fileJSON),
		},
		{
			name:    "nested array",
			rawArgs: fmt.Sprintf(`{"file":%s,"row":{"id":3,"note":[1,2]}}`, fileJSON),
		},
	}

	for _, tc := range negativeCases {
		t.Run(tc.name, func(t *testing.T) {
			res, callErr := callMCPToolRaw(t, ctx, session, "rowlite_append", tc.rawArgs)
			if callErr == nil && (res == nil || !res.IsError) {
				t.Fatalf("expected error for %s, got success: %s", tc.name, mcpResultText(res))
			}
			errText := mcpResultText(res)
			if callErr != nil {
				errText = callErr.Error()
			}
			if !strings.Contains(errText, "note") || !strings.Contains(errText, "nested") {
				t.Errorf("expected error mentioning column 'note' and 'nested', got: %q", errText)
			}
			afterNeg, readErr := os.ReadFile(filePath)
			if readErr != nil {
				t.Fatalf("ReadFile failed: %v", readErr)
			}
			if !bytes.Equal(afterNeg, dataAfterValid) {
				t.Errorf("table file was mutated on rejected %s payload", tc.name)
			}
		})
	}
}

func TestMCPUpdate_JSONPrimitivesAndPrecision(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "mcp_update_primitives.md")
	initial := "| id | impressions | rate | active | note |\n| --- | --- | --- | --- | --- |\n| 1 | 100 | 1.5 | true | initial |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	fileJSON, err := json.Marshal(filePath)
	if err != nil {
		t.Fatalf("json.Marshal(filePath) failed: %v", err)
	}

	// 1. Positive control: mixed primitives + null clearing
	args1 := fmt.Sprintf(`{"file":%s,"where":["id == 1"],"set":{"impressions":500,"rate":2.25,"active":false,"note":null}}`, fileJSON)
	res1, err := callMCPToolRaw(t, ctx, session, "rowlite_update", args1)
	if err != nil {
		t.Fatalf("rowlite_update mixed primitives transport error: %v", err)
	}
	if res1.IsError {
		t.Fatalf("rowlite_update mixed primitives returned tool error: %s", mcpResultText(res1))
	}

	data1, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if strings.Contains(string(data1), "<nil>") {
		t.Errorf("table contains corrupted '<nil>' cell after update:\n%s", string(data1))
	}
	if !strings.Contains(string(data1), "| 1 | 500 | 2.25 | false |  |") {
		t.Errorf("expected updated row '| 1 | 500 | 2.25 | false |  |', got:\n%s", string(data1))
	}

	// 2. Positive control: 64-bit integer (> 2^53 - 1) and large float without scientific notation
	args2 := fmt.Sprintf(`{"file":%s,"where":["id == 1"],"set":{"impressions":9007199254740993,"rate":1000000.0,"active":true}}`, fileJSON)
	res2, err := callMCPToolRaw(t, ctx, session, "rowlite_update", args2)
	if err != nil {
		t.Fatalf("rowlite_update large int transport error: %v", err)
	}
	if res2.IsError {
		t.Fatalf("rowlite_update large int returned tool error: %s", mcpResultText(res2))
	}

	dataAfterValid, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if !strings.Contains(string(dataAfterValid), "| 1 | 9007199254740993 | 1000000 | true |  |") {
		t.Errorf("expected exact 64-bit integer updated row '| 1 | 9007199254740993 | 1000000 | true |  |', got:\n%s", string(dataAfterValid))
	}

	// 3. Negative controls: nested object and nested array rejected without mutating disk
	negativeCases := []struct {
		name    string
		rawArgs string
	}{
		{
			name:    "nested object",
			rawArgs: fmt.Sprintf(`{"file":%s,"where":["id == 1"],"set":{"note":{"bad":1}}}`, fileJSON),
		},
		{
			name:    "nested array",
			rawArgs: fmt.Sprintf(`{"file":%s,"where":["id == 1"],"set":{"note":["a","b"]}}`, fileJSON),
		},
	}

	for _, tc := range negativeCases {
		t.Run(tc.name, func(t *testing.T) {
			res, callErr := callMCPToolRaw(t, ctx, session, "rowlite_update", tc.rawArgs)
			if callErr == nil && (res == nil || !res.IsError) {
				t.Fatalf("expected error for %s, got success: %s", tc.name, mcpResultText(res))
			}
			errText := mcpResultText(res)
			if callErr != nil {
				errText = callErr.Error()
			}
			if !strings.Contains(errText, "note") || !strings.Contains(errText, "nested") {
				t.Errorf("expected error mentioning column 'note' and 'nested', got: %q", errText)
			}
			afterNeg, readErr := os.ReadFile(filePath)
			if readErr != nil {
				t.Fatalf("ReadFile failed: %v", readErr)
			}
			if !bytes.Equal(afterNeg, dataAfterValid) {
				t.Errorf("table file was mutated on rejected %s payload", tc.name)
			}
		})
	}
}

func TestNewMcpServer_Instructions(t *testing.T) {
	ctx := context.Background()
	server := NewMcpServer()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "test-instructions-client",
		Version: "1.0.0",
	}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server.Connect failed: %v", err)
	}
	defer serverSession.Close()

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client.Connect failed: %v", err)
	}
	defer clientSession.Close()

	initResult := clientSession.InitializeResult()
	if initResult == nil {
		t.Fatalf("InitializeResult() returned nil")
	}

	expectedHint := "Column names match table headers; check structure if uncertain."
	if !strings.Contains(initResult.Instructions, expectedHint) {
		t.Errorf("expected shared MCP server instructions to contain %q, got: %q", expectedHint, initResult.Instructions)
	}
}

func TestMCPCount_CacheAndFilters(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "mcp_count.md")
	initial := "| id | status |\n| --- | --- |\n| 1 | active |\n| 2 | pending |\n| 3 | active |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	fileJSON, err := json.Marshal(filePath)
	if err != nil {
		t.Fatalf("json.Marshal(filePath) failed: %v", err)
	}

	// 1. Cold unfiltered count populates TableConfigCache
	res1, err := callMCPToolRaw(t, ctx, session, "rowlite_count", fmt.Sprintf(`{"file":%s}`, fileJSON))
	if err != nil || res1.IsError {
		t.Fatalf("unfiltered rowlite_count failed: err=%v text=%s", err, mcpResultText(res1))
	}
	if got := strings.TrimSpace(mcpResultText(res1)); got != "3" {
		t.Fatalf("cold unfiltered count = %q, want 3", got)
	}

	// 2. Warm unfiltered count hits TableConfigCache and returns identical count
	res2, err := callMCPToolRaw(t, ctx, session, "rowlite_count", fmt.Sprintf(`{"file":%s}`, fileJSON))
	if err != nil || res2.IsError {
		t.Fatalf("warm unfiltered rowlite_count failed: err=%v text=%s", err, mcpResultText(res2))
	}
	if got := strings.TrimSpace(mcpResultText(res2)); got != "3" {
		t.Fatalf("warm unfiltered count = %q, want 3", got)
	}

	// 3. Filtered count returns matching subset
	res3, err := callMCPToolRaw(t, ctx, session, "rowlite_count", fmt.Sprintf(`{"file":%s,"where":["status == active"]}`, fileJSON))
	if err != nil || res3.IsError {
		t.Fatalf("filtered rowlite_count failed: err=%v text=%s", err, mcpResultText(res3))
	}
	if got := strings.TrimSpace(mcpResultText(res3)); got != "2" {
		t.Fatalf("filtered count = %q, want 2", got)
	}

	// 4. Mutation via rowlite_append invalidates cache and unfiltered count reflects new row
	appendRes, err := callMCPToolRaw(t, ctx, session, "rowlite_append", fmt.Sprintf(`{"file":%s,"row":{"id":4,"status":"active"}}`, fileJSON))
	if err != nil || appendRes.IsError {
		t.Fatalf("rowlite_append failed: err=%v text=%s", err, mcpResultText(appendRes))
	}
	res4, err := callMCPToolRaw(t, ctx, session, "rowlite_count", fmt.Sprintf(`{"file":%s}`, fileJSON))
	if err != nil || res4.IsError {
		t.Fatalf("post-append rowlite_count failed: err=%v text=%s", err, mcpResultText(res4))
	}
	if got := strings.TrimSpace(mcpResultText(res4)); got != "4" {
		t.Fatalf("post-append unfiltered count = %q, want 4", got)
	}
}
