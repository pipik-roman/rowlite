package core_test

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/pipik-roman/rowlite/internal/core"
)

func TestCoerceValue(t *testing.T) {
	tests := []struct {
		name      string
		input     any
		want      string
		wantErr   bool
		errSubstr string
	}{
		// Null / nil
		{name: "nil", input: nil, want: ""},

		// Strings
		{name: "simple string", input: "hello", want: "hello"},
		{name: "empty string", input: "", want: ""},
		{name: "numeric string preserved", input: "103", want: "103"},

		// Booleans
		{name: "bool true", input: true, want: "true"},
		{name: "bool false", input: false, want: "false"},

		// json.Number
		{name: "json.Number integer", input: json.Number("103"), want: "103"},
		{name: "json.Number large 64-bit int", input: json.Number("9007199254740993"), want: "9007199254740993"},
		{name: "json.Number float", input: json.Number("4.5"), want: "4.5"},
		{name: "json.Number zero", input: json.Number("0"), want: "0"},
		{name: "json.Number negative", input: json.Number("-42"), want: "-42"},

		// Go standard integers
		{name: "int", input: int(42), want: "42"},
		{name: "int8", input: int8(8), want: "8"},
		{name: "int16", input: int16(16), want: "16"},
		{name: "int32", input: int32(32), want: "32"},
		{name: "int64 max", input: int64(9223372036854775807), want: "9223372036854775807"},
		{name: "uint", input: uint(42), want: "42"},
		{name: "uint8", input: uint8(8), want: "8"},
		{name: "uint16", input: uint16(16), want: "16"},
		{name: "uint32", input: uint32(32), want: "32"},
		{name: "uint64 max", input: uint64(18446744073709551615), want: "18446744073709551615"},

		// Floats (no scientific notation)
		{name: "float64 standard", input: float64(4.5), want: "4.5"},
		{name: "float64 integer value", input: float64(103.0), want: "103"},
		{name: "float64 one million (no scientific notation)", input: float64(1000000.0), want: "1000000"},
		{name: "float32", input: float32(3.14), want: "3.14"},
		{name: "float64 NaN", input: math.NaN(), wantErr: true, errSubstr: "NaN"},
		{name: "float64 +Inf", input: math.Inf(1), wantErr: true, errSubstr: "infinity"},
		{name: "float64 -Inf", input: math.Inf(-1), wantErr: true, errSubstr: "infinity"},

		// Negative control: Complex nested structures rejected
		{name: "nested slice", input: []any{1, 2}, wantErr: true, errSubstr: "nested objects and arrays cannot be stored"},
		{name: "nested map", input: map[string]any{"a": 1}, wantErr: true, errSubstr: "nested objects and arrays cannot be stored"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := core.CoerceValue(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("CoerceValue(%v) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if tt.wantErr {
				if tt.errSubstr != "" && !strings.Contains(err.Error(), tt.errSubstr) {
					t.Errorf("CoerceValue(%v) error = %q, want substring %q", tt.input, err.Error(), tt.errSubstr)
				}
				return
			}
			if got != tt.want {
				t.Errorf("CoerceValue(%v) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestCoerceRow(t *testing.T) {
	// nil map returns nil, nil
	gotNil, err := core.CoerceRow(nil)
	if err != nil {
		t.Fatalf("CoerceRow(nil) unexpected error: %v", err)
	}
	if gotNil != nil {
		t.Errorf("CoerceRow(nil) = %v, want nil", gotNil)
	}

	// Heterogeneous map with numbers, booleans, null, strings
	raw := map[string]any{
		"count":  json.Number("10"),
		"active": true,
		"note":   nil,
		"name":   "test",
		"score":  float64(9.5),
	}
	got, err := core.CoerceRow(raw)
	if err != nil {
		t.Fatalf("CoerceRow failed: %v", err)
	}
	want := map[string]string{
		"count":  "10",
		"active": "true",
		"note":   "",
		"name":   "test",
		"score":  "9.5",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CoerceRow() = %+v, want %+v", got, want)
	}

	// Nested structure returns error with column name
	nested := map[string]any{
		"tags": []any{"a", "b"},
	}
	_, err = core.CoerceRow(nested)
	if err == nil {
		t.Errorf("expected error for nested slice in CoerceRow, got nil")
	} else if !strings.Contains(err.Error(), "tags") {
		t.Errorf("expected error to mention column 'tags', got: %v", err)
	}
}

func TestParseJSONRow(t *testing.T) {
	// Valid JSON with mixed primitives
	input := `{"impressions": 103, "reactions": 4, "active": true, "note": null, "title": "post"}`
	got, err := core.ParseJSONRow(input)
	if err != nil {
		t.Fatalf("ParseJSONRow failed: %v", err)
	}
	want := map[string]string{
		"impressions": "103",
		"reactions":   "4",
		"active":      "true",
		"note":        "",
		"title":       "post",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseJSONRow() = %+v, want %+v", got, want)
	}

	// Large 64-bit integer (> 2^53 - 1)
	largeInput := `{"id": 9007199254740993}`
	gotLarge, err := core.ParseJSONRow(largeInput)
	if err != nil {
		t.Fatalf("ParseJSONRow large int failed: %v", err)
	}
	if gotLarge["id"] != "9007199254740993" {
		t.Errorf("expected large int '9007199254740993', got %q", gotLarge["id"])
	}

	// Empty string returns error
	_, err = core.ParseJSONRow("")
	if err == nil {
		t.Errorf("expected error for empty string in ParseJSONRow")
	}

	// Malformed JSON returns error
	_, err = core.ParseJSONRow(`{invalid json}`)
	if err == nil {
		t.Errorf("expected error for malformed JSON in ParseJSONRow")
	}

	// Nested JSON object returns error
	_, err = core.ParseJSONRow(`{"meta": {"nested": true}}`)
	if err == nil {
		t.Errorf("expected error for nested object in ParseJSONRow")
	}
}

func TestParseJSONRows(t *testing.T) {
	// Single JSON object
	single := `{"id": 1, "active": true}`
	gotSingle, err := core.ParseJSONRows(single)
	if err != nil {
		t.Fatalf("ParseJSONRows single object failed: %v", err)
	}
	wantSingle := []map[string]string{{"id": "1", "active": "true"}}
	if !reflect.DeepEqual(gotSingle, wantSingle) {
		t.Errorf("ParseJSONRows single = %+v, want %+v", gotSingle, wantSingle)
	}

	// JSON array of objects with mixed primitive types
	array := `[{"id": 1, "reactions": 4, "score": 9.5}, {"id": 2, "reactions": 0, "active": false}]`
	gotArray, err := core.ParseJSONRows(array)
	if err != nil {
		t.Fatalf("ParseJSONRows array failed: %v", err)
	}
	wantArray := []map[string]string{
		{"id": "1", "reactions": "4", "score": "9.5"},
		{"id": "2", "reactions": "0", "active": "false"},
	}
	if !reflect.DeepEqual(gotArray, wantArray) {
		t.Errorf("ParseJSONRows array = %+v, want %+v", gotArray, wantArray)
	}

	// Invalid JSON array returns error
	_, err = core.ParseJSONRows(`[{"id": 1}, invalid]`)
	if err == nil {
		t.Errorf("expected error for invalid JSON array in ParseJSONRows")
	}

	// Array with nested structure returns error
	_, err = core.ParseJSONRows(`[{"id": 1, "tags": ["a", "b"]}]`)
	if err == nil {
		t.Errorf("expected error for array with nested structure in ParseJSONRows")
	}
}

func TestParseJSONRow_RejectsNull(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "bare null", input: "null"},
		{name: "whitespace-padded null", input: "  null  "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row, err := core.ParseJSONRow(tt.input)
			if err == nil {
				t.Fatalf("ParseJSONRow(%q) returned nil error with row=%v; expected error rejecting null", tt.input, row)
			}
			if !strings.Contains(strings.ToLower(err.Error()), "null") {
				t.Errorf("ParseJSONRow(%q) error = %q, expected message mentioning 'null'", tt.input, err.Error())
			}
		})
	}
}

func TestParseJSONRows_RejectsNullElements(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		errSubstr string
	}{
		{
			name:      "single null element in array",
			input:     `[null]`,
			errSubstr: "null",
		},
		{
			name:      "valid object followed by null element in array",
			input:     `[{"id": 1}, null]`,
			errSubstr: "row 1",
		},
		{
			name:      "top-level null",
			input:     `null`,
			errSubstr: "neither a JSON object nor a JSON array",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := core.ParseJSONRows(tt.input)
			if err == nil {
				t.Fatalf("ParseJSONRows(%q) returned nil error with rows=%v; expected fail-fast error", tt.input, rows)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.errSubstr)) {
				t.Errorf("ParseJSONRows(%q) error = %q, expected substring %q", tt.input, err.Error(), tt.errSubstr)
			}
		})
	}
}
