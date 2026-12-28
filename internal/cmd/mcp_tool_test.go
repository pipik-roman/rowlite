package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

type preconditionErrorPayload struct {
	Status       string `json:"status"`
	ErrorCode    string `json:"error_code"`
	Message      string `json:"message"`
	ExpectedETag string `json:"expected_etag"`
	CurrentETag  string `json:"current_etag"`
}

func assertPreconditionFailed(t *testing.T, res *mcp.CallToolResult, callErr error, wantExpectedETag, wantCurrentETag string) {
	t.Helper()
	if callErr != nil {
		t.Fatalf("expected structured MCP tool error result, got transport error: %v", callErr)
	}
	if res == nil || !res.IsError {
		t.Fatalf("expected IsError=true PRECONDITION_FAILED result, got: %+v (%s)", res, mcpResultText(res))
	}
	text := mcpResultText(res)
	var payload preconditionErrorPayload
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("expected JSON PRECONDITION_FAILED payload, got unmarshal error %v for text: %s", err, text)
	}
	if payload.Status != "error" {
		t.Errorf("payload.status = %q, want %q", payload.Status, "error")
	}
	if payload.ErrorCode != "PRECONDITION_FAILED" {
		t.Errorf("payload.error_code = %q, want %q", payload.ErrorCode, "PRECONDITION_FAILED")
	}
	if payload.ExpectedETag != wantExpectedETag {
		t.Errorf("payload.expected_etag = %q, want %q", payload.ExpectedETag, wantExpectedETag)
	}
	if payload.CurrentETag != wantCurrentETag {
		t.Errorf("payload.current_etag = %q, want %q", payload.CurrentETag, wantCurrentETag)
	}
	if !strings.Contains(payload.Message, "rowlite_list") || !strings.Contains(payload.Message, "rowlite_get_structure") {
		t.Errorf("payload.message should instruct re-reading via rowlite_list or rowlite_get_structure, got: %q", payload.Message)
	}
}

func TestMCPSessionETag_ConflictAndRecovery(t *testing.T) {
	readTools := []string{"rowlite_list", "rowlite_get_structure"}
	writeOps := []struct {
		name      string
		tool      string
		buildArgs func(fileJSON []byte) string
	}{
		{
			name: "append",
			tool: "rowlite_append",
			buildArgs: func(fileJSON []byte) string {
				return fmt.Sprintf(`{"file":%s,"row":{"id":99,"name":"Appended"}}`, fileJSON)
			},
		},
		{
			name: "update",
			tool: "rowlite_update",
			buildArgs: func(fileJSON []byte) string {
				return fmt.Sprintf(`{"file":%s,"where":["id == 1"],"set":{"name":"Updated"}}`, fileJSON)
			},
		},
		{
			name: "delete",
			tool: "rowlite_delete",
			buildArgs: func(fileJSON []byte) string {
				return fmt.Sprintf(`{"file":%s,"where":["id == 1"]}`, fileJSON)
			},
		},
		{
			name: "sort",
			tool: "rowlite_sort",
			buildArgs: func(fileJSON []byte) string {
				return fmt.Sprintf(`{"file":%s,"by":"id:desc"}`, fileJSON)
			},
		},
	}

	for _, readTool := range readTools {
		for _, op := range writeOps {
			t.Run(readTool+"_then_"+op.name, func(t *testing.T) {
				ctx := context.Background()
				session := connectTestMCPClient(t)

				tmpDir := t.TempDir()
				filePath := filepath.Join(tmpDir, "table.md")
				initial := "| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | Bob |\n"
				if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
					t.Fatalf("WriteFile failed: %v", err)
				}
				initialETag, err := core.ComputeFileETag(filePath)
				if err != nil {
					t.Fatalf("ComputeFileETag failed: %v", err)
				}

				fileJSON, err := json.Marshal(filePath)
				if err != nil {
					t.Fatalf("json.Marshal failed: %v", err)
				}

				// 1. Read table in session to record initialETag
				readRes, err := callMCPToolRaw(t, ctx, session, readTool, fmt.Sprintf(`{"file":%s}`, fileJSON))
				if err != nil || readRes.IsError {
					t.Fatalf("%s failed: err=%v text=%s", readTool, err, mcpResultText(readRes))
				}

				// 2. External modification outside the MCP session
				external := "| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | Bob |\n| 3 | External |\n"
				if err := os.WriteFile(filePath, []byte(external), 0644); err != nil {
					t.Fatalf("external WriteFile failed: %v", err)
				}
				externalETag, err := core.ComputeFileETag(filePath)
				if err != nil {
					t.Fatalf("ComputeFileETag failed: %v", err)
				}
				if externalETag == initialETag {
					t.Fatalf("expected external edit to change ETag")
				}

				// 3. Write must fail with PRECONDITION_FAILED and leave file untouched
				writeArgs := op.buildArgs(fileJSON)
				res, err := callMCPToolRaw(t, ctx, session, op.tool, writeArgs)
				assertPreconditionFailed(t, res, err, initialETag, externalETag)

				afterConflict, err := os.ReadFile(filePath)
				if err != nil {
					t.Fatalf("ReadFile failed: %v", err)
				}
				if string(afterConflict) != external {
					t.Fatalf("file was mutated despite PRECONDITION_FAILED:\ngot:\n%s\nwant:\n%s", string(afterConflict), external)
				}

				// 4. Re-read table to refresh session ETag
				rereadRes, err := callMCPToolRaw(t, ctx, session, readTool, fmt.Sprintf(`{"file":%s}`, fileJSON))
				if err != nil || rereadRes.IsError {
					t.Fatalf("re-read %s failed: err=%v text=%s", readTool, err, mcpResultText(rereadRes))
				}

				// 5. Retry write must now succeed
				retryRes, err := callMCPToolRaw(t, ctx, session, op.tool, writeArgs)
				if err != nil || retryRes.IsError {
					t.Fatalf("retried %s failed after re-read: err=%v text=%s", op.tool, err, mcpResultText(retryRes))
				}
			})
		}
	}
}

func TestMCPSessionETag_ChainedWrites(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "chained.md")
	initial := "| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | Bob |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	fileJSON, err := json.Marshal(filePath)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	// Read once, then chain append -> update -> sort -> delete without re-reading
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_list", fmt.Sprintf(`{"file":%s}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("rowlite_list failed: err=%v text=%s", err, mcpResultText(res))
	}
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_append", fmt.Sprintf(`{"file":%s,"row":{"id":3,"name":"Charlie"}}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("rowlite_append failed: err=%v text=%s", err, mcpResultText(res))
	}
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_update", fmt.Sprintf(`{"file":%s,"where":["id == 2"],"set":{"name":"Bobby"}}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("rowlite_update failed: err=%v text=%s", err, mcpResultText(res))
	}
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_sort", fmt.Sprintf(`{"file":%s,"by":"id:desc"}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("rowlite_sort failed: err=%v text=%s", err, mcpResultText(res))
	}
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_delete", fmt.Sprintf(`{"file":%s,"where":["id == 1"]}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("rowlite_delete failed: err=%v text=%s", err, mcpResultText(res))
	}

	finalBytes, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	finalContent := string(finalBytes)
	if !strings.Contains(finalContent, "| 3 | Charlie |") || !strings.Contains(finalContent, "| 2 | Bobby |") {
		t.Errorf("unexpected final table content:\n%s", finalContent)
	}
	if strings.Contains(finalContent, "| 1 | Alice |") {
		t.Errorf("expected row 1 to be deleted, got:\n%s", finalContent)
	}
}

func TestMCPSessionETag_BlindFirstWriteTracksPostWriteETag(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "blind_write.md")
	initial := "| id | name |\n| --- | --- |\n| 1 | Alice |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	fileJSON, err := json.Marshal(filePath)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	// 1. First write without any prior read succeeds
	res1, err := callMCPToolRaw(t, ctx, session, "rowlite_append", fmt.Sprintf(`{"file":%s,"row":{"id":2,"name":"Bob"}}`, fileJSON))
	if err != nil || res1.IsError {
		t.Fatalf("blind first rowlite_append failed: err=%v text=%s", err, mcpResultText(res1))
	}
	postWriteETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// 2. External modification after blind write
	external := "| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | Bob |\n| 3 | External |\n"
	if err := os.WriteFile(filePath, []byte(external), 0644); err != nil {
		t.Fatalf("external WriteFile failed: %v", err)
	}
	externalETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// 3. Subsequent write in same session must detect external edit
	res2, err := callMCPToolRaw(t, ctx, session, "rowlite_update", fmt.Sprintf(`{"file":%s,"where":["id == 1"],"set":{"name":"Alicia"}}`, fileJSON))
	assertPreconditionFailed(t, res2, err, postWriteETag, externalETag)
}

func TestMCPSessionETag_NormalizedFilePath(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "sub")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	canonicalPath := filepath.Join(tmpDir, "norm.md")
	uncleanPath := filepath.Join(subDir, "..", "norm.md")
	initial := "| id | name |\n| --- | --- |\n| 1 | Alice |\n"
	if err := os.WriteFile(canonicalPath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	initialETag, err := core.ComputeFileETag(canonicalPath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	uncleanJSON, _ := json.Marshal(uncleanPath)
	canonicalJSON, _ := json.Marshal(canonicalPath)

	// Read with unclean path
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_list", fmt.Sprintf(`{"file":%s}`, uncleanJSON)); err != nil || res.IsError {
		t.Fatalf("rowlite_list failed: err=%v text=%s", err, mcpResultText(res))
	}

	// External edit
	external := "| id | name |\n| --- | --- |\n| 1 | Changed |\n"
	if err := os.WriteFile(canonicalPath, []byte(external), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	externalETag, err := core.ComputeFileETag(canonicalPath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// Write with canonical path should still detect conflict
	res, err := callMCPToolRaw(t, ctx, session, "rowlite_delete", fmt.Sprintf(`{"file":%s,"where":["id == 1"]}`, canonicalJSON))
	assertPreconditionFailed(t, res, err, initialETag, externalETag)
}

func TestTableConfigCache_ConcurrentLastSeenETag(t *testing.T) {
	cache := NewTableConfigCache()
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "concurrent.md")
	if err := os.WriteFile(filePath, []byte("| id |\n| --- |\n| 1 |\n"), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	sessions := make([]*mcp.ServerSession, 16)
	for i := range sessions {
		sessions[i] = &mcp.ServerSession{}
	}

	var wg sync.WaitGroup
	for i := 0; i < len(sessions); i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sess := sessions[id]
			etag := fmt.Sprintf("etag%012d", id)
			for j := 0; j < 50; j++ {
				cache.SetLastSeenETag(sess, filePath, etag)
				_ = cache.GetLastSeenETag(sess, filePath)
				cache.RefreshLastSeenETag(sess, filePath)
			}
		}(i)
	}
	wg.Wait()

	for i, sess := range sessions {
		if got := cache.GetLastSeenETag(sess, filePath); got == "" {
			t.Fatalf("session %d: expected non-empty lastSeenETag after concurrent updates", i)
		}
	}
}

func connectClientToServer(t *testing.T, server *mcp.Server, clientName string) (*mcp.ServerSession, *mcp.ClientSession) {
	t.Helper()
	ctx := context.Background()

	client := mcp.NewClient(&mcp.Implementation{
		Name:    clientName,
		Version: "1.0.0",
	}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server.Connect(%s) failed: %v", clientName, err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client.Connect(%s) failed: %v", clientName, err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })

	return serverSession, clientSession
}

func TestMCPSessionETag_MultiSessionIsolation(t *testing.T) {
	ctx := context.Background()
	server := NewMcpServer()

	_, sessionA := connectClientToServer(t, server, "agent-a")
	_, sessionB := connectClientToServer(t, server, "agent-b")

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "shared.md")
	initial := "| id | name |\n| --- | --- |\n| 1 | Alice |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	initialETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}
	fileJSON, _ := json.Marshal(filePath)

	// 1. Both Session A and Session B read the table.
	if res, err := callMCPToolRaw(t, ctx, sessionA, "rowlite_list", fmt.Sprintf(`{"file":%s}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("session A rowlite_list failed: err=%v text=%s", err, mcpResultText(res))
	}
	if res, err := callMCPToolRaw(t, ctx, sessionB, "rowlite_list", fmt.Sprintf(`{"file":%s}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("session B rowlite_list failed: err=%v text=%s", err, mcpResultText(res))
	}

	// 2. Session B writes a row; only Session B's ETag advances.
	if res, err := callMCPToolRaw(t, ctx, sessionB, "rowlite_append", fmt.Sprintf(`{"file":%s,"row":{"id":2,"name":"Bob"}}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("session B rowlite_append failed: err=%v text=%s", err, mcpResultText(res))
	}
	afterSessionB, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	sessionBETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// 3. Session A attempts a write without re-reading -> must get PRECONDITION_FAILED.
	resA, err := callMCPToolRaw(t, ctx, sessionA, "rowlite_update", fmt.Sprintf(`{"file":%s,"where":["id == 1"],"set":{"name":"Alicia"}}`, fileJSON))
	assertPreconditionFailed(t, resA, err, initialETag, sessionBETag)

	// Session B's edit must be preserved untouched.
	afterConflict, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(afterConflict) != string(afterSessionB) {
		t.Fatalf("session B edit was not preserved:\ngot:\n%s\nwant:\n%s", string(afterConflict), string(afterSessionB))
	}

	// 4. Session B can still chain another write without re-reading.
	if res, err := callMCPToolRaw(t, ctx, sessionB, "rowlite_append", fmt.Sprintf(`{"file":%s,"row":{"id":3,"name":"Carol"}}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("session B chained rowlite_append failed: err=%v text=%s", err, mcpResultText(res))
	}
}

func TestTableConfigCache_SessionCleanupAndBoundedEviction(t *testing.T) {
	ctx := context.Background()
	server := NewMcpServer()
	cache := NewTableConfigCache()

	serverSess, clientSess := connectClientToServer(t, server, "ephemeral-agent")
	filePath := filepath.Join(t.TempDir(), "cleanup.md")
	cache.SetLastSeenETag(serverSess, filePath, "0123456789abcdef")
	if got := cache.GetLastSeenETag(serverSess, filePath); got != "0123456789abcdef" {
		t.Fatalf("GetLastSeenETag = %q, want 0123456789abcdef", got)
	}

	_ = clientSess.Close()
	_ = serverSess.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cache.GetLastSeenETag(serverSess, filePath) == "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := cache.GetLastSeenETag(serverSess, filePath); got != "" {
		t.Fatalf("expected session ETag to be cleaned up on close, still got %q", got)
	}

	// Bounded eviction test
	bounded := NewTableConfigCache()
	bounded.maxSessions = 2
	s1 := &mcp.ServerSession{}
	s2 := &mcp.ServerSession{}
	s3 := &mcp.ServerSession{}

	bounded.SetLastSeenETag(s1, filePath, "etag1")
	bounded.SetLastSeenETag(s2, filePath, "etag2")
	bounded.SetLastSeenETag(s3, filePath, "etag3")

	if got := bounded.GetLastSeenETag(s1, filePath); got != "" {
		t.Fatalf("expected oldest session s1 to be evicted, got %q", got)
	}
	if got := bounded.GetLastSeenETag(s2, filePath); got != "etag2" {
		t.Fatalf("expected s2 to remain, got %q", got)
	}
	if got := bounded.GetLastSeenETag(s3, filePath); got != "etag3" {
		t.Fatalf("expected s3 to remain, got %q", got)
	}
	_ = ctx
}

func TestMCPSessionETag_RowliteInitOCC(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "init_table.md")
	fileJSON, _ := json.Marshal(filePath)

	// 1. Creating a brand-new file with rowlite_init succeeds without a prior read.
	resCreate, err := callMCPToolRaw(t, ctx, session, "rowlite_init", fmt.Sprintf(`{"file":%s,"columns":["id","name"]}`, fileJSON))
	if err != nil || resCreate.IsError {
		t.Fatalf("rowlite_init new file failed: err=%v text=%s", err, mcpResultText(resCreate))
	}
	afterCreateETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// 2. External frontmatter modification outside the session.
	if err := core.InitTable(ctx, filePath, []string{"id", "name"}, core.TableConfig{Unique: []string{"id"}}); err != nil {
		t.Fatalf("external InitTable failed: %v", err)
	}
	externalContent, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	externalETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// 3. Re-initializing via rowlite_init must return PRECONDITION_FAILED and preserve external frontmatter.
	resConflict, err := callMCPToolRaw(t, ctx, session, "rowlite_init", fmt.Sprintf(`{"file":%s,"required":["name"]}`, fileJSON))
	assertPreconditionFailed(t, resConflict, err, afterCreateETag, externalETag)

	afterConflict, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(afterConflict) != string(externalContent) {
		t.Fatalf("external frontmatter was overwritten despite PRECONDITION_FAILED:\ngot:\n%s\nwant:\n%s", string(afterConflict), string(externalContent))
	}

	// 4. Re-read structure and retry rowlite_init -> must succeed.
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_get_structure", fmt.Sprintf(`{"file":%s}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("rowlite_get_structure failed: err=%v text=%s", err, mcpResultText(res))
	}
	if res, err := callMCPToolRaw(t, ctx, session, "rowlite_init", fmt.Sprintf(`{"file":%s,"unique":["id"],"required":["name"]}`, fileJSON)); err != nil || res.IsError {
		t.Fatalf("retried rowlite_init failed: err=%v text=%s", err, mcpResultText(res))
	}
}

func TestMCPSessionETag_RowliteCountRecordsETag(t *testing.T) {
	tests := []struct {
		name      string
		countArgs func(fileJSON []byte) string
	}{
		{
			name: "unfiltered",
			countArgs: func(fileJSON []byte) string {
				return fmt.Sprintf(`{"file":%s}`, fileJSON)
			},
		},
		{
			name: "filtered",
			countArgs: func(fileJSON []byte) string {
				return fmt.Sprintf(`{"file":%s,"where":["status == active"]}`, fileJSON)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			session := connectTestMCPClient(t)

			tmpDir := t.TempDir()
			filePath := filepath.Join(tmpDir, "count_etag.md")
			initial := "| id | status |\n| --- | --- |\n| 1 | active |\n| 2 | closed |\n"
			if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			initialETag, err := core.ComputeFileETag(filePath)
			if err != nil {
				t.Fatalf("ComputeFileETag failed: %v", err)
			}
			fileJSON, _ := json.Marshal(filePath)

			// 1. Count records the session's observed ETag.
			resCount, err := callMCPToolRaw(t, ctx, session, "rowlite_count", tt.countArgs(fileJSON))
			if err != nil || resCount.IsError {
				t.Fatalf("rowlite_count failed: err=%v text=%s", err, mcpResultText(resCount))
			}

			// 2. External modification.
			external := "| id | status |\n| --- | --- |\n| 1 | active |\n| 2 | closed |\n| 3 | active |\n"
			if err := os.WriteFile(filePath, []byte(external), 0644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			externalETag, err := core.ComputeFileETag(filePath)
			if err != nil {
				t.Fatalf("ComputeFileETag failed: %v", err)
			}

			// 3. Subsequent append must fail with PRECONDITION_FAILED.
			resAppend, err := callMCPToolRaw(t, ctx, session, "rowlite_append", fmt.Sprintf(`{"file":%s,"row":{"id":4,"status":"active"}}`, fileJSON))
			assertPreconditionFailed(t, resAppend, err, initialETag, externalETag)
		})
	}
}

func TestMCPSessionETag_SameMtimeSameSizeEditRefreshesCache(t *testing.T) {
	ctx := context.Background()
	session := connectTestMCPClient(t)

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "same_mtime.md")
	initial := "| id | name |\n| --- | --- |\n| 1 | Alice |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	stat1, err := os.Stat(filePath)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	initialETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}
	fileJSON, _ := json.Marshal(filePath)

	// 1. Prime cache via rowlite_get_structure.
	res1, err := callMCPToolRaw(t, ctx, session, "rowlite_get_structure", fmt.Sprintf(`{"file":%s}`, fileJSON))
	if err != nil || res1.IsError {
		t.Fatalf("initial rowlite_get_structure failed: err=%v text=%s", err, mcpResultText(res1))
	}
	if !strings.Contains(mcpResultText(res1), "ETag: "+initialETag) {
		t.Fatalf("expected initial ETag %s in structure output, got:\n%s", initialETag, mcpResultText(res1))
	}

	// 2. External edit with identical byte length and identical mtime.
	modified := "| id | name |\n| --- | --- |\n| 1 | Bobby |\n"
	if len(modified) != len(initial) {
		t.Fatalf("test setup error: len(modified)=%d != len(initial)=%d", len(modified), len(initial))
	}
	if err := os.WriteFile(filePath, []byte(modified), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if err := os.Chtimes(filePath, stat1.ModTime(), stat1.ModTime()); err != nil {
		t.Fatalf("Chtimes failed: %v", err)
	}
	modifiedETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}
	if modifiedETag == initialETag {
		t.Fatalf("expected different ETag after edit")
	}

	// 3. rowlite_get_structure must return the new ETag, not the stale cached one.
	res2, err := callMCPToolRaw(t, ctx, session, "rowlite_get_structure", fmt.Sprintf(`{"file":%s}`, fileJSON))
	if err != nil || res2.IsError {
		t.Fatalf("second rowlite_get_structure failed: err=%v text=%s", err, mcpResultText(res2))
	}
	if !strings.Contains(mcpResultText(res2), "ETag: "+modifiedETag) {
		t.Fatalf("expected refreshed ETag %s in structure output, got:\n%s", modifiedETag, mcpResultText(res2))
	}
}

func TestPreconditionFailedResult_CompactJSON(t *testing.T) {
	expectedETag := "0123456789abcdef"
	currentETag := "fedcba9876543210"
	res, ok := preconditionFailedResult(&core.PreconditionFailedError{
		ExpectedETag: expectedETag,
		CurrentETag:  currentETag,
	})
	if !ok || res == nil || !res.IsError {
		t.Fatalf("expected IsError=true result, got ok=%v res=%+v", ok, res)
	}

	text := mcpResultText(res)
	if strings.Contains(text, "\n") {
		t.Fatalf("expected single-line compact JSON, got:\n%s", text)
	}
	if len(text) > 210 {
		t.Fatalf("expected payload <= 210 bytes, got %d bytes: %s", len(text), text)
	}
	if count := strings.Count(text, expectedETag); count != 1 {
		t.Fatalf("expected expected_etag to appear once, got %d times in: %s", count, text)
	}
	if count := strings.Count(text, currentETag); count != 1 {
		t.Fatalf("expected current_etag to appear once, got %d times in: %s", count, text)
	}

	var payload preconditionErrorPayload
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, text)
	}
	if payload.Status != "error" || payload.ErrorCode != "PRECONDITION_FAILED" {
		t.Fatalf("unexpected status/error_code: %+v", payload)
	}
	if payload.ExpectedETag != expectedETag || payload.CurrentETag != currentETag {
		t.Fatalf("unexpected ETags: %+v", payload)
	}
}
