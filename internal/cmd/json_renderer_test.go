package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pipik-roman/rowlite/internal/core"
)

// referenceRenderJSON reproduces the original encoding/json implementation for differential testing.
func referenceRenderJSON(headers []string, rows [][]string, includeRowIndex bool, matched core.MatchedRows) (string, error) {
	var list []map[string]any
	for i, row := range rows {
		obj := make(map[string]any)
		if includeRowIndex && i < len(matched) {
			obj["__row_index__"] = matched[i].Index
		}
		for colIdx, h := range headers {
			val := ""
			if colIdx < len(row) {
				val = row[colIdx]
			}
			obj[h] = val
		}
		list = append(list, obj)
	}
	if list == nil {
		list = []map[string]any{}
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(list); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// referenceRenderJSONMetadata reproduces the original --include-metadata encoding/json implementation.
func referenceRenderJSONMetadata(cfg core.TableConfig, matched core.MatchedRows, offset int, includeRowIndex bool) (string, error) {
	dataSlice := make([]map[string]any, len(matched))
	for i, mr := range matched {
		obj := make(map[string]any)
		if includeRowIndex {
			obj["__row_index__"] = mr.Index
		}
		for colIdx, h := range cfg.Headers {
			val := ""
			if colIdx < len(mr.Row) {
				val = mr.Row[colIdx]
			}
			obj[h] = val
		}
		dataSlice[i] = obj
	}

	metaResponse := map[string]any{
		"status": "success",
		"meta": map[string]any{
			"etag":              cfg.ETag,
			"total_rows":        cfg.RowCount,
			"returned_rows":     len(matched),
			"offset":            offset,
			"indices_retrieved": matched.Indices(),
		},
		"schema": map[string]any{
			"columns": cfg.Headers,
		},
		"data": dataSlice,
	}

	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(metaResponse); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func TestJSONRenderer_DifferentialParity(t *testing.T) {
	// Build a string containing every single ASCII byte 0x00..0x7f.
	var allASCII strings.Builder
	for b := 0; b < 0x80; b++ {
		allASCII.WriteByte(byte(b))
	}

	// Build a string containing invalid UTF-8 byte sequences.
	invalidUTF8 := string([]byte{
		'a', 0x80, 'b', 0xff, 0xfe, 'c',
		0xc0, 0xaf, // overlong encoding
		0xe2, 0x28, 0xa1, // invalid 3-byte sequence
		0xf0, 0x28, 0x8c, 0xbc, // invalid 4-byte sequence
		0xed, 0xa0, 0x80, // UTF-16 surrogate half
		'z',
	})

	// Build >32 columns to exercise the map-based deduplication path as well.
	wideHeaders := make([]string, 40)
	wideRow := make([]string, 40)
	for i := range wideHeaders {
		wideHeaders[i] = fmt.Sprintf("col_%02d", 40-i)
		wideRow[i] = fmt.Sprintf("val_%02d", i)
	}
	wideHeaders[35] = wideHeaders[5] // duplicate header in wide table

	cases := []struct {
		name            string
		headers         []string
		rows            [][]string
		includeRowIndex bool
		matched         core.MatchedRows
	}{
		{
			name:    "empty_nil_rows",
			headers: []string{"id", "name"},
			rows:    nil,
		},
		{
			name:    "empty_slice_rows",
			headers: []string{"id", "name"},
			rows:    [][]string{},
		},
		{
			name:    "empty_headers_with_rows",
			headers: nil,
			rows:    [][]string{{}, {"extra"}},
		},
		{
			name:            "empty_headers_with_partial_row_index",
			headers:         nil,
			rows:            [][]string{{}, {}},
			includeRowIndex: true,
			matched:         core.MatchedRows{{Index: 7, Row: []string{}}},
		},
		{
			name:    "short_and_wide_rows",
			headers: []string{"z", "a", "m"},
			rows: [][]string{
				{},
				{"only_z"},
				{"z1", "a1"},
				{"z2", "a2", "m2", "ignored_extra"},
			},
		},
		{
			name:    "duplicate_headers_last_column_wins",
			headers: []string{"dup", "keep", "dup", "dup"},
			rows: [][]string{
				{"first", "val", "second", "third"},
				{"first", "val"}, // short row -> last "dup" at colIdx 3 is ""
			},
		},
		{
			name:            "include_row_index",
			headers:         []string{"name", "id"},
			rows:            [][]string{{"Alice", "1"}, {"Bob", "2"}},
			includeRowIndex: true,
			matched: core.MatchedRows{
				{Index: 0, Row: []string{"Alice", "1"}},
				{Index: 42, Row: []string{"Bob", "2"}},
			},
		},
		{
			name:            "header_named_row_index_overrides_synthetic",
			headers:         []string{"name", "__row_index__"},
			rows:            [][]string{{"Alice", "custom-idx"}},
			includeRowIndex: true,
			matched: core.MatchedRows{
				{Index: 5, Row: []string{"Alice", "custom-idx"}},
			},
		},
		{
			name: "quotes_backslashes_html_controls_unicode_invalid_utf8",
			headers: []string{
				`key"with\quotes`,
				"key\nwith\tcontrols\b\f\x00\x1f",
				"<html>&'test'",
				"unicode_\u2028_\u2029_日本語_🚀",
				"bad_" + string([]byte{0xff, 0xfe}),
			},
			rows: [][]string{
				{
					allASCII.String(),
					"line1\nline2\r\n\t\"quoted\"\\slash\b\f\x00\x0b\x1f\x7f",
					"<script>alert('x') & a > b</script>",
					"sep1:\u2028 sep2:\u2029 emoji:🚀⚠️ CJK:日本語 café",
					invalidUTF8,
				},
			},
		},
		{
			name:            "wide_table_over_32_columns_with_duplicate",
			headers:         wideHeaders,
			rows:            [][]string{wideRow},
			includeRowIndex: true,
			matched:         core.MatchedRows{{Index: 99, Row: wideRow}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, err := referenceRenderJSON(tc.headers, tc.rows, tc.includeRowIndex, tc.matched)
			if err != nil {
				t.Fatalf("reference encoder failed: %v", err)
			}

			var got bytes.Buffer
			renderer := JSONRenderer{
				IncludeRowIndex: tc.includeRowIndex,
				Matched:         tc.matched,
			}
			if err := renderer.Render(&got, tc.headers, tc.rows); err != nil {
				t.Fatalf("JSONRenderer.Render failed: %v", err)
			}

			if got.String() != want {
				t.Errorf("byte-for-byte mismatch:\n--- GOT ---\n%q\n--- WANT ---\n%q", got.String(), want)
			}
		})
	}
}

func TestWriteJSONMetadataResponse_DifferentialParity(t *testing.T) {
	cases := []struct {
		name            string
		cfg             core.TableConfig
		matched         core.MatchedRows
		offset          int
		includeRowIndex bool
	}{
		{
			name: "empty_matched_rows",
			cfg: core.TableConfig{
				Headers:  []string{"id", "name"},
				ETag:     "sha256:abc123",
				RowCount: 0,
			},
			matched: core.MatchedRows{},
			offset:  0,
		},
		{
			name: "multiple_rows_with_row_index_and_offset",
			cfg: core.TableConfig{
				Headers:  []string{"z", "a", "dup", "dup"},
				ETag:     `etag"with\special<chars>&\u2028`,
				RowCount: 100,
			},
			matched: core.MatchedRows{
				{Index: 10, Row: []string{"z0", "a0", "d1", "d2"}},
				{Index: 25, Row: []string{"line\nbreak", "<html>&"}},
			},
			offset:          10,
			includeRowIndex: true,
		},
		{
			name: "nil_headers_and_empty_headers",
			cfg: core.TableConfig{
				Headers:  nil,
				ETag:     "e1",
				RowCount: 0,
			},
			matched: core.MatchedRows{},
		},
		{
			name: "empty_non_nil_headers",
			cfg: core.TableConfig{
				Headers:  []string{},
				ETag:     "e2",
				RowCount: 1,
			},
			matched: core.MatchedRows{{Index: 0, Row: []string{}}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, err := referenceRenderJSONMetadata(tc.cfg, tc.matched, tc.offset, tc.includeRowIndex)
			if err != nil {
				t.Fatalf("reference metadata encoder failed: %v", err)
			}

			var got bytes.Buffer
			if err := writeJSONMetadataResponse(&got, tc.cfg, tc.matched, tc.offset, tc.includeRowIndex); err != nil {
				t.Fatalf("writeJSONMetadataResponse failed: %v", err)
			}

			if got.String() != want {
				t.Errorf("byte-for-byte mismatch:\n--- GOT ---\n%q\n--- WANT ---\n%q", got.String(), want)
			}
		})
	}
}

func TestListCmd_JSONMetadata_DifferentialCLI(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "meta_diff.md")

	initCmd := NewInitCmd()
	initCmd.SetOut(io.Discard)
	initCmd.SetErr(io.Discard)
	initCmd.SetArgs([]string{dbPath, "--columns", "z_col,a_col,note"})
	if err := initCmd.Execute(); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	rowsToAppend := []string{
		`{"z_col":"1","a_col":"Alice","note":"<tag> & \"quotes\""}`,
		`{"z_col":"2","a_col":"Bob","note":"emoji 🚀 日本語"}`,
	}
	for _, r := range rowsToAppend {
		appCmd := NewAppendCmd()
		appCmd.SetOut(io.Discard)
		appCmd.SetErr(io.Discard)
		appCmd.SetArgs([]string{dbPath, r})
		if err := appCmd.Execute(); err != nil {
			t.Fatalf("append failed: %v", err)
		}
	}

	cfg, matched, err := core.ScanAndSelect(t.Context(), dbPath, nil, core.PositionalOptions{
		Offset:           1,
		IncludeRowNumber: true,
	})
	if err != nil {
		t.Fatalf("ScanAndSelect failed: %v", err)
	}

	want, err := referenceRenderJSONMetadata(cfg, matched, 1, true)
	if err != nil {
		t.Fatalf("reference metadata encoder failed: %v", err)
	}

	listCmd := NewListCmd()
	var got bytes.Buffer
	listCmd.SetOut(&got)
	listCmd.SetErr(io.Discard)
	listCmd.SetArgs([]string{dbPath, "--format", "json", "--include-metadata", "--include-row-number", "--offset=1"})
	if err := listCmd.Execute(); err != nil {
		t.Fatalf("list command failed: %v", err)
	}

	if got.String() != want {
		t.Errorf("CLI --include-metadata mismatch:\n--- GOT ---\n%s\n--- WANT ---\n%s", got.String(), want)
	}
}

type failingWriter struct {
	limit int
	n     int
	err   error
}

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.n+len(p) > f.limit {
		return 0, f.err
	}
	f.n += len(p)
	return len(p), nil
}

func TestJSONRenderer_WriteErrorPropagation(t *testing.T) {
	sentinel := errors.New("disk full")
	headers := []string{"id", "name"}
	rows := [][]string{{"1", "Alice"}}

	err := (JSONRenderer{}).Render(&failingWriter{limit: 0, err: sentinel}, headers, rows)
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected error %v, got %v", sentinel, err)
	}

	cfg := core.TableConfig{Headers: headers, ETag: "e1", RowCount: 1}
	matched := core.MatchedRows{{Index: 0, Row: rows[0]}}
	err = writeJSONMetadataResponse(&failingWriter{limit: 0, err: sentinel}, cfg, matched, 0, true)
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected metadata error %v, got %v", sentinel, err)
	}
}

func makeBenchmarkDataset(numRows, numCols int) ([]string, [][]string, core.MatchedRows) {
	headers := make([]string, numCols)
	for c := range numCols {
		headers[c] = "col_" + strconv.Itoa(numCols-c)
	}
	rows := make([][]string, numRows)
	matched := make(core.MatchedRows, numRows)
	for r := range numRows {
		row := make([]string, numCols)
		for c := range numCols {
			row[c] = "value_" + strconv.Itoa(r) + "_" + strconv.Itoa(c)
		}
		rows[r] = row
		matched[r] = core.MatchedRow{Index: r, Row: row}
	}
	return headers, rows, matched
}

func BenchmarkJSONRenderer_10k(b *testing.B) {
	headers, rows, _ := makeBenchmarkDataset(10_000, 8)
	renderer := JSONRenderer{}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := renderer.Render(io.Discard, headers, rows); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJSONRenderer_10k_WithRowIndex(b *testing.B) {
	headers, rows, matched := makeBenchmarkDataset(10_000, 8)
	renderer := JSONRenderer{
		IncludeRowIndex: true,
		Matched:         matched,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := renderer.Render(io.Discard, headers, rows); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJSONMetadata_10k(b *testing.B) {
	headers, _, matched := makeBenchmarkDataset(10_000, 8)
	cfg := core.TableConfig{
		Headers:  headers,
		ETag:     "sha256:benchmark-etag",
		RowCount: len(matched),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := writeJSONMetadataResponse(io.Discard, cfg, matched, 0, true); err != nil {
			b.Fatal(err)
		}
	}
}
