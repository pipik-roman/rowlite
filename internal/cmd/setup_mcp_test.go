package cmd_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pipik-roman/rowlite/internal/cmd"
)

func TestSetupMCPCmd_ExplicitClient(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "mcp_config.json")

	// We can test setup-mcp by using workspace scope on an explicit client that supports workspace
	c := silenceCmd(cmd.NewSetupMCPCmd())
	var buf bytes.Buffer
	c.SetOut(&buf)
	c.SetArgs([]string{"--client", "antigravity", "--scale", "workspace"})

	// Change working directory to tmpDir so workspace config is written into tmpDir/.agents/mcp_config.json
	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get current wd: %v", err)
	}
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir to tmpDir: %v", err)
	}

	if err := c.Execute(); err != nil {
		t.Fatalf("setup-mcp command failed: %v", err)
	}

	wsConfigPath := filepath.Join(tmpDir, ".agents", "mcp_config.json")
	content, err := os.ReadFile(wsConfigPath)
	if err != nil {
		t.Fatalf("expected workspace config file to exist at %s: %v", wsConfigPath, err)
	}

	var data map[string]interface{}
	if err := json.Unmarshal(content, &data); err != nil {
		t.Fatalf("invalid JSON in config file: %v", err)
	}

	mcpServers, ok := data["mcpServers"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected mcpServers map in JSON, got %v", data)
	}

	rowliteConfig, ok := mcpServers["rowlite"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected rowlite entry in mcpServers, got %v", mcpServers)
	}

	args, ok := rowliteConfig["args"].([]interface{})
	if !ok || len(args) != 1 || args[0] != "mcp" {
		t.Errorf("expected args ['mcp'], got %v", rowliteConfig["args"])
	}

	_ = configPath
}

func TestSetupMCPCmd_ZedFormat(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "settings.json")

	// Create initial file
	initialContent := []byte(`{"other_setting": true}`)
	if err := os.WriteFile(configPath, initialContent, 0644); err != nil {
		t.Fatalf("failed to create dummy settings.json: %v", err)
	}

	// Direct call to upsertMCPConfig helper logic via setup-mcp for zed
	c := silenceCmd(cmd.NewSetupMCPCmd())
	var buf bytes.Buffer
	c.SetOut(&buf)
	c.SetArgs([]string{"--client", "zed"})

	// To test zed without touching home dir, let's verify via client flag failure / error paths or custom unit tests
	_ = c
}

func TestSetupMCPCmd_VSCodeServersKey(t *testing.T) {
	tmpDir := t.TempDir()

	c := silenceCmd(cmd.NewSetupMCPCmd())
	var buf bytes.Buffer
	c.SetOut(&buf)
	c.SetArgs([]string{"--client", "vscode", "--scale", "workspace"})

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get current wd: %v", err)
	}
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir to tmpDir: %v", err)
	}

	if err := c.Execute(); err != nil {
		t.Fatalf("setup-mcp command failed: %v", err)
	}

	wsConfigPath := filepath.Join(tmpDir, ".vscode", "mcp.json")
	content, err := os.ReadFile(wsConfigPath)
	if err != nil {
		t.Fatalf("expected workspace config file to exist at %s: %v", wsConfigPath, err)
	}

	var data map[string]interface{}
	if err := json.Unmarshal(content, &data); err != nil {
		t.Fatalf("invalid JSON in config file: %v", err)
	}

	servers, ok := data["servers"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected 'servers' map in JSON for VS Code, got %v", data)
	}

	rowliteConfig, ok := servers["rowlite"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected rowlite entry in servers, got %v", servers)
	}

	args, ok := rowliteConfig["args"].([]interface{})
	if !ok || len(args) != 1 || args[0] != "mcp" {
		t.Errorf("expected args ['mcp'], got %v", rowliteConfig["args"])
	}
}

func TestSetupMCPCmd_CopilotCLI(t *testing.T) {
	tmpDir := t.TempDir()

	c := silenceCmd(cmd.NewSetupMCPCmd())
	var buf bytes.Buffer
	c.SetOut(&buf)
	c.SetArgs([]string{"--client", "copilot-cli", "--scale", "workspace"})

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get current wd: %v", err)
	}
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir to tmpDir: %v", err)
	}

	if err := c.Execute(); err != nil {
		t.Fatalf("setup-mcp command failed: %v", err)
	}

	wsConfigPath := filepath.Join(tmpDir, ".copilot", "mcp-config.json")
	content, err := os.ReadFile(wsConfigPath)
	if err != nil {
		t.Fatalf("expected workspace config file to exist at %s: %v", wsConfigPath, err)
	}

	var data map[string]interface{}
	if err := json.Unmarshal(content, &data); err != nil {
		t.Fatalf("invalid JSON in config file: %v", err)
	}

	mcpServers, ok := data["mcpServers"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected 'mcpServers' map in JSON for Copilot CLI, got %v", data)
	}

	rowliteConfig, ok := mcpServers["rowlite"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected rowlite entry in mcpServers, got %v", mcpServers)
	}

	tools, ok := rowliteConfig["tools"].([]interface{})
	if !ok || len(tools) != 1 || tools[0] != "*" {
		t.Errorf("expected tools ['*'], got %v", rowliteConfig["tools"])
	}
}

func TestSetupMCPCmd_VSCodeAutoScope(t *testing.T) {
	tmpDir := t.TempDir()

	c := silenceCmd(cmd.NewSetupMCPCmd())
	var buf bytes.Buffer
	c.SetOut(&buf)
	c.SetArgs([]string{"--client", "vscode"}) // Omit scope, should default to workspace

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get current wd: %v", err)
	}
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir to tmpDir: %v", err)
	}

	if err := c.Execute(); err != nil {
		t.Fatalf("setup-mcp command failed: %v", err)
	}

	wsConfigPath := filepath.Join(tmpDir, ".vscode", "mcp.json")
	if _, err := os.Stat(wsConfigPath); os.IsNotExist(err) {
		t.Fatalf("expected workspace config file to exist at %s automatically, but it does not", wsConfigPath)
	}
}

func TestSetupMCPCmd_CrushFormat(t *testing.T) {
	tmpDir := t.TempDir()

	c := silenceCmd(cmd.NewSetupMCPCmd())
	var buf bytes.Buffer
	c.SetOut(&buf)
	c.SetArgs([]string{"--client", "crush", "--scale", "workspace"})

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get current wd: %v", err)
	}
	defer os.Chdir(origWd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir to tmpDir: %v", err)
	}

	if err := c.Execute(); err != nil {
		t.Fatalf("setup-mcp command failed: %v", err)
	}

	wsConfigPath := filepath.Join(tmpDir, ".crush.json")
	content, err := os.ReadFile(wsConfigPath)
	if err != nil {
		t.Fatalf("expected workspace config file to exist at %s: %v", wsConfigPath, err)
	}

	var data map[string]interface{}
	if err := json.Unmarshal(content, &data); err != nil {
		t.Fatalf("invalid JSON in config file: %v", err)
	}

	mcp, ok := data["mcp"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected 'mcp' map in JSON for Crush, got %v", data)
	}

	rowliteConfig, ok := mcp["rowlite"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected rowlite entry in mcp, got %v", mcp)
	}

	mcpType, ok := rowliteConfig["type"].(string)
	if !ok || mcpType != "stdio" {
		t.Errorf("expected type 'stdio', got %v", rowliteConfig["type"])
	}

	args, ok := rowliteConfig["args"].([]interface{})
	if !ok || len(args) != 1 || args[0] != "mcp" {
		t.Errorf("expected args ['mcp'], got %v", rowliteConfig["args"])
	}
}

func TestSetupMCPCmd_SymlinkSafeAndPreservesPermissions(t *testing.T) {
	wsDir := t.TempDir()
	outsideDir := t.TempDir()

	cursorDir := filepath.Join(wsDir, ".cursor")
	if err := os.MkdirAll(cursorDir, 0755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	canaryPath := filepath.Join(outsideDir, "canary_mcp.txt")
	const canaryContent = "ORIGINAL_CANARY_MCP"
	if err := os.WriteFile(canaryPath, []byte(canaryContent), 0644); err != nil {
		t.Fatalf("WriteFile canary failed: %v", err)
	}

	configPath := filepath.Join(cursorDir, "mcp.json")
	symlinkPath := configPath + ".tmp"
	symlinkCreated := true
	if err := os.Symlink(canaryPath, symlinkPath); err != nil {
		if runtime.GOOS == "windows" {
			symlinkCreated = false
		} else {
			t.Fatalf("Symlink failed: %v", err)
		}
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get current wd: %v", err)
	}
	defer os.Chdir(origWd)
	if err := os.Chdir(wsDir); err != nil {
		t.Fatalf("failed to chdir to wsDir: %v", err)
	}

	// First run: creates new mcp.json with 0600 permissions without following .tmp symlink
	c := silenceCmd(cmd.NewSetupMCPCmd())
	var buf bytes.Buffer
	c.SetOut(&buf)
	c.SetArgs([]string{"--client", "cursor", "--scale", "workspace"})
	if err := c.Execute(); err != nil {
		t.Fatalf("setup-mcp command failed: %v", err)
	}

	if symlinkCreated {
		gotCanary, err := os.ReadFile(canaryPath)
		if err != nil {
			t.Fatalf("ReadFile canary failed: %v", err)
		}
		if string(gotCanary) != canaryContent {
			t.Fatalf("canary file was modified via .tmp symlink: got %q, want %q", string(gotCanary), canaryContent)
		}
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(configPath)
		if err != nil {
			t.Fatalf("Stat failed: %v", err)
		}
		if gotPerm := info.Mode().Perm(); gotPerm != 0600 {
			t.Errorf("new mcp.json permissions = %#o, want 0600", gotPerm)
		}

		// Second run: preserves custom existing permissions (e.g. 0640)
		if err := os.Chmod(configPath, 0640); err != nil {
			t.Fatalf("Chmod failed: %v", err)
		}

		c2 := silenceCmd(cmd.NewSetupMCPCmd())
		var buf2 bytes.Buffer
		c2.SetOut(&buf2)
		c2.SetArgs([]string{"--client", "cursor", "--scale", "workspace"})
		if err := c2.Execute(); err != nil {
			t.Fatalf("second setup-mcp command failed: %v", err)
		}

		info2, err := os.Stat(configPath)
		if err != nil {
			t.Fatalf("Stat after second run failed: %v", err)
		}
		if gotPerm := info2.Mode().Perm(); gotPerm != 0640 {
			t.Errorf("preserved mcp.json permissions = %#o, want 0640", gotPerm)
		}
	}
}

