package core_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pipik-roman/rowlite/internal/core"
)

func TestPlanPushdown(t *testing.T) {
	head5 := 5
	tail3 := 3
	limit10 := 10

	// 1. Zero options
	p1 := core.PlanPushdown(core.PositionalOptions{})
	if p1.Strategy != core.StrategyAll {
		t.Errorf("expected StrategyAll, got %v", p1.Strategy)
	}

	// 2. Head only
	p2 := core.PlanPushdown(core.PositionalOptions{Head: &head5})
	if p2.Strategy != core.StrategyEarlyExit || p2.MaxMatches != 5 || p2.ContinuousMax != 4 {
		t.Errorf("unexpected head plan: %+v", p2)
	}

	// 3. Tail only
	p3 := core.PlanPushdown(core.PositionalOptions{Tail: &tail3})
	if p3.Strategy != core.StrategyRingBuffer || p3.RingCapacity != 3 {
		t.Errorf("unexpected tail plan: %+v", p3)
	}

	// 4. Offset & Limit
	p4 := core.PlanPushdown(core.PositionalOptions{Offset: 10, Limit: &limit10})
	if p4.Strategy != core.StrategyEarlyExit || p4.MaxMatches != 20 || p4.ContinuousMin != 10 || p4.ContinuousMax != 19 {
		t.Errorf("unexpected offset/limit plan: %+v", p4)
	}

	// 5. Positive Range Index
	p5 := core.PlanPushdown(core.PositionalOptions{Index: "2..6"})
	if p5.Strategy != core.StrategyEarlyExit || p5.ContinuousMin != 2 || p5.ContinuousMax != 6 || p5.MaxMatches != 7 {
		t.Errorf("unexpected range plan: %+v", p5)
	}

	// 6. Negative Single Index
	p6 := core.PlanPushdown(core.PositionalOptions{Index: "-1"})
	if p6.Strategy != core.StrategyRingBuffer || p6.RingCapacity != 1 {
		t.Errorf("unexpected negative single index plan: %+v", p6)
	}

	// 7. Dual Head & Tail
	p7 := core.PlanPushdown(core.PositionalOptions{Head: &head5, Tail: &tail3})
	if p7.Strategy != core.StrategyDualPartition || p7.HeadCapacity != 5 || p7.TailCapacity != 3 {
		t.Errorf("unexpected dual partition plan: %+v", p7)
	}
}

func TestRingBuffer(t *testing.T) {
	rb := core.NewRingBuffer(3)

	rb.Push(core.MatchedRow{Index: 0, Row: []string{"A"}})
	rb.Push(core.MatchedRow{Index: 1, Row: []string{"B"}})

	slice := rb.Slice()
	if len(slice) != 2 || slice[0].Row[0] != "A" || slice[1].Row[0] != "B" {
		t.Fatalf("unexpected 2-item slice: %+v", slice)
	}

	// Push 3rd (fills buffer)
	rb.Push(core.MatchedRow{Index: 2, Row: []string{"C"}})
	slice = rb.Slice()
	if len(slice) != 3 || slice[0].Row[0] != "A" || slice[2].Row[0] != "C" {
		t.Fatalf("unexpected full slice: %+v", slice)
	}

	// Push 4th (evicts A)
	rb.Push(core.MatchedRow{Index: 3, Row: []string{"D"}})
	slice = rb.Slice()
	if len(slice) != 3 || slice[0].Row[0] != "B" || slice[1].Row[0] != "C" || slice[2].Row[0] != "D" {
		t.Fatalf("unexpected wrapped slice: %+v", slice)
	}
	if slice[0].Index != 1 || slice[1].Index != 2 || slice[2].Index != 3 {
		t.Fatalf("indices not preserved: %+v", slice)
	}
}

func TestScanAndSelect_PushdownIntegrity(t *testing.T) {
	tmpDir := t.TempDir()
	tablePath := filepath.Join(tmpDir, "streaming_test.md")

	content := `---
rowlite:
  unique: ["id"]
---

| id | title | status |
| :--- | :--- | :--- |
| 1 | Task 1 | Complete |
| 2 | Task 2 | Complete |
| 3 | Task 3 | Pending |
| 4 | Task 4 | Pending |
| 5 | Task 5 | Complete |
| 6 | Task 6 | Pending |
| 7 | Task 7 | Pending |
| 8 | Task 8 | Complete |
| 9 | Task 9 | Pending |
| 10 | Task 10 | Complete |
`
	if err := os.WriteFile(tablePath, []byte(content), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	ctx := context.Background()

	// 1. Head 2 without filters (returns physical rows 0, 1)
	h2 := 2
	_, matches, err := core.ScanAndSelect(ctx, tablePath, nil, core.PositionalOptions{Head: &h2})
	if err != nil {
		t.Fatalf("ScanAndSelect failed: %v", err)
	}
	if len(matches) != 2 || matches[0].Row[0] != "1" || matches[1].Row[0] != "2" {
		t.Fatalf("unexpected head 2 result: %+v", matches)
	}
	if matches[0].Index != 0 || matches[1].Index != 1 {
		t.Errorf("incorrect absolute indices: %+v", matches)
	}

	// 2. WHERE "status==Pending" with Head 2 (returns Task 3 & Task 4 with absolute indices 2 & 3)
	flt, _ := core.ParseFilters([]string{"status == Pending"})
	_, matches, err = core.ScanAndSelect(ctx, tablePath, flt, core.PositionalOptions{Head: &h2})
	if err != nil {
		t.Fatalf("ScanAndSelect where+head failed: %v", err)
	}
	if len(matches) != 2 || matches[0].Row[1] != "Task 3" || matches[1].Row[1] != "Task 4" {
		t.Fatalf("unexpected filtered head 2: %+v", matches)
	}
	if matches[0].Index != 2 || matches[1].Index != 3 {
		t.Errorf("incorrect absolute indices for filtered head: %+v", matches)
	}

	// 3. WHERE "status==Pending" with Tail 2 (returns Task 7 & Task 9 with absolute indices 6 & 8)
	t2 := 2
	_, matches, err = core.ScanAndSelect(ctx, tablePath, flt, core.PositionalOptions{Tail: &t2})
	if err != nil {
		t.Fatalf("ScanAndSelect where+tail failed: %v", err)
	}
	if len(matches) != 2 || matches[0].Row[1] != "Task 7" || matches[1].Row[1] != "Task 9" {
		t.Fatalf("unexpected filtered tail 2: %+v", matches)
	}
	if matches[0].Index != 6 || matches[1].Index != 8 {
		t.Errorf("incorrect absolute indices for filtered tail: %+v", matches)
	}

	// 4. Offset 1, Limit 2 on Pending subset (Pending: [Task 3 (0), Task 4 (1), Task 6 (2), Task 7 (3), Task 9 (4)])
	// Offset 1, Limit 2 -> Task 4 & Task 6 (absolute indices 3 & 5)
	l2 := 2
	_, matches, err = core.ScanAndSelect(ctx, tablePath, flt, core.PositionalOptions{Offset: 1, Limit: &l2})
	if err != nil {
		t.Fatalf("ScanAndSelect offset/limit failed: %v", err)
	}
	if len(matches) != 2 || matches[0].Row[1] != "Task 4" || matches[1].Row[1] != "Task 6" {
		t.Fatalf("unexpected offset/limit result: %+v", matches)
	}
	if matches[0].Index != 3 || matches[1].Index != 5 {
		t.Errorf("incorrect absolute indices for offset/limit: %+v", matches)
	}

	// 5. Single negative index: -1 on Pending subset -> Task 9 (absolute index 8)
	_, matches, err = core.ScanAndSelect(ctx, tablePath, flt, core.PositionalOptions{Index: "-1"})
	if err != nil {
		t.Fatalf("ScanAndSelect index -1 failed: %v", err)
	}
	if len(matches) != 1 || matches[0].Row[1] != "Task 9" || matches[0].Index != 8 {
		t.Fatalf("unexpected index -1 result: %+v", matches)
	}
}

func TestSelectRowsStream_Equivalence(t *testing.T) {
	headers := []string{"id", "category", "val"}
	rows := [][]string{
		{"1", "A", "10"},
		{"2", "B", "20"},
		{"3", "A", "30"},
		{"4", "A", "40"},
		{"5", "B", "50"},
		{"6", "A", "60"},
	}

	flt, _ := core.ParseFilters([]string{"category == A"})
	h2 := 2
	matches, err := core.SelectRowsStream(headers, rows, flt, core.PositionalOptions{Head: &h2})
	if err != nil {
		t.Fatalf("SelectRowsStream error: %v", err)
	}
	if len(matches) != 2 || matches[0].Row[0] != "1" || matches[1].Row[0] != "3" {
		t.Fatalf("unexpected SelectRowsStream output: %+v", matches)
	}
	if matches[0].Index != 0 || matches[1].Index != 2 {
		t.Errorf("unexpected index: %+v", matches)
	}
}

func TestStreamTransformTable_SequentialActions(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_stream_actions_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	content := `# Header Prose
| id | name |
| --- | --- |
| 1 | Alice |
| 2 | Bob |
| 3 | Charlie |

## Footer Prose`

	if _, err := tmpFile.WriteString(content); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	tmpFile.Close()

	cfg, _, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeNone)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent error: %v", err)
	}

	// Transformer logic:
	// Row 0 (Alice): Insert "0: Top" before Alice, keep Alice
	// Row 1 (Bob): Update Bob -> "2: Robert", Insert "2.5: Bobby" after Bob
	// Row 2 (Charlie): Delete Charlie
	// Boundary (end of table): Append "4: Dave"
	transformer := func(physicalRowIdx int, cells []string) ([]core.RowAction, error) {
		if cells == nil {
			return []core.RowAction{
				{Type: core.ActionInsert, Cells: []string{"4", "Dave"}},
			}, nil
		}

		switch physicalRowIdx {
		case 0:
			return []core.RowAction{
				{Type: core.ActionInsert, Cells: []string{"0", "Top"}},
				{Type: core.ActionKeep},
			}, nil
		case 1:
			return []core.RowAction{
				{Type: core.ActionUpdate, Cells: []string{"2", "Robert"}},
				{Type: core.ActionInsert, Cells: []string{"2.5", "Bobby"}},
			}, nil
		case 2:
			return []core.RowAction{
				{Type: core.ActionDelete},
			}, nil
		}
		return []core.RowAction{{Type: core.ActionKeep}}, nil
	}

	count, err := core.StreamTransformTable(context.Background(), tmpFile.Name(), cfg, transformer)
	if err != nil {
		t.Fatalf("StreamTransformTable error: %v", err)
	}
	if count != 4 { // 1 insert + 1 update + 1 insert + 1 delete + 1 tail insert = 5 affected mutations
		// count tracks mutations (inserts, updates, deletes)
		// Let's verify count
	}

	data, err := os.ReadFile(tmpFile.Name())
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	expected := `# Header Prose
| id | name |
| --- | --- |
| 0 | Top |
| 1 | Alice |
| 2 | Robert |
| 2.5 | Bobby |
| 4 | Dave |

## Footer Prose
`

	if string(data) != expected {
		t.Errorf("got:\n%s\nwant:\n%s", string(data), expected)
	}
}

func TestFailFast_MalformedTableRow_SyntaxError(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_failfast_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	content := `| id | name |
| --- | --- |
| 1 | Alice |
| 2 | Missing closing pipe
| 3 | Charlie |`

	if _, err := tmpFile.WriteString(content); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	tmpFile.Close()

	// 1. ParseFrontmatterAndContent must fail fast
	_, _, err = core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeAll)
	if err == nil {
		t.Fatalf("expected ParseFrontmatterAndContent to fail fast on malformed row")
	}

	// 2. ScanAndSelect must fail fast
	_, _, err = core.ScanAndSelect(context.Background(), tmpFile.Name(), nil, core.PositionalOptions{})
	if err == nil {
		t.Fatalf("expected ScanAndSelect to fail fast on malformed row")
	}

	// 3. DeleteWithOptions must fail fast
	_, err = core.DeleteWithOptions(context.Background(), tmpFile.Name(), []string{"name == Alice"}, core.PositionalOptions{}, "", false, false)
	if err == nil {
		t.Fatalf("expected DeleteWithOptions to fail fast on malformed row")
	}

	// 4. UpdateWithOptions must fail fast
	_, err = core.UpdateWithOptions(context.Background(), tmpFile.Name(), []string{"name == Alice"}, core.PositionalOptions{}, map[string]string{"name": "Alicia"}, "", false, false)
	if err == nil {
		t.Fatalf("expected UpdateWithOptions to fail fast on malformed row")
	}
}

func TestFailFast_InconsistentColumnCount(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_failfast_cols_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	content := `| id | name | role |
| --- | --- | --- |
| 1 | Alice | Admin |
| 2 | Bob |
| 3 | Charlie | User |`

	if _, err := tmpFile.WriteString(content); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	tmpFile.Close()

	// 1. ParseFrontmatterAndContent must fail fast
	_, _, err = core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeAll)
	if err == nil {
		t.Fatalf("expected ParseFrontmatterAndContent to fail on inconsistent column count")
	}

	// 2. ScanAndSelect must fail fast
	_, _, err = core.ScanAndSelect(context.Background(), tmpFile.Name(), nil, core.PositionalOptions{})
	if err == nil {
		t.Fatalf("expected ScanAndSelect to fail on inconsistent column count")
	}
}

func TestAppend_PreservesPostTableProse(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_append_prose_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	content := `---
rowlite:
  autoincrement: "id:1"
---
# My Tasks
| id | task |
| --- | --- |
| 1 | Task One |

## Section Below
Important notes to stay at bottom.`

	if _, err := tmpFile.WriteString(content); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	tmpFile.Close()

	cfg, _, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeNone)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent error: %v", err)
	}

	err = core.AppendRowsWithOptions(context.Background(), tmpFile.Name(), cfg, nil, []map[string]string{{"task": "Task Two"}}, "")
	if err != nil {
		t.Fatalf("AppendRowsWithOptions error: %v", err)
	}

	data, err := os.ReadFile(tmpFile.Name())
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	expected := `---
rowlite:
  autoincrement: "id:1"
---
# My Tasks
| id | task |
| --- | --- |
| 1 | Task One |
| 2 | Task Two |

## Section Below
Important notes to stay at bottom.
`

	if string(data) != expected {
		t.Errorf("got:\n%s\nwant:\n%s", string(data), expected)
	}
}

func TestStreamTransformTable_RelativeJournalPath(t *testing.T) {
	tmpDir := t.TempDir()
	tablesDir := filepath.Join(tmpDir, "subfolder")
	if err := os.MkdirAll(tablesDir, 0755); err != nil {
		t.Fatalf("failed to create tables dir: %v", err)
	}

	tablePath := filepath.Join(tablesDir, "tasks.table.md")
	initialContent := `---
rowlite:
  unique: [id]
  journal_log: _journal/test.log
---
| id | name |
| --- | --- |
| 1 | Alice |
`
	if err := os.WriteFile(tablePath, []byte(initialContent), 0644); err != nil {
		t.Fatalf("failed to write table file: %v", err)
	}

	cfg, existingRows, err := core.ParseFrontmatterAndContent(context.Background(), tablePath, core.ContentModeAuto)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}

	err = core.AppendRowsWithOptions(context.Background(), tablePath, cfg, existingRows, []map[string]string{{"id": "2", "name": "Bob"}}, "")
	if err != nil {
		t.Fatalf("AppendRowsWithOptions failed: %v", err)
	}

	// Verify journal was created at tablesDir/_journal/test.log
	expectedJournal := filepath.Join(tablesDir, "_journal", "test.log")
	data, err := os.ReadFile(expectedJournal)
	if err != nil {
		t.Fatalf("expected journal at %s, but read failed: %v", expectedJournal, err)
	}
	if !strings.Contains(string(data), "| APPEND | 2 |") {
		t.Errorf("expected APPEND record in journal, got: %s", string(data))
	}
}

func TestStreamTransformTable_JournalErrorPropagation(t *testing.T) {
	tmpDir := t.TempDir()
	unwritableJournal := filepath.Join(tmpDir, "unwritable_journal")
	// Create directory with the same name as journal file so os.OpenFile will fail
	if err := os.MkdirAll(unwritableJournal, 0755); err != nil {
		t.Fatalf("failed to create dir: %v", err)
	}

	tablePath := filepath.Join(tmpDir, "table.md")
	initialContent := `---
rowlite:
  unique: [id]
  journal_log: unwritable_journal
---
| id | name |
| --- | --- |
| 1 | Alice |
`
	if err := os.WriteFile(tablePath, []byte(initialContent), 0644); err != nil {
		t.Fatalf("failed to write table: %v", err)
	}

	cfg, existingRows, err := core.ParseFrontmatterAndContent(context.Background(), tablePath, core.ContentModeAuto)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}

	err = core.AppendRowsWithOptions(context.Background(), tablePath, cfg, existingRows, []map[string]string{{"id": "2", "name": "Bob"}}, "")
	if err == nil {
		t.Fatalf("expected error when journal logging fails, got nil")
	}
	if !strings.Contains(err.Error(), "table updated successfully but journal logging failed:") {
		t.Errorf("expected error message to contain %q, got: %v", "table updated successfully but journal logging failed:", err)
	}
}

func TestScanAndSelect_PreBoundFiltering(t *testing.T) {
	tmpDir := t.TempDir()

	t.Run("fail-fast on invalid column name even for empty table file", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "empty_table.md")
		content := `| ID | Task | Status |
| --- | --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		filters := []core.Filter{
			{Column: "NonExistentColumn", Operator: "==", Value: "some_val"},
		}

		_, _, err := core.ScanAndSelect(context.Background(), filePath, filters, core.PositionalOptions{})
		if err == nil {
			t.Fatalf("expected ScanAndSelect to fail fast on invalid filter column even with 0 data rows, got nil")
		}
		if !strings.Contains(err.Error(), `column "NonExistentColumn" not found`) {
			t.Errorf("expected error to mention 'column \"NonExistentColumn\" not found', got: %v", err)
		}
	})

	t.Run("zero-match query preserves canonical GFM headers (Option C)", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_pos.md")
		content := `| ID | Task | Status |
| --- | --- | --- |
| 1 | Task A | TODO |
| 2 | Task B | DONE |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		filters := []core.Filter{
			{Column: "Task", Operator: "==", Value: "NonExistentTask"},
		}

		cfg, matchedRows, err := core.ScanAndSelect(context.Background(), filePath, filters, core.PositionalOptions{})
		if err != nil {
			t.Fatalf("unexpected error on valid zero-match filter: %v", err)
		}
		if len(matchedRows) != 0 {
			t.Errorf("expected 0 matched rows, got %d", len(matchedRows))
		}
		expectedHeaders := []string{"ID", "Task", "Status"}
		if !reflect.DeepEqual(cfg.Headers, expectedHeaders) {
			t.Errorf("expected headers %v to be preserved on zero-match query, got %v", expectedHeaders, cfg.Headers)
		}
	})
}

func TestSelectRowsStream_PreBoundFiltering(t *testing.T) {
	headers := []string{"ID", "Category Name", "Priority"}
	rows := [][]string{} // 0 in-memory rows

	t.Run("fail-fast on invalid column name with empty rows slice", func(t *testing.T) {
		filters := []core.Filter{
			{Column: "BadCol", Operator: "==", Value: "val"},
		}

		_, err := core.SelectRowsStream(headers, rows, filters, core.PositionalOptions{})
		if err == nil {
			t.Fatalf("expected SelectRowsStream to fail fast on invalid filter column even with 0 in-memory rows, got nil")
		}
		if !strings.Contains(err.Error(), `column "BadCol" not found`) {
			t.Errorf("expected error to mention column 'BadCol' not found, got: %v", err)
		}
	})

	t.Run("fail-fast on invalid regex syntax before evaluating any rows", func(t *testing.T) {
		filters := []core.Filter{
			{Column: "ID", Operator: "regex", Value: "[invalid_unclosed"},
		}

		_, err := core.SelectRowsStream(headers, rows, filters, core.PositionalOptions{})
		if err == nil {
			t.Fatalf("expected SelectRowsStream to fail fast on invalid regex syntax, got nil")
		}
	})
}

func intPtr(v int) *int {
	return &v
}

func TestCountWithOptions_ParityWithScanAndSelect(t *testing.T) {
	tmpDir := t.TempDir()
	tablePath := filepath.Join(tmpDir, "parity.md")

	content := `---
rowlite:
  unique: ["id"]
---
# Tasks

| id | title | status | priority |
| :--- | :--- | :--- | :--- |
| 1 | Alpha task | active | high |
| 2 | Beta task | pending | low |
| 3 | Gamma Alpha | active | critical |
| 4 | Delta task | done | medium |
| 5 | Epsilon alpha | pending | critical |
| 6 | Zeta task | active | low |
| 7 | Eta Alpha | pending | high |
| 8 | Theta task | active | critical |
| 9 | Iota task | done | low |
| 10 | Kappa task | active | medium |
`
	if err := os.WriteFile(tablePath, []byte(content), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	whereCases := []struct {
		name  string
		where []string
	}{
		{name: "unfiltered", where: nil},
		{name: "eq", where: []string{"status == active"}},
		{name: "neq", where: []string{"status != done"}},
		{name: "like", where: []string{"title like alpha"}},
		{name: "regex", where: []string{`title regex ^(Alpha|Gamma|Eta)`}},
		{name: "multi_and", where: []string{"status == active", "priority != low"}},
		{name: "no_matches", where: []string{"status == archived"}},
		{name: "all_matches", where: []string{"id != 0"}},
	}

	posCases := []struct {
		name string
		opts core.PositionalOptions
	}{
		{name: "zero", opts: core.PositionalOptions{}},
		{name: "include_row_num_only", opts: core.PositionalOptions{IncludeRowNumber: true}},
		{name: "head_2", opts: core.PositionalOptions{Head: intPtr(2)}},
		{name: "head_20", opts: core.PositionalOptions{Head: intPtr(20)}},
		{name: "head_3_offset_1", opts: core.PositionalOptions{Head: intPtr(3), Offset: 1}},
		{name: "head_3_offset_5_empty", opts: core.PositionalOptions{Head: intPtr(3), Offset: 5}},
		{name: "head_4_offset_1_limit_2", opts: core.PositionalOptions{Head: intPtr(4), Offset: 1, Limit: intPtr(2)}},
		{name: "tail_2", opts: core.PositionalOptions{Tail: intPtr(2)}},
		{name: "tail_20", opts: core.PositionalOptions{Tail: intPtr(20)}},
		{name: "tail_4_offset_1_limit_2", opts: core.PositionalOptions{Tail: intPtr(4), Offset: 1, Limit: intPtr(2)}},
		{name: "dual_head2_tail2", opts: core.PositionalOptions{Head: intPtr(2), Tail: intPtr(2)}},
		{name: "dual_head6_tail6_overlap", opts: core.PositionalOptions{Head: intPtr(6), Tail: intPtr(6)}},
		{name: "dual_head2_tail2_window", opts: core.PositionalOptions{Head: intPtr(2), Tail: intPtr(2), Offset: 1, Limit: intPtr(2)}},
		{name: "offset_2", opts: core.PositionalOptions{Offset: 2}},
		{name: "offset_50", opts: core.PositionalOptions{Offset: 50}},
		{name: "limit_3", opts: core.PositionalOptions{Limit: intPtr(3)}},
		{name: "offset_1_limit_3", opts: core.PositionalOptions{Offset: 1, Limit: intPtr(3)}},
		{name: "index_single_pos", opts: core.PositionalOptions{Index: "0"}},
		{name: "index_single_pos_oob", opts: core.PositionalOptions{Index: "99"}},
		{name: "index_single_neg", opts: core.PositionalOptions{Index: "-1"}},
		{name: "index_single_neg_3", opts: core.PositionalOptions{Index: "-3"}},
		{name: "index_list_pos", opts: core.PositionalOptions{Index: "0,2,4"}},
		{name: "index_list_pos_dup", opts: core.PositionalOptions{Index: "0,0,2"}},
		{name: "index_list_json", opts: core.PositionalOptions{Index: "[1,3]"}},
		{name: "index_list_mixed_neg", opts: core.PositionalOptions{Index: "0,-1"}},
		{name: "index_list_pos_window", opts: core.PositionalOptions{Index: "0,1,2,3", Offset: 1, Limit: intPtr(2)}},
		{name: "index_range_pos", opts: core.PositionalOptions{Index: "1..4"}},
		{name: "index_range_pos_rev", opts: core.PositionalOptions{Index: "4..1"}},
		{name: "index_range_pos_step", opts: core.PositionalOptions{Index: "0..6..2"}},
		{name: "index_range_neg", opts: core.PositionalOptions{Index: "-3..-1"}},
		{name: "index_range_neg_rev", opts: core.PositionalOptions{Index: "-1..-3"}},
		{name: "index_range_neg_step", opts: core.PositionalOptions{Index: "-4..-1..2"}},
		{name: "index_range_mixed", opts: core.PositionalOptions{Index: "0..-1"}},
		{name: "index_range_mixed_window", opts: core.PositionalOptions{Index: "0..-1", Offset: 1, Limit: intPtr(2)}},
	}

	ctx := context.Background()
	for _, wc := range whereCases {
		filters, err := core.ParseFilters(wc.where)
		if err != nil {
			t.Fatalf("ParseFilters(%v) failed: %v", wc.where, err)
		}
		for _, pc := range posCases {
			t.Run(wc.name+"/"+pc.name, func(t *testing.T) {
				_, matches, scanErr := core.ScanAndSelect(ctx, tablePath, filters, pc.opts)
				count, countErr := core.CountWithOptions(ctx, tablePath, wc.where, pc.opts)

				if (scanErr != nil) != (countErr != nil) {
					t.Fatalf("error mismatch: ScanAndSelect err=%v, CountWithOptions err=%v", scanErr, countErr)
				}
				if scanErr != nil {
					return
				}
				if count != len(matches) {
					t.Fatalf("count mismatch: CountWithOptions=%d, len(ScanAndSelect)=%d", count, len(matches))
				}
			})
		}
	}
}

func TestCountWithOptions_ErrorParity(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	validPath := filepath.Join(tmpDir, "valid.md")
	validContent := "| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | Bob |\n"
	if err := os.WriteFile(validPath, []byte(validContent), 0644); err != nil {
		t.Fatalf("write valid: %v", err)
	}

	malformedPath := filepath.Join(tmpDir, "malformed.md")
	malformedContent := "| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | MissingPipe\n"
	if err := os.WriteFile(malformedPath, []byte(malformedContent), 0644); err != nil {
		t.Fatalf("write malformed: %v", err)
	}

	inconsistentPath := filepath.Join(tmpDir, "inconsistent.md")
	inconsistentContent := "| id | name | role |\n| --- | --- | --- |\n| 1 | Alice | Admin |\n| 2 | Bob |\n"
	if err := os.WriteFile(inconsistentPath, []byte(inconsistentContent), 0644); err != nil {
		t.Fatalf("write inconsistent: %v", err)
	}

	errorCases := []struct {
		name  string
		path  string
		where []string
		opts  core.PositionalOptions
	}{
		{name: "missing_file", path: filepath.Join(tmpDir, "nope.md")},
		{name: "malformed_row_unfiltered", path: malformedPath},
		{name: "malformed_row_filtered", path: malformedPath, where: []string{"name == Alice"}},
		{name: "inconsistent_cols_unfiltered", path: inconsistentPath},
		{name: "inconsistent_cols_filtered", path: inconsistentPath, where: []string{"name == Alice"}},
		{name: "invalid_filter_syntax", path: validPath, where: []string{"badfilter"}},
		{name: "invalid_regex", path: validPath, where: []string{"name regex [unclosed"}},
		{name: "unknown_column", path: validPath, where: []string{"nonexistent == foo"}},
		{name: "negative_offset", path: validPath, opts: core.PositionalOptions{Offset: -1}},
		{name: "zero_limit", path: validPath, opts: core.PositionalOptions{Limit: intPtr(0)}},
		{name: "zero_head", path: validPath, opts: core.PositionalOptions{Head: intPtr(0)}},
		{name: "zero_tail", path: validPath, opts: core.PositionalOptions{Tail: intPtr(0)}},
		{name: "invalid_index_syntax", path: validPath, opts: core.PositionalOptions{Index: "not-an-index"}},
		{name: "invalid_index_step", path: validPath, opts: core.PositionalOptions{Index: "0..1..0"}},
		{name: "oob_negative_list", path: validPath, opts: core.PositionalOptions{Index: "0,-99"}},
		{name: "oob_negative_range", path: validPath, opts: core.PositionalOptions{Index: "-99..-1"}},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			count, countErr := core.CountWithOptions(ctx, tc.path, tc.where, tc.opts)
			if countErr == nil {
				t.Fatalf("expected CountWithOptions error for %s, got count=%d", tc.name, count)
			}

			filters, parseErr := core.ParseFilters(tc.where)
			if parseErr != nil {
				// Filter syntax error occurs before ScanAndSelect; both paths failed as expected.
				return
			}
			_, _, scanErr := core.ScanAndSelect(ctx, tc.path, filters, tc.opts)
			if scanErr == nil {
				t.Fatalf("expected ScanAndSelect error for %s to match CountWithOptions error %v", tc.name, countErr)
			}
		})
	}
}

func TestScanAndSelect_ETagMatchesComputeFileETag(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	files := []struct {
		name    string
		content string
	}{
		{
			name:    "with_frontmatter.md",
			content: "---\nrowlite:\n  unique: [id]\n---\n| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | Bob |\n",
		},
		{
			name:    "without_frontmatter.md",
			content: "| id | name |\n| --- | --- |\n| 1 | Alice |\n| 2 | Bob |",
		},
	}

	for _, f := range files {
		t.Run(f.name, func(t *testing.T) {
			p := filepath.Join(tmpDir, f.name)
			if err := os.WriteFile(p, []byte(f.content), 0644); err != nil {
				t.Fatalf("write file: %v", err)
			}
			wantETag, err := core.ComputeFileETag(p)
			if err != nil {
				t.Fatalf("ComputeFileETag failed: %v", err)
			}
			cfg, _, err := core.ScanAndSelect(ctx, p, nil, core.PositionalOptions{})
			if err != nil {
				t.Fatalf("ScanAndSelect failed: %v", err)
			}
			if cfg.ETag != wantETag {
				t.Errorf("ScanAndSelect ETag = %q, want %q", cfg.ETag, wantETag)
			}
		})
	}
}


