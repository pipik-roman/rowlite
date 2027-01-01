package cmd_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pipik-roman/rowlite/internal/cmd"
)

// createHeadTailTestTable creates an isolated test markdown table with numRows rows.
func createHeadTailTestTable(t *testing.T, numRows int) string {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "tasks.md")

	var sb strings.Builder
	sb.WriteString("| id | title | status |\n")
	sb.WriteString("| :--- | :--- | :--- |\n")
	for i := 0; i < numRows; i++ {
		sb.WriteString(fmt.Sprintf("| %d | Task %02d | Pending |\n", i, i))
	}

	if err := os.WriteFile(dbPath, []byte(sb.String()), 0644); err != nil {
		t.Fatalf("failed to write test table: %v", err)
	}
	return dbPath
}

// TestHeadTail_DefaultCount_List verifies that --head and --tail default to 10 rows when no count is passed.
func TestHeadTail_DefaultCount_List(t *testing.T) {
	t.Run("FlagBeforeFile_Head", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"--head", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list --head failed: %v", err)
		}

		out := buf.String()
		for i := 0; i < 10; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 10") {
			t.Errorf("expected output NOT to contain 'Task 10', but it was found: %s", out)
		}
	})

	t.Run("FlagBeforeFile_ShortH", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"-H", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list -H failed: %v", err)
		}

		out := buf.String()
		for i := 0; i < 10; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 10") {
			t.Errorf("expected output NOT to contain 'Task 10', but it was found: %s", out)
		}
	})

	t.Run("FlagAfterFile_Head", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{dbPath, "--head"})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list <file> --head failed: %v", err)
		}

		out := buf.String()
		for i := 0; i < 10; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 10") {
			t.Errorf("expected output NOT to contain 'Task 10', but it was found: %s", out)
		}
	})

	t.Run("FlagBeforeFile_Tail", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"--tail", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list --tail failed: %v", err)
		}

		out := buf.String()
		for i := 15; i < 25; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 14") {
			t.Errorf("expected output NOT to contain 'Task 14', but it was found: %s", out)
		}
	})

	t.Run("FlagBeforeFile_ShortT", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"-T", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list -T failed: %v", err)
		}

		out := buf.String()
		for i := 15; i < 25; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 14") {
			t.Errorf("expected output NOT to contain 'Task 14', but it was found: %s", out)
		}
	})

	t.Run("FlagAfterFile_Tail", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{dbPath, "--tail"})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list <file> --tail failed: %v", err)
		}

		out := buf.String()
		for i := 15; i < 25; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 14") {
			t.Errorf("expected output NOT to contain 'Task 14', but it was found: %s", out)
		}
	})

	t.Run("DualPartition_HeadAndTail", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"--head", "--tail", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list --head --tail failed: %v", err)
		}

		out := buf.String()
		for i := 0; i < 10; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		for i := 15; i < 25; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 10") || strings.Contains(out, "Task 14") {
			t.Errorf("expected output NOT to contain middle rows (Task 10..14), got: %s", out)
		}
	})
}

// TestHeadTail_DefaultCount_Count verifies count command with default head and tail (10 rows).
func TestHeadTail_DefaultCount_Count(t *testing.T) {
	t.Run("HeadDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		var buf bytes.Buffer
		countCmd.SetOut(&buf)
		countCmd.SetArgs([]string{"--head", dbPath})

		if err := countCmd.Execute(); err != nil {
			t.Fatalf("count --head failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "10" {
			t.Errorf("expected count 10, got: %s", buf.String())
		}
	})

	t.Run("ShortHDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		var buf bytes.Buffer
		countCmd.SetOut(&buf)
		countCmd.SetArgs([]string{"-H", dbPath})

		if err := countCmd.Execute(); err != nil {
			t.Fatalf("count -H failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "10" {
			t.Errorf("expected count 10, got: %s", buf.String())
		}
	})

	t.Run("TailDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		var buf bytes.Buffer
		countCmd.SetOut(&buf)
		countCmd.SetArgs([]string{"--tail", dbPath})

		if err := countCmd.Execute(); err != nil {
			t.Fatalf("count --tail failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "10" {
			t.Errorf("expected count 10, got: %s", buf.String())
		}
	})

	t.Run("ShortTDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		var buf bytes.Buffer
		countCmd.SetOut(&buf)
		countCmd.SetArgs([]string{"-T", dbPath})

		if err := countCmd.Execute(); err != nil {
			t.Fatalf("count -T failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "10" {
			t.Errorf("expected count 10, got: %s", buf.String())
		}
	})

	t.Run("DualPartitionDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		var buf bytes.Buffer
		countCmd.SetOut(&buf)
		countCmd.SetArgs([]string{"--head", "--tail", dbPath})

		if err := countCmd.Execute(); err != nil {
			t.Fatalf("count --head --tail failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "20" {
			t.Errorf("expected count 20, got: %s", buf.String())
		}
	})
}

// TestHeadTail_DefaultCount_Update verifies update command with default head and tail (10 rows).
func TestHeadTail_DefaultCount_Update(t *testing.T) {
	t.Run("HeadDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		updateCmd := silenceCmd(cmd.NewUpdateCmd())
		var buf bytes.Buffer
		updateCmd.SetOut(&buf)
		updateCmd.SetArgs([]string{"--head", dbPath, "--set", "status=Done", "--verbose"})

		if err := updateCmd.Execute(); err != nil {
			t.Fatalf("update --head failed: %v", err)
		}
		if !strings.Contains(buf.String(), "Successfully updated 10 row(s)") {
			t.Errorf("expected 'Successfully updated 10 row(s)', got: %s", buf.String())
		}

		// Verify on disk
		content, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("failed to read table: %v", err)
		}
		text := string(content)
		doneCount := strings.Count(text, "Done")
		if doneCount != 10 {
			t.Errorf("expected 10 rows updated to Done, found %d", doneCount)
		}
	})

	t.Run("TailDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		updateCmd := silenceCmd(cmd.NewUpdateCmd())
		var buf bytes.Buffer
		updateCmd.SetOut(&buf)
		updateCmd.SetArgs([]string{"--tail", dbPath, "--set", "status=Done", "--verbose"})

		if err := updateCmd.Execute(); err != nil {
			t.Fatalf("update --tail failed: %v", err)
		}
		if !strings.Contains(buf.String(), "Successfully updated 10 row(s)") {
			t.Errorf("expected 'Successfully updated 10 row(s)', got: %s", buf.String())
		}

		// Verify on disk
		content, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("failed to read table: %v", err)
		}
		text := string(content)
		doneCount := strings.Count(text, "Done")
		if doneCount != 10 {
			t.Errorf("expected 10 rows updated to Done, found %d", doneCount)
		}
	})
}

// TestHeadTail_DefaultCount_Delete verifies delete command with default head and tail (10 rows).
func TestHeadTail_DefaultCount_Delete(t *testing.T) {
	t.Run("TailDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		delCmd := silenceCmd(cmd.NewDeleteCmd())
		var buf bytes.Buffer
		delCmd.SetOut(&buf)
		delCmd.SetArgs([]string{"--tail", dbPath, "--verbose"})

		if err := delCmd.Execute(); err != nil {
			t.Fatalf("delete --tail failed: %v", err)
		}
		if !strings.Contains(buf.String(), "Successfully deleted 10 row(s)") {
			t.Errorf("expected 'Successfully deleted 10 row(s)', got: %s", buf.String())
		}

		// Verify remaining rows = 15 (Task 00..14)
		content, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("failed to read table: %v", err)
		}
		text := string(content)
		if strings.Contains(text, "Task 15") || strings.Contains(text, "Task 24") {
			t.Errorf("expected tail rows (15..24) to be deleted, but found them in: %s", text)
		}
		if !strings.Contains(text, "Task 00") || !strings.Contains(text, "Task 14") {
			t.Errorf("expected head rows (00..14) to remain, but missing from: %s", text)
		}
	})

	t.Run("HeadDefault", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		delCmd := silenceCmd(cmd.NewDeleteCmd())
		var buf bytes.Buffer
		delCmd.SetOut(&buf)
		delCmd.SetArgs([]string{"--head", dbPath, "--verbose"})

		if err := delCmd.Execute(); err != nil {
			t.Fatalf("delete --head failed: %v", err)
		}
		if !strings.Contains(buf.String(), "Successfully deleted 10 row(s)") {
			t.Errorf("expected 'Successfully deleted 10 row(s)', got: %s", buf.String())
		}

		// Verify remaining rows = 15 (Task 10..24)
		content, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("failed to read table: %v", err)
		}
		text := string(content)
		if strings.Contains(text, "Task 00") || strings.Contains(text, "Task 09") {
			t.Errorf("expected head rows (00..09) to be deleted, but found them in: %s", text)
		}
		if !strings.Contains(text, "Task 10") || !strings.Contains(text, "Task 24") {
			t.Errorf("expected tail rows (10..24) to remain, but missing from: %s", text)
		}
	})
}

// TestHeadTail_ExplicitEqualsSyntax verifies standard equals syntax for custom counts.
func TestHeadTail_ExplicitEqualsSyntax(t *testing.T) {
	t.Run("List_HeadEquals5", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"--head=5", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list --head=5 failed: %v", err)
		}
		out := buf.String()
		for i := 0; i < 5; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 05") {
			t.Errorf("expected output NOT to contain 'Task 05', but it was found: %s", out)
		}
	})

	t.Run("List_ShortHEquals5", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"-H=5", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list -H=5 failed: %v", err)
		}
		out := buf.String()
		for i := 0; i < 5; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 05") {
			t.Errorf("expected output NOT to contain 'Task 05', but it was found: %s", out)
		}
	})

	t.Run("List_TailEquals3", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"--tail=3", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list --tail=3 failed: %v", err)
		}
		out := buf.String()
		for i := 22; i < 25; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 21") {
			t.Errorf("expected output NOT to contain 'Task 21', but it was found: %s", out)
		}
	})

	t.Run("List_ShortTEquals3", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{"-T=3", dbPath})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("list -T=3 failed: %v", err)
		}
		out := buf.String()
		for i := 22; i < 25; i++ {
			expected := fmt.Sprintf("Task %02d", i)
			if !strings.Contains(out, expected) {
				t.Errorf("expected output to contain %q, but was missing: %s", expected, out)
			}
		}
		if strings.Contains(out, "Task 21") {
			t.Errorf("expected output NOT to contain 'Task 21', but it was found: %s", out)
		}
	})

	t.Run("Count_HeadEquals4", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		var buf bytes.Buffer
		countCmd.SetOut(&buf)
		countCmd.SetArgs([]string{"--head=4", dbPath})

		if err := countCmd.Execute(); err != nil {
			t.Fatalf("count --head=4 failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "4" {
			t.Errorf("expected count 4, got: %s", buf.String())
		}
	})

	t.Run("Count_TailEquals2", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		var buf bytes.Buffer
		countCmd.SetOut(&buf)
		countCmd.SetArgs([]string{"-T=2", dbPath})

		if err := countCmd.Execute(); err != nil {
			t.Fatalf("count -T=2 failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "2" {
			t.Errorf("expected count 2, got: %s", buf.String())
		}
	})

	t.Run("Update_HeadEquals2", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		updateCmd := silenceCmd(cmd.NewUpdateCmd())
		var buf bytes.Buffer
		updateCmd.SetOut(&buf)
		updateCmd.SetArgs([]string{"--head=2", dbPath, "--set", "status=Done", "--verbose"})

		if err := updateCmd.Execute(); err != nil {
			t.Fatalf("update --head=2 failed: %v", err)
		}
		if !strings.Contains(buf.String(), "Successfully updated 2 row(s)") {
			t.Errorf("expected 'Successfully updated 2 row(s)', got: %s", buf.String())
		}
	})

	t.Run("Delete_TailEquals2", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		delCmd := silenceCmd(cmd.NewDeleteCmd())
		var buf bytes.Buffer
		delCmd.SetOut(&buf)
		delCmd.SetArgs([]string{"--tail=2", dbPath, "--verbose"})

		if err := delCmd.Execute(); err != nil {
			t.Fatalf("delete --tail=2 failed: %v", err)
		}
		if !strings.Contains(buf.String(), "Successfully deleted 2 row(s)") {
			t.Errorf("expected 'Successfully deleted 2 row(s)', got: %s", buf.String())
		}
	})
}

// TestHeadTail_SpaceSeparatedDiagnostic_List verifies fail-fast diagnostic error on space-separated head/tail counts.
func TestHeadTail_SpaceSeparatedDiagnostic_List(t *testing.T) {
	t.Run("LongHead_Space", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--head", "5", dbPath})

		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected diagnostic error for space-separated '--head 5', but command succeeded")
		}
		if !strings.Contains(err.Error(), "requires '=' syntax") {
			t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", err)
		}
	})

	t.Run("ShortH_Space", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"-H", "5", dbPath})

		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected diagnostic error for space-separated '-H 5', but command succeeded")
		}
		if !strings.Contains(err.Error(), "requires '=' syntax") {
			t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", err)
		}
	})

	t.Run("LongTail_Space", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--tail", "3", dbPath})

		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected diagnostic error for space-separated '--tail 3', but command succeeded")
		}
		if !strings.Contains(err.Error(), "requires '=' syntax") {
			t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", err)
		}
	})

	t.Run("ShortT_Space", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"-T", "3", dbPath})

		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected diagnostic error for space-separated '-T 3', but command succeeded")
		}
		if !strings.Contains(err.Error(), "requires '=' syntax") {
			t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", err)
		}
	})

	t.Run("Both_Space", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--head", "5", "--tail", "3", dbPath})

		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected diagnostic error for space-separated '--head 5 --tail 3', but command succeeded")
		}
		if !strings.Contains(err.Error(), "requires '=' syntax") {
			t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", err)
		}
	})
}

// TestHeadTail_SpaceSeparatedDiagnostic_Count verifies fail-fast diagnostic error on count command.
func TestHeadTail_SpaceSeparatedDiagnostic_Count(t *testing.T) {
	t.Run("HeadSpace", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		countCmd.SetArgs([]string{"--head", "5", dbPath})

		err := countCmd.Execute()
		if err == nil {
			t.Fatalf("expected diagnostic error for count '--head 5', but command succeeded")
		}
		if !strings.Contains(err.Error(), "requires '=' syntax") {
			t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", err)
		}
	})

	t.Run("TailSpace", func(t *testing.T) {
		dbPath := createHeadTailTestTable(t, 25)
		countCmd := silenceCmd(cmd.NewCountCmd())
		countCmd.SetArgs([]string{"--tail", "3", dbPath})

		err := countCmd.Execute()
		if err == nil {
			t.Fatalf("expected diagnostic error for count '--tail 3', but command succeeded")
		}
		if !strings.Contains(err.Error(), "requires '=' syntax") {
			t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", err)
		}
	})
}

// TestHeadTail_SpaceSeparatedDiagnostic_Update_Safety verifies update fails fast and NEVER modifies file or misinterprets argument.
func TestHeadTail_SpaceSeparatedDiagnostic_Update_Safety(t *testing.T) {
	dbPath := createHeadTailTestTable(t, 25)
	initialBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("failed to read initial table: %v", err)
	}

	updateCmd := silenceCmd(cmd.NewUpdateCmd())
	updateCmd.SetArgs([]string{"--head", "5", dbPath, "--set", "status=Done"})

	execErr := updateCmd.Execute()
	if execErr == nil {
		t.Fatalf("expected diagnostic error for update '--head 5', but command succeeded")
	}
	if !strings.Contains(execErr.Error(), "requires '=' syntax") {
		t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", execErr)
	}

	// Safety check 1: Target table was NOT modified
	afterBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("failed to read table after aborted update: %v", err)
	}
	if string(initialBytes) != string(afterBytes) {
		t.Errorf("safety violation: target file was modified despite diagnostic guard failure")
	}

	// Safety check 2: No rogue file named "5" or "5.md" created
	if _, err := os.Stat("5"); !os.IsNotExist(err) {
		t.Errorf("safety violation: rogue file '5' was created in working directory")
		_ = os.Remove("5")
	}
	tmpDir := filepath.Dir(dbPath)
	if _, err := os.Stat(filepath.Join(tmpDir, "5")); !os.IsNotExist(err) {
		t.Errorf("safety violation: rogue file '5' was created in tmp directory")
	}
}

// TestHeadTail_SpaceSeparatedDiagnostic_Delete verifies delete fails fast and NEVER modifies table.
func TestHeadTail_SpaceSeparatedDiagnostic_Delete(t *testing.T) {
	dbPath := createHeadTailTestTable(t, 25)
	initialBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("failed to read initial table: %v", err)
	}

	delCmd := silenceCmd(cmd.NewDeleteCmd())
	delCmd.SetArgs([]string{"--tail", "5", dbPath})

	execErr := delCmd.Execute()
	if execErr == nil {
		t.Fatalf("expected diagnostic error for delete '--tail 5', but command succeeded")
	}
	if !strings.Contains(execErr.Error(), "requires '=' syntax") {
		t.Errorf("expected error to mention \"requires '=' syntax\", got: %v", execErr)
	}

	// Safety check: Target table was NOT modified
	afterBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("failed to read table after aborted delete: %v", err)
	}
	if string(initialBytes) != string(afterBytes) {
		t.Errorf("safety violation: target file was modified despite diagnostic guard failure")
	}
}

// TestHeadTail_InvalidValues_Boundary verifies boundary conditions and invalid values.
func TestHeadTail_InvalidValues_Boundary(t *testing.T) {
	dbPath := createHeadTailTestTable(t, 25)

	t.Run("HeadZero", func(t *testing.T) {
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--head=0", dbPath})
		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected error for --head=0, but command succeeded")
		}
		if !strings.Contains(err.Error(), "head must be greater than 0") {
			t.Errorf("expected 'head must be greater than 0', got: %v", err)
		}
	})

	t.Run("HeadNegative", func(t *testing.T) {
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--head=-2", dbPath})
		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected error for --head=-2, but command succeeded")
		}
		if !strings.Contains(err.Error(), "head must be greater than 0") {
			t.Errorf("expected 'head must be greater than 0', got: %v", err)
		}
	})

	t.Run("TailZero", func(t *testing.T) {
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--tail=0", dbPath})
		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected error for --tail=0, but command succeeded")
		}
		if !strings.Contains(err.Error(), "tail must be greater than 0") {
			t.Errorf("expected 'tail must be greater than 0', got: %v", err)
		}
	})

	t.Run("TailNegative", func(t *testing.T) {
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--tail=-3", dbPath})
		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected error for --tail=-3, but command succeeded")
		}
		if !strings.Contains(err.Error(), "tail must be greater than 0") {
			t.Errorf("expected 'tail must be greater than 0', got: %v", err)
		}
	})

	t.Run("HeadInvalidString", func(t *testing.T) {
		listCmd := silenceCmd(cmd.NewListCmd())
		listCmd.SetArgs([]string{"--head=abc", dbPath})
		err := listCmd.Execute()
		if err == nil {
			t.Fatalf("expected error for --head=abc, but command succeeded")
		}
		if !strings.Contains(err.Error(), "invalid syntax") && !strings.Contains(err.Error(), "invalid argument") {
			t.Errorf("expected syntax/argument error, got: %v", err)
		}
	})
}
