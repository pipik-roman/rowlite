package core_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pipik-roman/rowlite/internal/core"
)

func TestParseFilter(t *testing.T) {
	tests := []struct {
		name    string
		expr    string
		want    core.Filter
		wantErr bool
	}{
		{
			name: "equality simple",
			expr: "status==TODO",
			want: core.Filter{Column: "status", Operator: "==", Value: "TODO"},
		},
		{
			name: "inequality spaces",
			expr: "priority != high",
			want: core.Filter{Column: "priority", Operator: "!=", Value: "high"},
		},
		{
			name: "like operator",
			expr: "name like task",
			want: core.Filter{Column: "name", Operator: "like", Value: "task"},
		},
		{
			name: "regex operator",
			expr: "id regex ^\\d+$",
			want: core.Filter{Column: "id", Operator: "regex", Value: "^\\d+$"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := core.ParseFilter(tt.expr)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseFilter() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseFilter() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEvaluateFilter(t *testing.T) {
	headers := []string{"id", "name", "priority"}
	row := []string{"10", "Fix task", "high"}

	tests := []struct {
		name   string
		filter core.Filter
		want   bool
	}{
		{
			name:   "equality match",
			filter: core.Filter{Column: "priority", Operator: "==", Value: "high"},
			want:   true,
		},
		{
			name:   "equality no match",
			filter: core.Filter{Column: "priority", Operator: "==", Value: "medium"},
			want:   false,
		},
		{
			name:   "inequality match",
			filter: core.Filter{Column: "id", Operator: "!=", Value: "11"},
			want:   true,
		},
		{
			name:   "like match case insensitive",
			filter: core.Filter{Column: "name", Operator: "like", Value: "FIX"},
			want:   true,
		},
		{
			name:   "regex match",
			filter: core.Filter{Column: "id", Operator: "regex", Value: "^\\d+$"},
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := core.EvaluateFilter(headers, row, tt.filter)
			if err != nil {
				t.Errorf("EvaluateFilter() error = %v", err)
				return
			}
			if got != tt.want {
				t.Errorf("EvaluateFilter() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseFilters(t *testing.T) {
	t.Run("empty filters", func(t *testing.T) {
		filters, err := core.ParseFilters(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(filters) != 0 {
			t.Errorf("expected 0 filters, got %d", len(filters))
		}
	})

	t.Run("valid multi filters", func(t *testing.T) {
		where := []string{"status == active", "priority != low", "tag like dev"}
		filters, err := core.ParseFilters(where)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(filters) != 3 {
			t.Fatalf("expected 3 filters, got %d", len(filters))
		}
		if filters[0].Column != "status" || filters[0].Operator != "==" || filters[0].Value != "active" {
			t.Errorf("unexpected filter 0: %+v", filters[0])
		}
		if filters[1].Column != "priority" || filters[1].Operator != "!=" || filters[1].Value != "low" {
			t.Errorf("unexpected filter 1: %+v", filters[1])
		}
		if filters[2].Column != "tag" || filters[2].Operator != "like" || filters[2].Value != "dev" {
			t.Errorf("unexpected filter 2: %+v", filters[2])
		}
	})

	t.Run("invalid filter error", func(t *testing.T) {
		_, err := core.ParseFilters([]string{"status == active", "invalid_clause"})
		if err == nil {
			t.Fatal("expected error on invalid clause, got nil")
		}
	})
}

func TestMatchesRow(t *testing.T) {
	headers := []string{"id", "name", "status"}
	row := []string{"10", "Deploy App", "active"}

	filters, err := core.ParseFilters([]string{"id == 10", "status == active"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	match, err := core.MatchesRow(headers, row, filters)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !match {
		t.Error("expected row to match all filters")
	}

	nonMatchingFilters, _ := core.ParseFilters([]string{"id == 10", "status == done"})
	match, err = core.MatchesRow(headers, row, nonMatchingFilters)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if match {
		t.Error("expected row not to match filters")
	}
}

func TestSelectRowsAndHelpers(t *testing.T) {
	headers := []string{"id", "title", "category"}
	rows := [][]string{
		{"1", "Task A", "work"},
		{"2", "Task B", "personal"},
		{"3", "Task C", "work"},
		{"4", "Task D", "work"},
	}

	// 1. Select with no filters -> returns all rows preserving indices
	allMatches, err := core.SelectRows(headers, rows, nil)
	if err != nil {
		t.Fatalf("SelectRows error: %v", err)
	}
	if len(allMatches) != 4 {
		t.Fatalf("expected 4 matches, got %d", len(allMatches))
	}
	expectedIndices := []int{0, 1, 2, 3}
	if !reflect.DeepEqual(allMatches.Indices(), expectedIndices) {
		t.Errorf("Indices() = %v, want %v", allMatches.Indices(), expectedIndices)
	}
	if !reflect.DeepEqual(allMatches.Rows(), rows) {
		t.Errorf("Rows() = %v, want %v", allMatches.Rows(), rows)
	}

	// 2. Select with category == work
	filters, _ := core.ParseFilters([]string{"category == work"})
	workMatches, err := core.SelectRows(headers, rows, filters)
	if err != nil {
		t.Fatalf("SelectRows error: %v", err)
	}
	if len(workMatches) != 3 {
		t.Fatalf("expected 3 work matches, got %d", len(workMatches))
	}
	expectedWorkIndices := []int{0, 2, 3}
	if !reflect.DeepEqual(workMatches.Indices(), expectedWorkIndices) {
		t.Errorf("work Indices() = %v, want %v", workMatches.Indices(), expectedWorkIndices)
	}
	expectedWorkRows := [][]string{
		{"1", "Task A", "work"},
		{"3", "Task C", "work"},
		{"4", "Task D", "work"},
	}
	if !reflect.DeepEqual(workMatches.Rows(), expectedWorkRows) {
		t.Errorf("work Rows() = %v, want %v", workMatches.Rows(), expectedWorkRows)
	}
}

func TestInitChecksSortBeforeCreatingTempFile(t *testing.T) {
	// A missing parent would make the temporary file fail first.
	path := filepath.Join(t.TempDir(), "missing", "tasks.md")
	cfg := core.TableConfig{Sort: "Name:asc,Missing:desc"}
	err := core.InitTable(t.Context(), path, []string{"Name"}, cfg)
	if err == nil || !strings.Contains(err.Error(), `sort column "Missing" not found`) {
		t.Fatalf("expected a sort column error, got %v", err)
	}
}

func TestUnknownSortColumnInFrontmatter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.md")
	input := "---\nrowlite:\n  sort: Name:asc,Missing:desc\n---\n| Name |\n| --- |\n| Ada |\n"
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}

	_, _, parseErr := core.ParseFrontmatterAndContent(t.Context(), path, core.ContentModeNone)
	_, countErr := core.Count(t.Context(), path, nil)
	for reader, err := range map[string]error{"parse": parseErr, "count": countErr} {
		if err == nil || !strings.Contains(err.Error(), `sort column "Missing" not found`) {
			t.Errorf("%s: expected a sort column error, got %v", reader, err)
		}
	}

	// Supplying fresh rules must not overwrite a table whose rows could not be read.
	err := core.InitTable(t.Context(), path, []string{"Name"}, core.TableConfig{Sort: "Name desc"})
	if err == nil {
		t.Error("expected an error reading the existing table")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != input {
		t.Errorf("existing table changed: %q, %v", data, err)
	}
}

func TestSortRows(t *testing.T) {
	headers := []string{"id", "value"}
	rows := [][]string{
		{"10", "banana"},
		{"2", "apple"},
		{"1", "cherry"},
	}

	err := core.SortRows(headers, rows, "id:asc")
	if err != nil {
		t.Fatalf("SortRows error = %v", err)
	}
	wantNumericalAsc := [][]string{
		{"1", "cherry"},
		{"2", "apple"},
		{"10", "banana"},
	}
	if !reflect.DeepEqual(rows, wantNumericalAsc) {
		t.Errorf("numerical asc got = %v, want %v", rows, wantNumericalAsc)
	}

	err = core.SortRows(headers, rows, "value:desc")
	if err != nil {
		t.Fatalf("SortRows error = %v", err)
	}
	wantAlphaDesc := [][]string{
		{"1", "cherry"},
		{"10", "banana"},
		{"2", "apple"},
	}
	if !reflect.DeepEqual(rows, wantAlphaDesc) {
		t.Errorf("alphabetical desc got = %v, want %v", rows, wantAlphaDesc)
	}

	// Test multi-column sorting
	multiHeaders := []string{"category", "priority", "name"}
	multiRows := [][]string{
		{"Fruit", "2", "Banana"},
		{"Vegetable", "1", "Carrot"},
		{"Fruit", "1", "Apple"},
		{"Vegetable", "2", "Potato"},
	}
	// Sort by category:asc, priority:desc
	err = core.SortRows(multiHeaders, multiRows, "category:asc,priority:desc")
	if err != nil {
		t.Fatalf("SortRows multi-column error = %v", err)
	}
	wantMultiSort := [][]string{
		{"Fruit", "2", "Banana"},
		{"Fruit", "1", "Apple"},
		{"Vegetable", "2", "Potato"},
		{"Vegetable", "1", "Carrot"},
	}
	if !reflect.DeepEqual(multiRows, wantMultiSort) {
		t.Errorf("multi-column sort got = %v, want %v", multiRows, wantMultiSort)
	}
}

func TestParseInputData(t *testing.T) {
	headers := []string{"id", "description"}

	// 1. Single JSON object
	got, err := core.ParseInputData(core.TableConfig{Headers: headers}, `{"id":"1", "description":"test"}`)
	if err != nil {
		t.Fatalf("ParseInputData JSON object failed: %v", err)
	}
	want := []map[string]string{{"id": "1", "description": "test"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got = %v, want %v", got, want)
	}

	// 2. JSON array
	got, err = core.ParseInputData(core.TableConfig{Headers: headers}, `[{"id":"1", "description":"test1"},{"id":"2", "description":"test2"}]`)
	if err != nil {
		t.Fatalf("ParseInputData JSON array failed: %v", err)
	}
	wantArray := []map[string]string{
		{"id": "1", "description": "test1"},
		{"id": "2", "description": "test2"},
	}
	if !reflect.DeepEqual(got, wantArray) {
		t.Errorf("got = %v, want %v", got, wantArray)
	}

	// 3. Single CSV
	got, err = core.ParseInputData(core.TableConfig{Headers: headers}, `3,csv_test`)
	if err != nil {
		t.Fatalf("ParseInputData CSV failed: %v", err)
	}
	wantCSV := []map[string]string{{"id": "3", "description": "csv_test"}}
	if !reflect.DeepEqual(got, wantCSV) {
		t.Errorf("got = %v, want %v", got, wantCSV)
	}

	// 4. Multiline CSV
	got, err = core.ParseInputData(core.TableConfig{Headers: headers}, "4,first\n5,second")
	if err != nil {
		t.Fatalf("ParseInputData multiline CSV failed: %v", err)
	}
	wantMultilineCSV := []map[string]string{
		{"id": "4", "description": "first"},
		{"id": "5", "description": "second"},
	}
	if !reflect.DeepEqual(got, wantMultilineCSV) {
		t.Errorf("got = %v, want %v", got, wantMultilineCSV)
	}

	// 5. Inconsistent columns count error
	_, err = core.ParseInputData(core.TableConfig{Headers: headers}, "6,too,many,columns")
	if err == nil {
		t.Errorf("expected error on inconsistent CSV columns count")
	}

	// 6. Single JSON object with mixed primitive types (numbers, booleans, null)
	headersExtended := []string{"id", "description", "impressions", "score", "flag", "empty"}
	gotPrimitives, err := core.ParseInputData(core.TableConfig{Headers: headersExtended}, `{"id": 10, "description": "test", "impressions": 103, "score": 9.5, "flag": true, "empty": null}`)
	if err != nil {
		t.Fatalf("ParseInputData JSON primitives failed: %v", err)
	}
	wantPrimitives := []map[string]string{{
		"id":          "10",
		"description": "test",
		"impressions": "103",
		"score":       "9.5",
		"flag":        "true",
		"empty":       "",
	}}
	if !reflect.DeepEqual(gotPrimitives, wantPrimitives) {
		t.Errorf("ParseInputData primitives got = %v, want %v", gotPrimitives, wantPrimitives)
	}

	// 7. JSON array with mixed primitive types
	gotArrayPrimitives, err := core.ParseInputData(core.TableConfig{Headers: []string{"id", "reactions", "active"}}, `[{"id": 1, "reactions": 4, "active": true}, {"id": 2, "reactions": 0, "active": false}]`)
	if err != nil {
		t.Fatalf("ParseInputData JSON array primitives failed: %v", err)
	}
	wantArrayPrimitives := []map[string]string{
		{"id": "1", "reactions": "4", "active": "true"},
		{"id": "2", "reactions": "0", "active": "false"},
	}
	if !reflect.DeepEqual(gotArrayPrimitives, wantArrayPrimitives) {
		t.Errorf("ParseInputData array primitives got = %v, want %v", gotArrayPrimitives, wantArrayPrimitives)
	}
}

func TestZeroConfigAuditing(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_zeroconfig_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	// Zero-config: initialize table without sort/uniqueness/audit configs, but with standard audit column names
	columns := []string{"id", "description", "created_at", "updated_at"}
	cfg := core.TableConfig{}

	err = core.InitTable(context.Background(), tmpFile.Name(), columns, cfg)
	if err != nil {
		t.Fatalf("InitTable failed: %v", err)
	}

	// Verify GFM table headers on disk
	cfgParsed, _, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeNone)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}
	if !reflect.DeepEqual(cfgParsed.Headers, columns) {
		t.Errorf("headers got = %v, want %v", cfgParsed.Headers, columns)
	}

	// Append a row without passing timestamps (user-defined input fields are id and description)
	err = core.AppendRow(context.Background(), tmpFile.Name(), map[string]string{"id": "1", "description": "hello"})
	if err != nil {
		t.Fatalf("AppendRow failed: %v", err)
	}

	// Verify that created_at and updated_at were silently auto-filled
	_, rows, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeAll)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got = %d", len(rows))
	}
	if rows[0][0] != "1" || rows[0][1] != "hello" {
		t.Errorf("row values got = %v", rows[0])
	}
	if rows[0][2] == "" || rows[0][3] == "" {
		t.Errorf("created_at and updated_at were not auto-filled: %v", rows[0])
	}
}

func TestIsSortColUnique(t *testing.T) {
	tests := []struct {
		name          string
		uniqueIndices []int
		sortRules     []core.SortRule
		want          bool
	}{
		{
			name:          "unique type, sort type id (true)",
			uniqueIndices: []int{0}, // e.g. type
			sortRules: []core.SortRule{
				{ColIdx: 0, Dir: "asc"}, // type
				{ColIdx: 1, Dir: "asc"}, // id
			},
			want: true,
		},
		{
			name:          "unique id, sort type id (false)",
			uniqueIndices: []int{1}, // e.g. id
			sortRules: []core.SortRule{
				{ColIdx: 0, Dir: "asc"}, // type
				{ColIdx: 1, Dir: "asc"}, // id
			},
			want: false,
		},
		{
			name:          "unique type id, sort type id name (true)",
			uniqueIndices: []int{0, 1},
			sortRules: []core.SortRule{
				{ColIdx: 0, Dir: "asc"},
				{ColIdx: 1, Dir: "asc"},
				{ColIdx: 2, Dir: "asc"},
			},
			want: true,
		},
		{
			name:          "unique id type, sort type id name (false due to order)",
			uniqueIndices: []int{1, 0},
			sortRules: []core.SortRule{
				{ColIdx: 0, Dir: "asc"},
				{ColIdx: 1, Dir: "asc"},
				{ColIdx: 2, Dir: "asc"},
			},
			want: false,
		},
		{
			name:          "unique type name, sort type id (false due to missing name)",
			uniqueIndices: []int{0, 2},
			sortRules: []core.SortRule{
				{ColIdx: 0, Dir: "asc"},
				{ColIdx: 1, Dir: "asc"},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := core.TableConfig{
				UniqueIndices: tt.uniqueIndices,
				SortRules:     tt.sortRules,
			}
			// Simulate the prefix matching logic
			isSortColUnique := false
			if len(cfg.UniqueIndices) > 0 && len(cfg.UniqueIndices) <= len(cfg.SortRules) {
				prefixMatch := true
				for i, uIdx := range cfg.UniqueIndices {
					if cfg.SortRules[i].ColIdx != uIdx {
						prefixMatch = false
						break
					}
				}
				isSortColUnique = prefixMatch
			}
			if isSortColUnique != tt.want {
				t.Errorf("got %v, want %v", isSortColUnique, tt.want)
			}
		})
	}
}

func TestColumnResolution(t *testing.T) {
	headers := []string{"ID", "Title", "Item Name", "Tags", "Priority", "Status"}

	// 1. Test ResolveColumn logic
	tests := []struct {
		target      string
		wantIdx     int
		wantName    string
		expectErr   bool
		errContains string
	}{
		{"ID", 0, "ID", false, ""},
		{"id", 0, "ID", false, ""},
		{"tags", 3, "Tags", false, ""},
		{"item_name", 2, "Item Name", false, ""},
		{"item-name", 2, "Item Name", false, ""},
		{"itemname", 2, "Item Name", false, ""},
		{"tagss", -1, "", true, `column "tagss" not found. Did you mean "Tags"?`},
		{"priorityy", -1, "", true, `column "priorityy" not found. Did you mean "Priority"?`},
		{"abc", -1, "", true, `column "abc" not found. Available columns: [ID, Title, Item Name, Tags, Priority, Status]`},
	}

	for _, tt := range tests {
		idx, name, err := core.ResolveColumn(headers, tt.target)
		if tt.expectErr {
			if err == nil {
				t.Errorf("ResolveColumn(%q) expected error, got nil", tt.target)
			} else if !strings.Contains(err.Error(), tt.errContains) {
				t.Errorf("ResolveColumn(%q) error %q does not contain %q", tt.target, err.Error(), tt.errContains)
			}
		} else {
			if err != nil {
				t.Errorf("ResolveColumn(%q) unexpected error: %v", tt.target, err)
			}
			if idx != tt.wantIdx || name != tt.wantName {
				t.Errorf("ResolveColumn(%q) got index %d, name %q; want index %d, name %q", tt.target, idx, name, tt.wantIdx, tt.wantName)
			}
		}
	}

	// 2. Test EvaluateFilter with case-insensitive/normalized column names
	row := []string{"1", "Task A", "Keyboard", "beach,coding", "high", "todo"}

	// Case-insensitive check
	fltLower, err := core.ParseFilter("tags==beach,coding")
	if err != nil {
		t.Fatalf("ParseFilter failed: %v", err)
	}
	match, err := core.EvaluateFilter(headers, row, fltLower)
	if err != nil || !match {
		t.Errorf("EvaluateFilter failed on case-insensitive column: err=%v, match=%v", err, match)
	}

	// Normalized check
	fltNorm, err := core.ParseFilter("item_name==Keyboard")
	if err != nil {
		t.Fatalf("ParseFilter failed: %v", err)
	}
	match, err = core.EvaluateFilter(headers, row, fltNorm)
	if err != nil || !match {
		t.Errorf("EvaluateFilter failed on normalized column: err=%v, match=%v", err, match)
	}
}

func TestAppendRowCaseInsensitiveAndNormalized(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_append_insensitive_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	columns := []string{"ID", "Item Name", "Tags"}
	cfg := core.TableConfig{}

	err = core.InitTable(context.Background(), tmpFile.Name(), columns, cfg)
	if err != nil {
		t.Fatalf("InitTable failed: %v", err)
	}

	// Append using case-insensitive and normalized JSON keys
	err = core.AppendRow(context.Background(), tmpFile.Name(), map[string]string{
		"id":        "1",
		"item_name": "Laptop",
		"tags":      "work,tech",
	})
	if err != nil {
		t.Fatalf("AppendRow with insensitive/normalized keys failed: %v", err)
	}

	_, rows, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeAll)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}

	if len(rows) != 1 {
		t.Fatalf("Expected 1 row, got %d", len(rows))
	}

	if rows[0][0] != "1" || rows[0][1] != "Laptop" || rows[0][2] != "work,tech" {
		t.Errorf("Unexpected row values: %v", rows[0])
	}
}

func TestAppendRowUnknownColumnRejection(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_append_reject_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	columns := []string{"Task ID", "Task Description", "Status"}
	cfg := core.TableConfig{}

	err = core.InitTable(context.Background(), tmpFile.Name(), columns, cfg)
	if err != nil {
		t.Fatalf("InitTable failed: %v", err)
	}

	// 1. Appending with an unknown column should fail with an informative error
	err = core.AppendRow(context.Background(), tmpFile.Name(), map[string]string{
		"Task ID":     "1",
		"Description": "This key does not match Task Description exactly or normalized",
	})
	if err == nil {
		t.Fatal("Expected AppendRow with unknown column to fail, but it succeeded")
	}
	if !strings.Contains(err.Error(), "column \"Description\" not found") {
		t.Errorf("Expected error to mention column not found, got: %v", err)
	}

	// 2. Appending empty map should fail
	err = core.AppendRow(context.Background(), tmpFile.Name(), map[string]string{})
	if err == nil {
		t.Fatal("Expected AppendRow with empty row map to fail, but it succeeded")
	}

	// 3. Verify no empty rows were inserted into the table
	_, rows, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeAll)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("Expected 0 rows in table after failed appends, got %d", len(rows))
	}
}

func TestSortTableActionWithTrigger(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_sort_trigger_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	columns := []string{"category", "priority", "name"}
	cfg := core.TableConfig{}
	if err := core.InitTable(context.Background(), tmpFile.Name(), columns, cfg); err != nil {
		t.Fatalf("InitTable failed: %v", err)
	}

	rowsToAppend := []map[string]string{
		{"category": "Fruit", "priority": "1", "name": "Apple"},
		{"category": "Fruit", "priority": "2", "name": "Banana"},
		{"category": "Vegetable", "priority": "1", "name": "Carrot"},
	}
	for _, r := range rowsToAppend {
		if err := core.AppendRow(context.Background(), tmpFile.Name(), r); err != nil {
			t.Fatalf("AppendRow failed: %v", err)
		}
	}

	// Sort with trigger=true: category:asc, priority:desc
	err = core.SortTableAction(context.Background(), tmpFile.Name(), "category:asc,priority:desc", true)
	if err != nil {
		t.Fatalf("SortTableAction failed: %v", err)
	}

	cfgParsed, rows, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeAll)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}

	if cfgParsed.Sort != "category:asc,priority:desc" {
		t.Errorf("expected frontmatter sort to be updated to %q, got %q", "category:asc,priority:desc", cfgParsed.Sort)
	}

	wantSortedRows := [][]string{
		{"Fruit", "2", "Banana"},
		{"Fruit", "1", "Apple"},
		{"Vegetable", "1", "Carrot"},
	}

	if !reflect.DeepEqual(rows, wantSortedRows) {
		t.Errorf("rows not sorted properly with trigger=true: got %v, want %v", rows, wantSortedRows)
	}
}

func TestIsSortedBy(t *testing.T) {
	cfgWithRules := core.TableConfig{
		Headers: []string{"id", "title", "priority"},
		SortRules: []core.SortRule{
			{ColIdx: 0, Dir: "asc"},
			{ColIdx: 2, Dir: "desc"},
		},
	}

	if !cfgWithRules.IsSortedBy("id", "asc") {
		t.Error("expected IsSortedBy('id', 'asc') to be true")
	}
	if !cfgWithRules.IsSortedBy("id", "") {
		t.Error("expected IsSortedBy('id', '') with default asc to be true")
	}
	if cfgWithRules.IsSortedBy("id", "desc") {
		t.Error("expected IsSortedBy('id', 'desc') to be false")
	}
	if cfgWithRules.IsSortedBy("priority", "desc") {
		t.Error("expected IsSortedBy('priority', 'desc') to be false (not primary sort column)")
	}
}

func TestParseFrontmatter_RequiredColumns_InvalidColumn(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "invalid_req.md")
	content := `---
rowlite:
  required: [taks]
---
| id | task | status |
| --- | --- | --- |
`
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	_, _, err := core.ParseFrontmatterAndContent(context.Background(), filePath, core.ContentModeNone)
	if err == nil {
		t.Fatalf("expected error for nonexistent required column 'taks', got nil")
	}
	if !strings.Contains(err.Error(), "required column") || !strings.Contains(err.Error(), "task") {
		t.Errorf("expected error mentioning required column suggestion, got: %v", err)
	}
}

func TestAppendRowsWithOptions_RequiredConstraints(t *testing.T) {
	tmpDir := t.TempDir()

	t.Run("positive control - all required columns present", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_pos.md")
		content := `---
rowlite:
  required: [task, status]
---
| id | task | status |
| --- | --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		err := core.AppendRow(context.Background(), filePath, map[string]string{
			"id":     "1",
			"task":   "Write docs",
			"status": "TODO",
		})
		if err != nil {
			t.Fatalf("unexpected error appending valid row: %v", err)
		}
	})

	t.Run("negative control - missing required column in sparse row", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_missing.md")
		content := `---
rowlite:
  required: [task, status]
---
| id | task | status |
| --- | --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		err := core.AppendRow(context.Background(), filePath, map[string]string{
			"id":     "2",
			"status": "TODO",
		})
		if err == nil {
			t.Fatalf("expected constraint violation error for omitted required column 'task', got nil")
		}
		if !strings.Contains(err.Error(), "constraint violation") || !strings.Contains(err.Error(), "task") {
			t.Errorf("expected error containing 'constraint violation' and column 'task', got: %v", err)
		}
	})

	t.Run("negative control - explicit empty string", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_empty.md")
		content := `---
rowlite:
  required: [task]
---
| id | task | status |
| --- | --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		err := core.AppendRow(context.Background(), filePath, map[string]string{
			"id":     "3",
			"task":   "",
			"status": "TODO",
		})
		if err == nil {
			t.Fatalf("expected constraint violation error for empty string 'task', got nil")
		}
		if !strings.Contains(err.Error(), "constraint violation") {
			t.Errorf("expected constraint violation error, got: %v", err)
		}
	})

	t.Run("negative control - whitespace only", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_whitespace.md")
		content := `---
rowlite:
  required: [task]
---
| id | task | status |
| --- | --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		err := core.AppendRow(context.Background(), filePath, map[string]string{
			"id":     "4",
			"task":   "   \t  ",
			"status": "TODO",
		})
		if err == nil {
			t.Fatalf("expected constraint violation error for whitespace 'task', got nil")
		}
		if !strings.Contains(err.Error(), "constraint violation") {
			t.Errorf("expected constraint violation error, got: %v", err)
		}
	})

	t.Run("autoincrement compatibility - required auto-inc column omitted", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_autoinc.md")
		content := `---
rowlite:
  required: [id, task]
  autoincrement:
    column: id
---
| id | task |
| --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		err := core.AppendRow(context.Background(), filePath, map[string]string{
			"task": "Auto task",
		})
		if err != nil {
			t.Fatalf("expected auto-increment to populate required 'id', but got: %v", err)
		}
	})

	t.Run("audit insert compatibility - required created_at omitted", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_audit.md")
		content := `---
rowlite:
  required: [created_at, task]
  audit:
    insert: "created_at"
---
| id | task | created_at |
| --- | --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		err := core.AppendRow(context.Background(), filePath, map[string]string{
			"id":   "1",
			"task": "Audit task",
		})
		if err != nil {
			t.Fatalf("expected audit insert to populate required 'created_at', but got: %v", err)
		}
	})

	t.Run("batch atomicity - whole batch aborts if one row violates constraint", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "table_batch.md")
		content := `---
rowlite:
  required: [task]
---
| id | task |
| --- | --- |
`
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		cfg, existingRows, err := core.ParseFrontmatterAndContent(context.Background(), filePath, core.ContentModeAuto)
		if err != nil {
			t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
		}

		batchRows := []map[string]string{
			{"id": "1", "task": "Row 1"},
			{"id": "2", "task": ""},
		}
		err = core.AppendRowsWithOptions(context.Background(), filePath, cfg, existingRows, batchRows, "")
		if err == nil {
			t.Fatalf("expected batch append to fail on row 2, got nil")
		}

		// Verify zero rows were written
		_, rowsAfter, err := core.ParseFrontmatterAndContent(context.Background(), filePath, core.ContentModeAll)
		if err != nil {
			t.Fatalf("ParseFrontmatterAndContent after failed batch: %v", err)
		}
		if len(rowsAfter) != 0 {
			t.Errorf("expected 0 rows after aborted batch, got %d", len(rowsAfter))
		}
	})
}

func TestResolveJournalPath(t *testing.T) {
	tests := []struct {
		name          string
		tableFilePath string
		journalLog    string
		want          string
	}{
		{
			name:          "EmptyJournalLog",
			tableFilePath: "table.md",
			journalLog:    "",
			want:          "",
		},
		{
			name:          "BareFilename",
			tableFilePath: filepath.Join("tables", "items.table.md"),
			journalLog:    "items.log",
			want:          filepath.Join("tables", "items.log"),
		},
		{
			name:          "NestedRelativeForwardSlash",
			tableFilePath: filepath.Join("data", "table.md"),
			journalLog:    "_journal/table.log",
			want:          filepath.Join("data", "_journal", "table.log"),
		},
		{
			name:          "RelativeWithParentTraversal",
			tableFilePath: filepath.Join("data", "nested", "table.md"),
			journalLog:    "../logs/audit.log",
			want:          filepath.Join("data", "logs", "audit.log"),
		},
		{
			name:          "TableInCurrentDir",
			tableFilePath: "table.md",
			journalLog:    "_journal/table.log",
			want:          filepath.Join("_journal", "table.log"),
		},
		{
			name:          "SlashNormalization",
			tableFilePath: filepath.Join("data", "nested", "table.md"),
			journalLog:    "_journal/sub/audit.log",
			want:          filepath.Join("data", "nested", "_journal", "sub", "audit.log"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := core.ResolveJournalPath(tc.tableFilePath, tc.journalLog)
			if got != tc.want {
				t.Errorf("ResolveJournalPath(%q, %q) = %q, want %q", tc.tableFilePath, tc.journalLog, got, tc.want)
			}
		})
	}

	// OS-specific absolute path tests
	if filepath.Separator == '\\' {
		t.Run("AbsoluteWindowsPath", func(t *testing.T) {
			table := `C:\data\table.md`
			log := `C:\audit\log.txt`
			got := core.ResolveJournalPath(table, log)
			want := `C:\audit\log.txt`
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	} else {
		t.Run("AbsoluteUnixPath", func(t *testing.T) {
			table := "/data/table.md"
			log := "/var/log/audit.log"
			got := core.ResolveJournalPath(table, log)
			want := "/var/log/audit.log"
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestWriteJournalRecord_LazyDirectoryCreation(t *testing.T) {
	tmpDir := t.TempDir()
	journalPath := filepath.Join(tmpDir, "logs", "nested", "journal.log")

	// Ensure directory does not exist initially
	if _, err := os.Stat(filepath.Dir(journalPath)); !os.IsNotExist(err) {
		t.Fatalf("expected dir to not exist initially")
	}

	err := core.WriteJournalRecord(context.Background(), journalPath, "APPEND", "1", map[string]string{"id": "1", "name": "Alice"})
	if err != nil {
		t.Fatalf("WriteJournalRecord failed: %v", err)
	}

	data, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("failed to read journal file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "| timestamp | operation | row_key | details |") {
		t.Errorf("journal header missing: %s", content)
	}
	if !strings.Contains(content, "| APPEND | 1 |") {
		t.Errorf("journal record missing: %s", content)
	}
}

func TestResolveColumn_ActionableError(t *testing.T) {
	headers := []string{"Task ID", "Category Name", "Priority Level"}

	t.Run("single match remediation with actionable syntax and suggestion", func(t *testing.T) {
		idx, name, err := core.ResolveColumn(headers, "Category")
		if err == nil {
			t.Fatalf("expected error for non-canonical column 'Category', got idx=%d, name=%q", idx, name)
		}
		errMsg := err.Error()

		// 1. Must contain "Did you mean"
		if !strings.Contains(errMsg, `column "Category" not found. Did you mean "Category Name"?`) {
			t.Errorf("expected error to contain Did you mean suggestion, got: %q", errMsg)
		}

		// 2. Must contain explicit actionable remediation command/hint
		if !strings.Contains(errMsg, "Use exact column name: Category Name") {
			t.Errorf("expected error to contain 'Use exact column name: Category Name', got: %q", errMsg)
		}

		// 3. Must contain available columns
		if !strings.Contains(errMsg, "Available columns: [Task ID, Category Name, Priority Level]") {
			t.Errorf("expected error to list available columns, got: %q", errMsg)
		}
	})

	t.Run("multi-candidate tie formatting", func(t *testing.T) {
		tieHeaders := []string{"Category Name", "Category Code", "Status"}
		_, _, err := core.ResolveColumn(tieHeaders, "Category")
		if err == nil {
			t.Fatalf("expected error for ambiguous 'Category', got nil")
		}
		errMsg := err.Error()
		expectedTie := `column "Category" not found. Did you mean "Category Name" or "Category Code"?`
		if !strings.Contains(errMsg, expectedTie) {
			t.Errorf("expected multi-candidate tie error %q, got: %q", expectedTie, errMsg)
		}
	})

	t.Run("negative control - completely unknown column omits Did you mean and remediation", func(t *testing.T) {
		_, _, err := core.ResolveColumn(headers, "xyz_unknown")
		if err == nil {
			t.Fatalf("expected error for 'xyz_unknown', got nil")
		}
		errMsg := err.Error()
		if strings.Contains(errMsg, "Did you mean") {
			t.Errorf("unexpected 'Did you mean' for disjoint query: %q", errMsg)
		}
		if strings.Contains(errMsg, "Use exact column name:") {
			t.Errorf("unexpected 'Use exact column name:' for disjoint query: %q", errMsg)
		}
		if !strings.Contains(errMsg, "Available columns: [Task ID, Category Name, Priority Level]") {
			t.Errorf("expected error to list available columns, got: %q", errMsg)
		}
	})

	t.Run("backward compatibility - typo suggestion formatting", func(t *testing.T) {
		_, _, err := core.ResolveColumn(headers, "categoryy")
		if err == nil {
			t.Fatalf("expected error for 'categoryy', got nil")
		}
		errMsg := err.Error()
		if !strings.Contains(errMsg, `column "categoryy" not found. Did you mean "Category Name"?`) {
			t.Errorf("expected typo suggestion for 'categoryy', got: %q", errMsg)
		}
		if !strings.Contains(errMsg, "Use exact column name: Category Name") {
			t.Errorf("expected actionable remediation hint, got: %q", errMsg)
		}
	})
}

func TestCompiledFilters_SelectRowsAndStream(t *testing.T) {
	headers := []string{"ID", "Item Name", "Status", "Notes"}
	rows := [][]string{
		{"1", "Deploy Café", "active", "Über önemli 🚀"},
		{"2", "Fix Bug", "done", "Standard ASCII note"},
		{"3", "Update Život", "active", "Příliš žluťoučký kůň"},
		{"4", "Short row"}, // intentionally shorter than headers
	}

	t.Run("multiple operators and flexible column names", func(t *testing.T) {
		filters := []core.Filter{
			{Column: "status", Operator: "==", Value: "active"},
			{Column: "item_name", Operator: "!=", Value: "Fix Bug"},
			{Column: "id", Operator: "regex", Value: "^[13]$"},
		}

		got, err := core.SelectRows(headers, rows, filters)
		if err != nil {
			t.Fatalf("SelectRows() unexpected error: %v", err)
		}
		if !reflect.DeepEqual(got.Indices(), []int{0, 2}) {
			t.Errorf("SelectRows() indices = %v, want [0 2]", got.Indices())
		}

		gotStream, err := core.SelectRowsStream(headers, rows, filters, core.PositionalOptions{})
		if err != nil {
			t.Fatalf("SelectRowsStream() unexpected error: %v", err)
		}
		if !reflect.DeepEqual(gotStream.Indices(), []int{0, 2}) {
			t.Errorf("SelectRowsStream() indices = %v, want [0 2]", gotStream.Indices())
		}
	})

	t.Run("unicode like matching", func(t *testing.T) {
		tests := []struct {
			name        string
			filter      core.Filter
			wantIndices []int
		}{
			{
				name:        "accented uppercase to lowercase",
				filter:      core.Filter{Column: "item-name", Operator: "like", Value: "CAFÉ"},
				wantIndices: []int{0},
			},
			{
				name:        "czech diacritics case insensitive",
				filter:      core.Filter{Column: "Notes", Operator: "like", Value: "ŽLUŤOUČKÝ"},
				wantIndices: []int{2},
			},
			{
				name:        "german umlaut and emoji",
				filter:      core.Filter{Column: "notes", Operator: "like", Value: "über önemli 🚀"},
				wantIndices: []int{0},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := core.SelectRows(headers, rows, []core.Filter{tt.filter})
				if err != nil {
					t.Fatalf("SelectRows() unexpected error: %v", err)
				}
				if !reflect.DeepEqual(got.Indices(), tt.wantIndices) {
					t.Errorf("SelectRows() indices = %v, want %v", got.Indices(), tt.wantIndices)
				}

				gotStream, err := core.SelectRowsStream(headers, rows, []core.Filter{tt.filter}, core.PositionalOptions{})
				if err != nil {
					t.Fatalf("SelectRowsStream() unexpected error: %v", err)
				}
				if !reflect.DeepEqual(gotStream.Indices(), tt.wantIndices) {
					t.Errorf("SelectRowsStream() indices = %v, want %v", gotStream.Indices(), tt.wantIndices)
				}
			})
		}
	})

	t.Run("short rows do not panic and return non-match", func(t *testing.T) {
		// Filter references column index 3 ("Notes"), which is out of bounds for row 3 (len 2).
		filters := []core.Filter{
			{Column: "Notes", Operator: "!=", Value: "nonexistent"},
		}
		got, err := core.SelectRows(headers, rows, filters)
		if err != nil {
			t.Fatalf("SelectRows() unexpected error: %v", err)
		}
		if !reflect.DeepEqual(got.Indices(), []int{0, 1, 2}) {
			t.Errorf("SelectRows() indices = %v, want [0 1 2]", got.Indices())
		}

		gotStream, err := core.SelectRowsStream(headers, rows, filters, core.PositionalOptions{})
		if err != nil {
			t.Fatalf("SelectRowsStream() unexpected error: %v", err)
		}
		if !reflect.DeepEqual(gotStream.Indices(), []int{0, 1, 2}) {
			t.Errorf("SelectRowsStream() indices = %v, want [0 1 2]", gotStream.Indices())
		}
	})

	t.Run("invalid regex error including empty table", func(t *testing.T) {
		filters := []core.Filter{{Column: "ID", Operator: "regex", Value: "[unclosed"}}
		for _, testRows := range [][][]string{rows, nil} {
			_, err := core.SelectRows(headers, testRows, filters)
			if err == nil || !strings.Contains(err.Error(), "invalid regex") {
				t.Errorf("SelectRows(rows=%d) err = %v, want error containing 'invalid regex'", len(testRows), err)
			}
			_, err = core.SelectRowsStream(headers, testRows, filters, core.PositionalOptions{})
			if err == nil || !strings.Contains(err.Error(), "invalid regex") {
				t.Errorf("SelectRowsStream(rows=%d) err = %v, want error containing 'invalid regex'", len(testRows), err)
			}
		}
	})

	t.Run("unknown operator error including empty table", func(t *testing.T) {
		filters := []core.Filter{{Column: "ID", Operator: "~=", Value: "1"}}
		for _, testRows := range [][][]string{rows, nil} {
			_, err := core.SelectRows(headers, testRows, filters)
			if err == nil || !strings.Contains(err.Error(), "unknown operator") {
				t.Errorf("SelectRows(rows=%d) err = %v, want error containing 'unknown operator'", len(testRows), err)
			}
			_, err = core.SelectRowsStream(headers, testRows, filters, core.PositionalOptions{})
			if err == nil || !strings.Contains(err.Error(), "unknown operator") {
				t.Errorf("SelectRowsStream(rows=%d) err = %v, want error containing 'unknown operator'", len(testRows), err)
			}
		}
	})

	t.Run("missing column error including empty table", func(t *testing.T) {
		filters := []core.Filter{{Column: "nonexistent_col", Operator: "==", Value: "1"}}
		for _, testRows := range [][][]string{rows, nil} {
			_, err := core.SelectRows(headers, testRows, filters)
			if err == nil || !strings.Contains(err.Error(), "not found") {
				t.Errorf("SelectRows(rows=%d) err = %v, want error containing 'not found'", len(testRows), err)
			}
			_, err = core.SelectRowsStream(headers, testRows, filters, core.PositionalOptions{})
			if err == nil || !strings.Contains(err.Error(), "not found") {
				t.Errorf("SelectRowsStream(rows=%d) err = %v, want error containing 'not found'", len(testRows), err)
			}
		}
	})
}
func TestInitTableWithOptions_OCC(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "init_occ.md")

	// Creating a brand-new file with empty ifMatch succeeds.
	if err := core.InitTableWithOptions(ctx, filePath, []string{"id", "name"}, core.TableConfig{}, ""); err != nil {
		t.Fatalf("InitTableWithOptions new file failed: %v", err)
	}
	if err := core.AppendRow(ctx, filePath, map[string]string{"id": "1", "name": "Alice"}); err != nil {
		t.Fatalf("AppendRow failed: %v", err)
	}
	initialETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// External frontmatter update changes file ETag.
	if err := core.InitTable(ctx, filePath, []string{"id", "name"}, core.TableConfig{Unique: []string{"id"}}); err != nil {
		t.Fatalf("external InitTable failed: %v", err)
	}
	afterExternal, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	externalETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// Stale ifMatch must fail with PreconditionFailedError and leave file untouched.
	err = core.InitTableWithOptions(ctx, filePath, []string{"id", "name"}, core.TableConfig{Required: []string{"name"}}, initialETag)
	var precondErr *core.PreconditionFailedError
	if !errors.As(err, &precondErr) {
		t.Fatalf("expected PreconditionFailedError, got: %v", err)
	}
	if precondErr.ExpectedETag != initialETag || precondErr.CurrentETag != externalETag {
		t.Fatalf("PreconditionFailedError = (%q, %q), want (%q, %q)", precondErr.ExpectedETag, precondErr.CurrentETag, initialETag, externalETag)
	}
	afterRejected, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(afterRejected) != string(afterExternal) {
		t.Fatalf("file mutated despite PreconditionFailedError:\ngot:\n%s\nwant:\n%s", string(afterRejected), string(afterExternal))
	}

	// Matching ifMatch succeeds.
	if err := core.InitTableWithOptions(ctx, filePath, []string{"id", "name"}, core.TableConfig{Required: []string{"name"}}, externalETag); err != nil {
		t.Fatalf("InitTableWithOptions with matching ETag failed: %v", err)
	}
	cfgParsed, _, err := core.ParseFrontmatterAndContent(ctx, filePath, core.ContentModeNone)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}
	if !reflect.DeepEqual(cfgParsed.Required, []string{"name"}) {
		t.Fatalf("expected Required=[name], got %v", cfgParsed.Required)
	}
}

func TestSortTableActionWithOptions_OCC(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "sort_occ.md")

	initial := "| id | name |\n| --- | --- |\n| 2 | Bob |\n| 1 | Alice |\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	initialETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// External edit changes content.
	external := "| id | name |\n| --- | --- |\n| 2 | Bob |\n| 1 | Alice |\n| 3 | Carol |\n"
	if err := os.WriteFile(filePath, []byte(external), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	externalETag, err := core.ComputeFileETag(filePath)
	if err != nil {
		t.Fatalf("ComputeFileETag failed: %v", err)
	}

	// Stale ifMatch must fail with PreconditionFailedError and not mutate file.
	err = core.SortTableActionWithOptions(ctx, filePath, "id:asc", false, initialETag)
	var precondErr *core.PreconditionFailedError
	if !errors.As(err, &precondErr) {
		t.Fatalf("expected PreconditionFailedError, got: %v", err)
	}
	if precondErr.ExpectedETag != initialETag || precondErr.CurrentETag != externalETag {
		t.Fatalf("PreconditionFailedError = (%q, %q), want (%q, %q)", precondErr.ExpectedETag, precondErr.CurrentETag, initialETag, externalETag)
	}
	afterRejected, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(afterRejected) != external {
		t.Fatalf("file mutated despite PreconditionFailedError:\ngot:\n%s\nwant:\n%s", string(afterRejected), external)
	}

	// Matching ifMatch succeeds and sorts rows.
	if err := core.SortTableActionWithOptions(ctx, filePath, "id:asc", false, externalETag); err != nil {
		t.Fatalf("SortTableActionWithOptions with matching ETag failed: %v", err)
	}
	_, rows, err := core.ParseFrontmatterAndContent(ctx, filePath, core.ContentModeAll)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}
	wantRows := [][]string{{"1", "Alice"}, {"2", "Bob"}, {"3", "Carol"}}
	if !reflect.DeepEqual(rows, wantRows) {
		t.Fatalf("sorted rows = %v, want %v", rows, wantRows)
	}
}
