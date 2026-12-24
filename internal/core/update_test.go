package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createTestTable(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	filePath := filepath.Join(dir, "table.md")
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to create test table: %v", err)
	}
	return filePath
}

func TestUpdateBasicWhere(t *testing.T) {
	content := `| id | name | status |
| --- | --- | --- |
| 1 | Alice | Pending |
| 2 | Bob | Pending |
| 3 | Charlie | Completed |
`
	filePath := createTestTable(t, content)

	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"status == Pending"},
		PositionalOptions{},
		map[string]string{"status": "Active"},
		"",
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 updated rows, got %d", count)
	}

	cfg, rows, err := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if err != nil {
		t.Fatalf("failed to parse updated table: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0][2] != "Active" || rows[1][2] != "Active" || rows[2][2] != "Completed" {
		t.Errorf("unexpected row statuses: %v, %v, %v", rows[0][2], rows[1][2], rows[2][2])
	}
	_ = cfg
}

func TestUpdateMultiColumnWithSnapshotIsolation(t *testing.T) {
	content := `| id | score | prev_score |
| --- | --- | --- |
| 1 | 100 | 0 |
| 2 | 200 | 0 |
`
	filePath := createTestTable(t, content)

	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == 1"},
		PositionalOptions{},
		map[string]string{"score": "150", "prev_score": "100"},
		"",
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 updated row, got %d", count)
	}

	_, rows, _ := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[0][1] != "150" || rows[0][2] != "100" {
		t.Errorf("expected score=150, prev_score=100, got score=%s, prev_score=%s", rows[0][1], rows[0][2])
	}
}

func TestUpdatePositionalSlicing(t *testing.T) {
	content := `| id | name | status |
| --- | --- | --- |
| 1 | Alice | Pending |
| 2 | Bob | Pending |
| 3 | Charlie | Pending |
| 4 | Dave | Pending |
| 5 | Eve | Pending |
`
	filePath := createTestTable(t, content)

	// Update first 2 matching rows (--head 2)
	h := 2
	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"status == Pending"},
		PositionalOptions{Head: &h},
		map[string]string{"status": "Processed"},
		"",
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 updated rows, got %d", count)
	}

	_, rows, _ := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[0][2] != "Processed" || rows[1][2] != "Processed" || rows[2][2] != "Pending" {
		t.Errorf("unexpected row statuses after head update: %v", rows)
	}

	// Update last row (--index -1)
	count, err = UpdateWithOptions(
		context.Background(),
		filePath,
		nil,
		PositionalOptions{Index: "-1"},
		map[string]string{"status": "LastRow"},
		"",
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 updated row, got %d", count)
	}

	_, rows, _ = ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[4][2] != "LastRow" {
		t.Errorf("expected last row status=LastRow, got %s", rows[4][2])
	}
}

func TestUpdateEditAuditAutoTimestamp(t *testing.T) {
	content := `---
rowlite:
  audit:
    edit: "modified_at"
---
| id | name | modified_at |
| --- | --- | --- |
| 1 | Task A | 2026-01-01 00:00:00 |
| 2 | Task B | 2026-01-01 00:00:00 |
`
	filePath := createTestTable(t, content)

	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == 1"},
		PositionalOptions{},
		map[string]string{"name": "Task A (Done)"},
		"",
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 updated row, got %d", count)
	}

	_, rows, _ := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[0][2] == "2026-01-01 00:00:00" || rows[0][2] == "" {
		t.Errorf("expected modified_at to be automatically updated, got %q", rows[0][2])
	}
	if rows[1][2] != "2026-01-01 00:00:00" {
		t.Errorf("expected row 2 modified_at to remain unchanged, got %q", rows[1][2])
	}
}

func TestUpdateUniqueConstraintCollision(t *testing.T) {
	content := `---
rowlite:
  unique: [email]
---
| id | email |
| --- | --- |
| 1 | alice@example.com |
| 2 | bob@example.com |
| 3 | charlie@example.com |
`
	filePath := createTestTable(t, content)

	// Attempt to update Bob's email to Alice's email (collision with existing row)
	_, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == 2"},
		PositionalOptions{},
		map[string]string{"email": "alice@example.com"},
		"",
		false,
		false,
	)
	if err == nil {
		t.Fatalf("expected duplicate key error, got nil")
	}
	if !strings.Contains(err.Error(), "duplicate key error") {
		t.Errorf("expected error message to contain 'duplicate key error', got %v", err)
	}

	// Verify table content remains untouched
	_, rows, _ := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[1][1] != "bob@example.com" {
		t.Errorf("expected Bob's email to remain untouched, got %s", rows[1][1])
	}
}

func TestUpdateUniqueEmptyKeyRejection(t *testing.T) {
	content := `---
rowlite:
  unique: [code]
---
| id | code |
| --- | --- |
| 1 | ABC |
`
	filePath := createTestTable(t, content)

	_, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == 1"},
		PositionalOptions{},
		map[string]string{"code": "   "},
		"",
		false,
		false,
	)
	if err == nil {
		t.Fatalf("expected empty unique key error, got nil")
	}
}

func TestUpdateSortColumnReSort(t *testing.T) {
	content := `---
rowlite:
  sort: "priority:asc"
---
| id | name | priority |
| --- | --- | --- |
| 1 | Low | 10 |
| 2 | Med | 20 |
| 3 | High | 30 |
`
	filePath := createTestTable(t, content)

	// Update High to priority 5 -> should shift to row 0
	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == 3"},
		PositionalOptions{},
		map[string]string{"priority": "5"},
		"",
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 updated row, got %d", count)
	}

	_, rows, _ := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[0][0] != "3" || rows[0][2] != "5" {
		t.Errorf("expected row with id 3 to be first after re-sort, got %v", rows[0])
	}
	if rows[1][0] != "1" || rows[2][0] != "2" {
		t.Errorf("unexpected row order after sort update: %v", rows)
	}
}

func TestUpdateJournalLogging(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "table.md")
	journalPath := filepath.Join(dir, "journal.log.md")

	content := `---
rowlite:
  unique: [id]
  journal_log: "` + strings.ReplaceAll(journalPath, `\`, `/`) + `"
---
| id | status |
| --- | --- |
| A1 | Pending |
`
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == A1"},
		PositionalOptions{},
		map[string]string{"status": "Done"},
		"",
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 updated row, got %d", count)
	}

	journalBytes, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("failed to read journal: %v", err)
	}
	journalStr := string(journalBytes)
	if !strings.Contains(journalStr, "UPDATE") || !strings.Contains(journalStr, "A1") || !strings.Contains(journalStr, "Done") {
		t.Errorf("expected journal to contain UPDATE record for A1 with status Done, got:\n%s", journalStr)
	}
}

func TestUpdateOptimisticConcurrencyControl(t *testing.T) {
	content := `| id | status |
| --- | --- |
| 1 | Open |
`
	filePath := createTestTable(t, content)

	etag, err := ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("failed to compute ETag: %v", err)
	}

	// 1. Success with matching ETag
	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == 1"},
		PositionalOptions{},
		map[string]string{"status": "In Progress"},
		etag,
		false,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error on matching ETag: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 updated row, got %d", count)
	}

	// 2. Failure with stale/mismatched ETag
	_, err = UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"id == 1"},
		PositionalOptions{},
		map[string]string{"status": "Closed"},
		etag, // Old stale ETag
		false,
		false,
	)
	if err == nil {
		t.Fatalf("expected precondition error on stale ETag, got nil")
	}
	var precondErr *PreconditionFailedError
	if !errors.As(err, &precondErr) {
		t.Errorf("expected PreconditionFailedError, got %T: %v", err, err)
	}
}

func TestUpdateConditionlessRequiresAll(t *testing.T) {
	content := `| id | status |
| --- | --- |
| 1 | Open |
| 2 | Open |
`
	filePath := createTestTable(t, content)

	// 1. Attempt conditionless update without allowAll -> should fail
	_, err := UpdateWithOptions(
		context.Background(),
		filePath,
		nil,
		PositionalOptions{},
		map[string]string{"status": "Closed"},
		"",
		false,
		false,
	)
	if err == nil {
		t.Fatalf("expected error for conditionless update without allowAll, got nil")
	}
	if !strings.Contains(err.Error(), "--all") {
		t.Errorf("expected error message to mention '--all', got: %v", err)
	}

	// Verify table is untouched
	_, rows, _ := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[0][1] != "Open" || rows[1][1] != "Open" {
		t.Errorf("table rows were modified despite error: %v", rows)
	}

	// 2. Conditionless update with allowAll=true -> should succeed
	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		nil,
		PositionalOptions{},
		map[string]string{"status": "Closed"},
		"",
		true,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error with allowAll=true: %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 rows updated, got %d", count)
	}

	_, rows, _ = ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[0][1] != "Closed" || rows[1][1] != "Closed" {
		t.Errorf("expected all rows to be updated to Closed: %v", rows)
	}
}

func TestUpdateDryRun(t *testing.T) {
	content := `| id | status |
| --- | --- |
| 1 | Open |
| 2 | Open |
| 3 | In Progress |
`
	filePath := createTestTable(t, content)

	count, err := UpdateWithOptions(
		context.Background(),
		filePath,
		[]string{"status == Open"},
		PositionalOptions{},
		map[string]string{"status": "Closed"},
		"",
		false,
		true, // dryRun = true
	)
	if err != nil {
		t.Fatalf("unexpected error during dry run: %v", err)
	}
	if count != 2 {
		t.Errorf("expected dry run count 2, got %d", count)
	}

	// Verify table on disk was NOT modified
	_, rows, _ := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
	if rows[0][1] != "Open" || rows[1][1] != "Open" {
		t.Errorf("table was modified during dry run: %v", rows)
	}
}

func TestParseSetExpressions(t *testing.T) {
	res, err := ParseSetExpressions([]string{"status=active", "priority=high, count=10"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res["status"] != "active" || res["priority"] != "high" || res["count"] != "10" {
		t.Errorf("unexpected parsed assignments: %v", res)
	}

	_, err = ParseSetExpressions([]string{"invalid_no_equals"})
	if err == nil {
		t.Errorf("expected error for invalid expression without equals")
	}
}

func TestUpdateWithOptions_RequiredConstraints(t *testing.T) {
	content := `---
rowlite:
  required: [task]
---
| id | task | status |
| --- | --- | --- |
| 1 | Original task | TODO |
| 2 |  | TODO |
`

	t.Run("positive control - update required column to valid value", func(t *testing.T) {
		filePath := createTestTable(t, content)
		count, err := UpdateWithOptions(
			context.Background(),
			filePath,
			[]string{"id == 1"},
			PositionalOptions{},
			map[string]string{"task": "Updated task"},
			"",
			false,
			false,
		)
		if err != nil {
			t.Fatalf("unexpected error updating required column: %v", err)
		}
		if count != 1 {
			t.Errorf("expected 1 updated row, got %d", count)
		}

		_, rows, err := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
		if err != nil {
			t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
		}
		if rows[0][1] != "Updated task" {
			t.Errorf("expected task to be 'Updated task', got %q", rows[0][1])
		}
	})

	t.Run("positive control - update unconstrained column", func(t *testing.T) {
		filePath := createTestTable(t, content)
		count, err := UpdateWithOptions(
			context.Background(),
			filePath,
			[]string{"id == 1"},
			PositionalOptions{},
			map[string]string{"status": "DONE"},
			"",
			false,
			false,
		)
		if err != nil {
			t.Fatalf("unexpected error updating unconstrained column: %v", err)
		}
		if count != 1 {
			t.Errorf("expected 1 updated row, got %d", count)
		}
	})

	t.Run("negative control - setting required column to empty string", func(t *testing.T) {
		filePath := createTestTable(t, content)
		_, err := UpdateWithOptions(
			context.Background(),
			filePath,
			[]string{"id == 1"},
			PositionalOptions{},
			map[string]string{"task": ""},
			"",
			false,
			false,
		)
		if err == nil {
			t.Fatalf("expected constraint violation error when setting required column to empty string, got nil")
		}
		if !strings.Contains(err.Error(), "cannot be set to empty") || !strings.Contains(err.Error(), "task") {
			t.Errorf("expected error containing 'cannot be set to empty' and 'task', got: %v", err)
		}
	})

	t.Run("negative control - setting required column to whitespace", func(t *testing.T) {
		filePath := createTestTable(t, content)
		_, err := UpdateWithOptions(
			context.Background(),
			filePath,
			[]string{"id == 1"},
			PositionalOptions{},
			map[string]string{"task": "   \t  "},
			"",
			false,
			false,
		)
		if err == nil {
			t.Fatalf("expected constraint violation error when setting required column to whitespace, got nil")
		}
		if !strings.Contains(err.Error(), "cannot be set to empty") {
			t.Errorf("expected error containing 'cannot be set to empty', got: %v", err)
		}
	})

	t.Run("negative control - dryRun fails fast on required column violation", func(t *testing.T) {
		filePath := createTestTable(t, content)
		_, err := UpdateWithOptions(
			context.Background(),
			filePath,
			[]string{"id == 1"},
			PositionalOptions{},
			map[string]string{"task": ""},
			"",
			false,
			true, // dryRun = true
		)
		if err == nil {
			t.Fatalf("expected dryRun to fail fast on required column violation, got nil")
		}
		if !strings.Contains(err.Error(), "cannot be set to empty") {
			t.Errorf("expected error containing 'cannot be set to empty', got: %v", err)
		}
	})

	t.Run("legacy data compatibility - updating other columns preserves legacy blank required values", func(t *testing.T) {
		filePath := createTestTable(t, content)
		// Row 2 has empty task, but we are updating only status
		count, err := UpdateWithOptions(
			context.Background(),
			filePath,
			[]string{"id == 2"},
			PositionalOptions{},
			map[string]string{"status": "IN_PROGRESS"},
			"",
			false,
			false,
		)
		if err != nil {
			t.Fatalf("expected updating unconstrained column on legacy blank row to succeed, got: %v", err)
		}
		if count != 1 {
			t.Errorf("expected 1 row updated, got %d", count)
		}

		_, rows, err := ParseFrontmatterAndContent(context.Background(), filePath, ContentModeAll)
		if err != nil {
			t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
		}
		if rows[1][2] != "IN_PROGRESS" {
			t.Errorf("expected status 'IN_PROGRESS', got %q", rows[1][2])
		}
	})
}

func TestParseUpdateData_Primitives(t *testing.T) {
	// Verify JSON with numbers, booleans, and null
	input := `{"reactions": 4, "active": false, "cleared": null}`
	res, err := ParseUpdateData(input)
	if err != nil {
		t.Fatalf("ParseUpdateData failed: %v", err)
	}
	if res["reactions"] != "4" {
		t.Errorf("expected reactions='4', got %q", res["reactions"])
	}
	if res["active"] != "false" {
		t.Errorf("expected active='false', got %q", res["active"])
	}
	// Critical bug fix: cleared must be empty string "", NOT "<nil>"
	if res["cleared"] != "" {
		t.Errorf("expected cleared='', got %q (must not be '<nil>')", res["cleared"])
	}
}

func TestParseUpdateData_NumericPrecision(t *testing.T) {
	// Verify large 64-bit integer (> 2^53 - 1) and large float (no scientific notation)
	input := `{"big": 9007199254740993, "million": 1000000.0}`
	res, err := ParseUpdateData(input)
	if err != nil {
		t.Fatalf("ParseUpdateData failed: %v", err)
	}
	if res["big"] != "9007199254740993" {
		t.Errorf("expected big='9007199254740993', got %q", res["big"])
	}
	if res["million"] != "1000000" {
		t.Errorf("expected million='1000000', got %q (must not be '1e+06')", res["million"])
	}
}

func TestParseUpdateData_KeyValueFallback(t *testing.T) {
	res, err := ParseUpdateData("status=active,priority=high")
	if err != nil {
		t.Fatalf("ParseUpdateData key-value fallback failed: %v", err)
	}
	if res["status"] != "active" || res["priority"] != "high" {
		t.Errorf("unexpected key-value fallback result: %+v", res)
	}
}

func TestUpdateWithOptions_RelativeJournalPath(t *testing.T) {
	tmpDir := t.TempDir()
	subfolder := filepath.Join(tmpDir, "subfolder")
	if err := os.MkdirAll(subfolder, 0755); err != nil {
		t.Fatalf("failed to create subfolder: %v", err)
	}

	tablePath := filepath.Join(subfolder, "users.table.md")
	initialContent := `---
rowlite:
  unique: [id]
  journal_log: _journal/update.log
---
| id | name | status |
| --- | --- | --- |
| 1 | Alice | pending |
`
	if err := os.WriteFile(tablePath, []byte(initialContent), 0644); err != nil {
		t.Fatalf("failed to write initial table: %v", err)
	}

	ctx := context.Background()
	cnt, err := UpdateWithOptions(ctx, tablePath, []string{"id == 1"}, PositionalOptions{}, map[string]string{
		"status": "active",
	}, "", false, false)
	if err != nil {
		t.Fatalf("UpdateWithOptions failed: %v", err)
	}
	if cnt != 1 {
		t.Errorf("expected 1 updated row, got %d", cnt)
	}

	expectedJournal := filepath.Join(subfolder, "_journal", "update.log")
	data, err := os.ReadFile(expectedJournal)
	if err != nil {
		t.Fatalf("expected journal at %s, but read failed: %v", expectedJournal, err)
	}
	if !strings.Contains(string(data), "| UPDATE | 1 |") {
		t.Errorf("expected UPDATE record in journal, got: %s", string(data))
	}
}
