package cmd_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pipik-roman/rowlite/internal/cmd"
)

func fetchMCPTools(tb testing.TB) []*mcp.Tool {
	tb.Helper()
	ctx := context.Background()

	server := cmd.NewMcpServer()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "schema-bench-client",
		Version: "1.0.0",
	}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	if err != nil {
		tb.Fatalf("server.Connect failed: %v", err)
	}
	defer serverSession.Close()

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		tb.Fatalf("client.Connect failed: %v", err)
	}
	defer clientSession.Close()

	res, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		tb.Fatalf("ListTools failed: %v", err)
	}
	return res.Tools
}

func countSchemaProperties(schema any) int {
	data, err := json.Marshal(schema)
	if err != nil {
		return 0
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return 0
	}
	props, ok := m["properties"].(map[string]any)
	if !ok {
		return 0
	}
	return len(props)
}

// TestMCPSchemaSanity verifies that all registered MCP tools serialize cleanly into valid JSON
// and enforces a coarse runaway ceiling to guard against structural recursion or unbounded schema bloat.
// Fine-grained parameter ergonomics, semantic necessity, and CLI-vs-MCP separation are verified
// qualitatively via AI Agentic Tool Review during PR verification, rather than rigid numerical caps.
func TestMCPSchemaSanity(t *testing.T) {
	tools := fetchMCPTools(t)
	if len(tools) == 0 {
		t.Fatalf("expected registered MCP tools, got 0")
	}

	totalBytes := 0
	for _, tool := range tools {
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatalf("failed to marshal tool %s: %v", tool.Name, err)
		}
		bLen := len(raw)
		totalBytes += bLen

		// Coarse safety ceiling: individual tool schema should never exceed 10KB (catches circular definitions)
		if bLen > 10000 {
			t.Errorf("tool %s serialized schema is unexpectedly huge (%d bytes, sanity limit: 10KB)", tool.Name, bLen)
		}
	}

	// Coarse safety ceiling across the entire toolset (50KB sanity limit)
	if totalBytes > 50000 {
		t.Errorf("total serialized MCP schema exceeds sanity limit: %d bytes (limit: 50KB)", totalBytes)
	}
}

// TestMCPInit_RequiredConstraint verifies that rowlite_init via MCP exposes and serializes the required column constraint.
func TestMCPInit_RequiredConstraint(t *testing.T) {
	ctx := context.Background()
	server := cmd.NewMcpServer()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "mcp-init-test-client",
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

	tmpDir := t.TempDir()
	tablePath := filepath.Join(tmpDir, "mcp_req.md")

	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":     tablePath,
			"columns":  []string{"id", "title", "status"},
			"required": []string{"id", "title"},
		},
	})
	if err != nil {
		t.Fatalf("CallTool rowlite_init returned protocol error: %v", err)
	}
	if res.IsError {
		t.Fatalf("CallTool rowlite_init failed: %v", res)
	}

	data, err := os.ReadFile(tablePath)
	if err != nil {
		t.Fatalf("failed to read created file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "required: [id, title]") {
		t.Errorf("expected frontmatter to contain 'required: [id, title]', got:\n%s", content)
	}
}

// TestMCPInit_FullSchemaConstraints verifies that rowlite_init via MCP exposes and serializes
// required, unique, autoincrement, audit, and journal_log constraints.
func TestMCPInit_FullSchemaConstraints(t *testing.T) {
	ctx := context.Background()
	server := cmd.NewMcpServer()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "mcp-full-init-client",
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

	tmpDir := t.TempDir()
	tablePath := filepath.Join(tmpDir, "full_init.md")

	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":          tablePath,
			"columns":       []string{"id", "task", "status"},
			"required":      []string{"task"},
			"unique":        []string{"id"},
			"autoincrement": "id:5",
			"audit":         true,
			"journal_log":   "full_init.log",
		},
	})
	if err != nil {
		t.Fatalf("CallTool rowlite_init returned protocol error: %v", err)
	}
	if res.IsError {
		t.Fatalf("CallTool rowlite_init failed: %v", res)
	}

	data, err := os.ReadFile(tablePath)
	if err != nil {
		t.Fatalf("failed to read created file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "required: [task]") {
		t.Errorf("expected frontmatter to contain 'required: [task]', got:\n%s", content)
	}
	if !strings.Contains(content, "unique: [id]") {
		t.Errorf("expected frontmatter to contain 'unique: [id]', got:\n%s", content)
	}
	if !strings.Contains(content, "autoincrement:") || !strings.Contains(content, "step: 5") {
		t.Errorf("expected frontmatter to contain autoincrement with step 5, got:\n%s", content)
	}
	if !strings.Contains(content, "audit:") || !strings.Contains(content, "created_at") {
		t.Errorf("expected frontmatter to contain audit with created_at, got:\n%s", content)
	}
	if !strings.Contains(content, "journal_log: full_init.log") {
		t.Errorf("expected frontmatter to contain journal_log: full_init.log, got:\n%s", content)
	}
}

// BenchmarkMCPSchemaSize measures total and per-tool MCP schema footprint (bytes, properties, estimated tokens).
func BenchmarkMCPSchemaSize(b *testing.B) {
	tools := fetchMCPTools(b)

	b.Run("TotalToolset", func(b *testing.B) {
		var totalBytes int
		var totalProps int
		for b.Loop() {
			totalBytes = 0
			totalProps = 0
			for _, tool := range tools {
				raw, _ := json.Marshal(tool)
				totalBytes += len(raw)
				totalProps += countSchemaProperties(tool.InputSchema)
			}
		}
		b.ReportMetric(float64(totalBytes), "schema_bytes")
		b.ReportMetric(float64(totalProps), "properties")
		b.ReportMetric(float64(totalBytes)/4.0, "est_tokens")
	})

	for _, tool := range tools {
		b.Run(tool.Name, func(b *testing.B) {
			var toolBytes int
			var props int
			for b.Loop() {
				raw, _ := json.Marshal(tool)
				toolBytes = len(raw)
				props = countSchemaProperties(tool.InputSchema)
			}
			b.ReportMetric(float64(toolBytes), "schema_bytes")
			b.ReportMetric(float64(props), "properties")
			b.ReportMetric(float64(toolBytes)/4.0, "est_tokens")
		})
	}
}

func BenchmarkMCPCount_UnfilteredWarmCache(b *testing.B) {
	ctx := context.Background()
	tablePath, err := filepath.Abs(filepath.Join("..", "core", "testdata", "large_table_10k.md"))
	if err != nil {
		b.Fatalf("filepath.Abs failed: %v", err)
	}

	server := cmd.NewMcpServer()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "count-bench-client",
		Version: "1.0.0",
	}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	if err != nil {
		b.Fatalf("server.Connect failed: %v", err)
	}
	defer serverSession.Close()

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		b.Fatalf("client.Connect failed: %v", err)
	}
	defer clientSession.Close()

	rawArgs, err := json.Marshal(map[string]any{"file": tablePath})
	if err != nil {
		b.Fatalf("json.Marshal failed: %v", err)
	}

	// Warm up TableConfigCache
	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "rowlite_count",
		Arguments: json.RawMessage(rawArgs),
	})
	if err != nil || res.IsError {
		b.Fatalf("warm-up rowlite_count failed: err=%v res=%+v", err, res)
	}

	b.ResetTimer()
	for b.Loop() {
		res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
			Name:      "rowlite_count",
			Arguments: json.RawMessage(rawArgs),
		})
		if err != nil || res.IsError {
			b.Fatalf("rowlite_count failed: err=%v res=%+v", err, res)
		}
	}
}
