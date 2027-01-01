package cmd

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// pathToURI converts a local OS filesystem path into a valid RFC 8089 file:// URI.
func pathToURI(p string) string {
	clean := filepath.ToSlash(filepath.Clean(p))
	if !strings.HasPrefix(clean, "/") {
		clean = "/" + clean
	}
	return "file://" + clean
}

// setupTestMCPSession initializes an in-memory client and server session for testing.
func setupTestMCPSession(t *testing.T) (*mcp.Client, *mcp.ClientSession, func()) {
	t.Helper()
	ctx := context.Background()

	server := NewMcpServer()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "mcp-test-client",
		Version: "1.0.0",
	}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server.Connect failed: %v", err)
	}

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		serverSession.Close()
		t.Fatalf("client.Connect failed: %v", err)
	}

	cleanup := func() {
		clientSession.Close()
		serverSession.Close()
	}

	return client, clientSession, cleanup
}

// resultText extracts all TextContent from a CallToolResult into a single string.
func resultText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

// TestMcpCmd_RootFlag verifies that the mcp CLI command exposes the --root and -r flags.
func TestMcpCmd_RootFlag(t *testing.T) {
	cmd := NewMcpCmd()

	t.Run("root flag registration", func(t *testing.T) {
		flag := cmd.Flags().Lookup("root")
		if flag == nil {
			t.Fatalf("expected --root flag to be registered on mcp command, but not found")
		}
		if flag.DefValue != "" {
			t.Errorf("expected default value for --root to be empty, got %q", flag.DefValue)
		}
	})

	t.Run("root shorthand registration", func(t *testing.T) {
		shorthand := cmd.Flags().ShorthandLookup("r")
		if shorthand == nil {
			t.Fatalf("expected -r shorthand flag to be registered on mcp command, but not found")
		}
		if shorthand.Name != "root" {
			t.Errorf("expected -r shorthand to resolve to 'root', got %q", shorthand.Name)
		}
	})

	t.Run("parse --root flag", func(t *testing.T) {
		testDir := t.TempDir()
		testCmd := NewMcpCmd()
		err := testCmd.ParseFlags([]string{"--root", testDir})
		if err != nil {
			t.Fatalf("ParseFlags failed for --root: %v", err)
		}
		val, err := testCmd.Flags().GetString("root")
		if err != nil {
			t.Fatalf("GetString('root') failed: %v", err)
		}
		if val != testDir {
			t.Errorf("expected parsed root to be %q, got %q", testDir, val)
		}
	})

	t.Run("parse -r shorthand flag", func(t *testing.T) {
		testDir := t.TempDir()
		testCmd := NewMcpCmd()
		err := testCmd.ParseFlags([]string{"-r", testDir})
		if err != nil {
			t.Fatalf("ParseFlags failed for -r: %v", err)
		}
		val, err := testCmd.Flags().GetString("root")
		if err != nil {
			t.Fatalf("GetString('root') failed: %v", err)
		}
		if val != testDir {
			t.Errorf("expected parsed root to be %q, got %q", testDir, val)
		}
	})
}

// TestMCPServer_Instructions_PathSemantics verifies that server instructions document
// workspace root file semantics once to preserve tool schema byte budget.
func TestMCPServer_Instructions_PathSemantics(t *testing.T) {
	_, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()

	initRes := clientSession.InitializeResult()
	if initRes == nil {
		t.Fatalf("expected non-nil InitializeResult from server")
	}

	expectedInstruction := "File paths must be absolute, or relative to the workspace root."
	if !strings.Contains(initRes.Instructions, expectedInstruction) {
		t.Errorf("expected server instructions to contain %q, got:\n%s", expectedInstruction, initRes.Instructions)
	}
}

// TestMCPServer_FailFast_NoRootConfigured verifies that relative paths fail fast
// with an actionable remediation error when no workspace root is configured.
func TestMCPServer_FailFast_NoRootConfigured(t *testing.T) {
	_, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	expectedErrorSubstring := "relative path 'tasks.table.md' provided but no workspace root is configured; provide an absolute path, configure 'rowlite mcp --root', or connect via a client supporting 'roots/list'"

	t.Cleanup(func() {
		_ = os.Remove("tasks.table.md")
	})

	t.Run("rowlite_list fails fast on relative path without root", func(t *testing.T) {
		res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
			Name: "rowlite_list",
			Arguments: map[string]any{
				"file": "tasks.table.md",
			},
		})
		if err != nil {
			t.Fatalf("CallTool returned protocol error: %v", err)
		}
		if !res.IsError {
			t.Errorf("expected tool call to report isError=true for unrooted relative path")
		}
		text := resultText(res)
		if !strings.Contains(text, expectedErrorSubstring) {
			t.Errorf("expected error message to contain:\n%q\ngot:\n%q", expectedErrorSubstring, text)
		}
	})

	t.Run("rowlite_init fails fast on relative path without root", func(t *testing.T) {
		res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
			Name: "rowlite_init",
			Arguments: map[string]any{
				"file":    "tasks.table.md",
				"columns": []string{"id", "title"},
			},
		})
		if err != nil {
			t.Fatalf("CallTool returned protocol error: %v", err)
		}
		if !res.IsError {
			t.Errorf("expected rowlite_init to report isError=true for unrooted relative path")
		}
		text := resultText(res)
		if !strings.Contains(text, expectedErrorSubstring) {
			t.Errorf("expected error message to contain:\n%q\ngot:\n%q", expectedErrorSubstring, text)
		}
	})

	t.Run("empty path fails fast", func(t *testing.T) {
		res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
			Name: "rowlite_list",
			Arguments: map[string]any{
				"file": "",
			},
		})
		if err != nil {
			t.Fatalf("CallTool returned protocol error: %v", err)
		}
		if !res.IsError {
			t.Errorf("expected rowlite_list to report isError=true for empty path")
		}
		text := resultText(res)
		if !strings.Contains(text, "empty") && !strings.Contains(text, "no workspace root is configured") {
			t.Errorf("expected error message mentioning empty path, got: %q", text)
		}
	})
}

// TestMCPServer_All8Tools_FailFastNoRoot asserts that every one of the 8 MCP tools
// rejects relative paths with the canonical fail-fast error when no root is configured.
func TestMCPServer_All8Tools_FailFastNoRoot(t *testing.T) {
	_, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	expectedErrorSubstring := "relative path 'check.table.md' provided but no workspace root is configured"

	t.Cleanup(func() {
		_ = os.Remove("check.table.md")
	})

	toolsToTest := []struct {
		name string
		args map[string]any
	}{
		{"rowlite_init", map[string]any{"file": "check.table.md", "columns": []string{"id", "val"}}},
		{"rowlite_list", map[string]any{"file": "check.table.md"}},
		{"rowlite_count", map[string]any{"file": "check.table.md"}},
		{"rowlite_append", map[string]any{"file": "check.table.md", "row": map[string]string{"id": "1", "val": "A"}}},
		{"rowlite_update", map[string]any{"file": "check.table.md", "set": map[string]string{"val": "B"}, "where": []string{"id == 1"}}},
		{"rowlite_delete", map[string]any{"file": "check.table.md", "where": []string{"id == 1"}}},
		{"rowlite_sort", map[string]any{"file": "check.table.md", "by": "id:asc"}},
		{"rowlite_get_structure", map[string]any{"file": "check.table.md"}},
	}

	for _, tt := range toolsToTest {
		t.Run(tt.name, func(t *testing.T) {
			res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
				Name:      tt.name,
				Arguments: tt.args,
			})
			if err != nil {
				t.Fatalf("CallTool returned protocol error: %v", err)
			}
			if !res.IsError {
				t.Errorf("expected %s to report isError=true when no root configured", tt.name)
			}
			text := resultText(res)
			if !strings.Contains(text, expectedErrorSubstring) {
				t.Errorf("expected %s error to contain %q, got: %q", tt.name, expectedErrorSubstring, text)
			}
		})
	}
}

// TestMCPServer_ClientRootsList_SingleRoot verifies that a client-provided workspace root
// is used to resolve relative paths for table creation, mutation, and reading.
func TestMCPServer_ClientRootsList_SingleRoot(t *testing.T) {
	client, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	tmpDir := t.TempDir()
	client.AddRoots(&mcp.Root{
		URI:  pathToURI(tmpDir),
		Name: "test-workspace",
	})

	tableName := "project_tasks.table.md"
	expectedFilePath := filepath.Join(tmpDir, tableName)
	t.Cleanup(func() {
		_ = os.Remove(tableName)
	})

	// 1. rowlite_init creates table inside client root
	resInit, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":    tableName,
			"columns": []string{"id", "title", "status"},
		},
	})
	if err != nil {
		t.Fatalf("rowlite_init protocol error: %v", err)
	}
	if resInit.IsError {
		t.Fatalf("rowlite_init failed: %s", resultText(resInit))
	}

	if _, err := os.Stat(expectedFilePath); os.IsNotExist(err) {
		t.Fatalf("expected table file to be created at %q, but file does not exist", expectedFilePath)
	}

	// 2. rowlite_append adds row relative to client root
	resAppend, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_append",
		Arguments: map[string]any{
			"file": tableName,
			"row": map[string]string{
				"id":     "1",
				"title":  "Test roots/list resolution",
				"status": "DONE",
			},
		},
	})
	if err != nil {
		t.Fatalf("rowlite_append protocol error: %v", err)
	}
	if resAppend.IsError {
		t.Fatalf("rowlite_append failed: %s", resultText(resAppend))
	}

	// 3. rowlite_list queries row relative to client root
	resList, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_list",
		Arguments: map[string]any{
			"file": tableName,
		},
	})
	if err != nil {
		t.Fatalf("rowlite_list protocol error: %v", err)
	}
	if resList.IsError {
		t.Fatalf("rowlite_list failed: %s", resultText(resList))
	}
	text := resultText(resList)
	if !strings.Contains(text, "Test roots/list resolution") {
		t.Errorf("expected rowlite_list output to contain row data, got:\n%s", text)
	}
}

// TestMCPServer_ClientRootsList_URIWithPercentEncoding verifies that URIs with
// percent-encoded characters (such as spaces) are properly unescaped.
func TestMCPServer_ClientRootsList_URIWithPercentEncoding(t *testing.T) {
	client, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	parentDir := t.TempDir()
	spacedDir := filepath.Join(parentDir, "My Workspace Folder")
	if err := os.MkdirAll(spacedDir, 0755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	// Construct file URI with percent-encoded space: %20
	cleanSlash := filepath.ToSlash(spacedDir)
	if !strings.HasPrefix(cleanSlash, "/") {
		cleanSlash = "/" + cleanSlash
	}
	encodedURI := "file://" + (&url.URL{Path: cleanSlash}).EscapedPath()

	client.AddRoots(&mcp.Root{
		URI:  encodedURI,
		Name: "spaced-workspace",
	})

	tableName := "spaced_table.table.md"
	t.Cleanup(func() {
		_ = os.Remove(tableName)
	})
	resInit, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":    tableName,
			"columns": []string{"id", "label"},
		},
	})
	if err != nil {
		t.Fatalf("rowlite_init protocol error: %v", err)
	}
	if resInit.IsError {
		t.Fatalf("rowlite_init failed: %s", resultText(resInit))
	}

	expectedFilePath := filepath.Join(spacedDir, tableName)
	if _, err := os.Stat(expectedFilePath); os.IsNotExist(err) {
		t.Fatalf("expected table file at %q, but file does not exist", expectedFilePath)
	}
}

// TestMCPServer_MultiRoot_ExistenceProbing tests existence-probing resolution across
// multiple client roots, selecting the root where the table already exists.
func TestMCPServer_MultiRoot_ExistenceProbing(t *testing.T) {
	client, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	dirA := t.TempDir()
	dirB := t.TempDir()

	t.Cleanup(func() {
		_ = os.Remove("table_a.table.md")
		_ = os.Remove("table_b.table.md")
	})

	// Place table exclusively in dirB
	tableContent := "| id | location |\n| --- | --- |\n| 42 | RootB |\n"
	tableInB := filepath.Join(dirB, "multi_target.table.md")
	if err := os.WriteFile(tableInB, []byte(tableContent), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	// Register dirA first, then dirB
	client.AddRoots(
		&mcp.Root{URI: pathToURI(dirA), Name: "RootA"},
		&mcp.Root{URI: pathToURI(dirB), Name: "RootB"},
	)

	// 1. rowlite_list finds table in dirB
	resList, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_list",
		Arguments: map[string]any{
			"file": "multi_target.table.md",
		},
	})
	if err != nil {
		t.Fatalf("rowlite_list protocol error: %v", err)
	}
	if resList.IsError {
		t.Fatalf("rowlite_list failed: %s", resultText(resList))
	}
	if !strings.Contains(resultText(resList), "RootB") {
		t.Errorf("expected rowlite_list to read table from dirB, got:\n%s", resultText(resList))
	}

	// 2. rowlite_append mutates table in dirB without creating file in dirA
	resAppend, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_append",
		Arguments: map[string]any{
			"file": "multi_target.table.md",
			"row":  map[string]string{"id": "43", "location": "AppendedToB"},
		},
	})
	if err != nil {
		t.Fatalf("rowlite_append protocol error: %v", err)
	}
	if resAppend.IsError {
		t.Fatalf("rowlite_append failed: %s", resultText(resAppend))
	}

	// Verify dirA remains untouched
	fileInA := filepath.Join(dirA, "multi_target.table.md")
	if _, err := os.Stat(fileInA); !os.IsNotExist(err) {
		t.Errorf("expected dirA to not contain multi_target.table.md, but found file")
	}

	// Verify dirB contains updated row
	dataB, _ := os.ReadFile(tableInB)
	if !strings.Contains(string(dataB), "AppendedToB") {
		t.Errorf("expected dirB table to contain 'AppendedToB', got:\n%s", string(dataB))
	}
}

// TestMCPServer_MultiRoot_CreationFallbackToPrimary verifies that when multiple roots
// are configured, new table creation falls back to the primary workspace root (root 0).
func TestMCPServer_MultiRoot_CreationFallbackToPrimary(t *testing.T) {
	client, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	dirA := t.TempDir()
	dirB := t.TempDir()

	t.Cleanup(func() {
		_ = os.Remove("table_a.table.md")
		_ = os.Remove("table_b.table.md")
	})

	client.AddRoots(
		&mcp.Root{URI: pathToURI(dirA), Name: "PrimaryRootA"},
		&mcp.Root{URI: pathToURI(dirB), Name: "SecondaryRootB"},
	)

	tableName := "fresh_table.table.md"
	t.Cleanup(func() {
		_ = os.Remove(tableName)
	})
	resInit, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":    tableName,
			"columns": []string{"id", "data"},
		},
	})
	if err != nil {
		t.Fatalf("rowlite_init protocol error: %v", err)
	}
	if resInit.IsError {
		t.Fatalf("rowlite_init failed: %s", resultText(resInit))
	}

	expectedInA := filepath.Join(dirA, tableName)
	if _, err := os.Stat(expectedInA); os.IsNotExist(err) {
		t.Errorf("expected new table to be created in primary root %q, but not found", expectedInA)
	}

	unexpectedInB := filepath.Join(dirB, tableName)
	if _, err := os.Stat(unexpectedInB); !os.IsNotExist(err) {
		t.Errorf("expected secondary root %q to NOT contain new table", unexpectedInB)
	}
}

// TestMCPServer_RootsListChanged_DynamicUpdate verifies that notifications/roots/list_changed
// dynamically updates the workspace manager root cache.
func TestMCPServer_RootsListChanged_DynamicUpdate(t *testing.T) {
	client, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	dirA := t.TempDir()
	dirB := t.TempDir()

	t.Cleanup(func() {
		_ = os.Remove("table_a.table.md")
		_ = os.Remove("table_b.table.md")
	})

	// Initial configuration with root A
	client.AddRoots(&mcp.Root{URI: pathToURI(dirA), Name: "RootA"})

	// Create table in root A
	resA, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":    "table_a.table.md",
			"columns": []string{"id"},
		},
	})
	if err != nil || resA.IsError {
		t.Fatalf("failed to init table in root A: %v / %s", err, resultText(resA))
	}

	// Dynamically swap roots: remove A, add B
	client.RemoveRoots(pathToURI(dirA))
	client.AddRoots(&mcp.Root{URI: pathToURI(dirB), Name: "RootB"})

	// Create table in root B
	resB, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":    "table_b.table.md",
			"columns": []string{"id"},
		},
	})
	if err != nil || resB.IsError {
		t.Fatalf("failed to init table in root B: %v / %s", err, resultText(resB))
	}

	expectedInB := filepath.Join(dirB, "table_b.table.md")
	if _, err := os.Stat(expectedInB); os.IsNotExist(err) {
		t.Errorf("expected table_b to be created in updated root %q, but not found", expectedInB)
	}
}

// TestMCPServer_AbsolutePathBypass verifies that absolute paths function cleanly
// regardless of workspace root configuration (positive control).
func TestMCPServer_AbsolutePathBypass(t *testing.T) {
	_, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	tmpDir := t.TempDir()
	absPath := filepath.Join(tmpDir, "absolute_target.table.md")

	// 1. rowlite_init with absolute path (no roots configured on server)
	resInit, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":    absPath,
			"columns": []string{"id", "title"},
		},
	})
	if err != nil {
		t.Fatalf("rowlite_init protocol error: %v", err)
	}
	if resInit.IsError {
		t.Fatalf("rowlite_init failed with absolute path: %s", resultText(resInit))
	}
	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		t.Fatalf("expected absolute table file to exist at %q", absPath)
	}

	// 2. rowlite_append with absolute path
	resAppend, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_append",
		Arguments: map[string]any{
			"file": absPath,
			"row":  map[string]string{"id": "1", "title": "Bypass Test"},
		},
	})
	if err != nil {
		t.Fatalf("rowlite_append protocol error: %v", err)
	}
	if resAppend.IsError {
		t.Fatalf("rowlite_append failed: %s", resultText(resAppend))
	}

	// 3. rowlite_list with absolute path
	resList, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_list",
		Arguments: map[string]any{
			"file": absPath,
		},
	})
	if err != nil {
		t.Fatalf("rowlite_list protocol error: %v", err)
	}
	if resList.IsError {
		t.Fatalf("rowlite_list failed: %s", resultText(resList))
	}
	if !strings.Contains(resultText(resList), "Bypass Test") {
		t.Errorf("expected list output to contain row data, got:\n%s", resultText(resList))
	}
}

// TestMCPServer_CacheCanonicalization verifies that relative path and absolute path
// accesses share the same canonical cache entry in TableConfigCache without desynchronization.
func TestMCPServer_CacheCanonicalization(t *testing.T) {
	client, clientSession, cleanup := setupTestMCPSession(t)
	defer cleanup()
	ctx := context.Background()

	tmpDir := t.TempDir()
	client.AddRoots(&mcp.Root{URI: pathToURI(tmpDir), Name: "cache-workspace"})

	relPath := "cache_sync.table.md"
	absPath := filepath.Join(tmpDir, relPath)
	t.Cleanup(func() {
		_ = os.Remove(relPath)
	})

	// 1. Initialize via relative path
	resInit, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_init",
		Arguments: map[string]any{
			"file":    relPath,
			"columns": []string{"id", "counter"},
		},
	})
	if err != nil || resInit.IsError {
		t.Fatalf("init failed: %v / %s", err, resultText(resInit))
	}

	// 2. Append via relative path
	resAppend, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_append",
		Arguments: map[string]any{
			"file": relPath,
			"row":  map[string]string{"id": "1", "counter": "100"},
		},
	})
	if err != nil || resAppend.IsError {
		t.Fatalf("append failed: %v / %s", err, resultText(resAppend))
	}

	// 3. Read structure via absolute path
	resStruct, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_get_structure",
		Arguments: map[string]any{
			"file": absPath,
		},
	})
	if err != nil || resStruct.IsError {
		t.Fatalf("get_structure failed: %v / %s", err, resultText(resStruct))
	}
	if !strings.Contains(resultText(resStruct), "counter") {
		t.Errorf("expected structure output to contain column 'counter', got:\n%s", resultText(resStruct))
	}

	// 4. Update via relative path
	resUpdate, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_update",
		Arguments: map[string]any{
			"file":  relPath,
			"set":   map[string]any{"counter": 200},
			"where": []string{"id == 1"},
		},
	})
	if err != nil || resUpdate.IsError {
		t.Fatalf("update failed: %v / %s", err, resultText(resUpdate))
	}

	// 5. Read list via absolute path
	resList, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "rowlite_list",
		Arguments: map[string]any{
			"file": absPath,
		},
	})
	if err != nil || resList.IsError {
		t.Fatalf("list failed: %v / %s", err, resultText(resList))
	}
	if !strings.Contains(resultText(resList), "200") {
		t.Errorf("expected list to reflect updated value '200', got:\n%s", resultText(resList))
	}
}
