package core

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestGetFuzzySuggestion_DynamicDistanceAndSubToken(t *testing.T) {
	tests := []struct {
		name     string
		headers  []string
		target   string
		expected string
	}{
		{
			name:     "Scenario 4 root cause: suffix omission (Category vs Category Name)",
			headers:  []string{"Task ID", "Task Description", "Category Name", "Priority Level"},
			target:   "Category",
			expected: "Category Name",
		},
		{
			name:     "Discrete word-token match: Priority in Priority Level",
			headers:  []string{"Priority Level", "Status State"},
			target:   "Priority",
			expected: "Priority Level",
		},
		{
			name:     "Multi-word column token match: Item in Item Name",
			headers:  []string{"Item Name", "ID", "Price"},
			target:   "Item",
			expected: "Item Name",
		},
		{
			name:     "Classical typo: edit distance within threshold",
			headers:  []string{"Tags", "Status"},
			target:   "tagss",
			expected: "Tags",
		},
		{
			name:     "Scaled edit distance: length 10 threshold max(2, 10/3)=3",
			headers:  []string{"Task Description"},
			target:   "Dscription",
			expected: "Task Description",
		},
		{
			name:     "Multiple candidate tie: Category matches Category Name and Category Code",
			headers:  []string{"Category Name", "Category Code"},
			target:   "Category",
			expected: `"Category Name" or "Category Code"`,
		},
		{
			name:     "Negative control: completely disjoint target yields empty suggestion",
			headers:  []string{"Task ID", "Category Name"},
			target:   "xyz123",
			expected: "",
		},
		{
			name:     "Negative control: empty target string yields empty suggestion",
			headers:  []string{"Task ID", "Category Name"},
			target:   "",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getFuzzySuggestion(tt.headers, tt.target)
			if got != tt.expected {
				t.Errorf("getFuzzySuggestion(%v, %q) = %q; want %q", tt.headers, tt.target, got, tt.expected)
			}
		})
	}
}

func TestLevenshteinWithLimit(t *testing.T) {
	tests := []struct {
		name    string
		s, t    string
		maxDist int
		want    int
	}{
		{name: "identical strings", s: "status", t: "status", maxDist: 2, want: 0},
		{name: "identical with maxDist 0", s: "status", t: "status", maxDist: 0, want: 0},
		{name: "different with maxDist 0", s: "status", t: "statux", maxDist: 0, want: 1},
		{name: "negative maxDist", s: "a", t: "a", maxDist: -1, want: 0},
		{name: "empty source within limit", s: "", t: "abc", maxDist: 3, want: 3},
		{name: "empty target within limit", s: "abc", t: "", maxDist: 3, want: 3},
		{name: "empty source over limit", s: "", t: "abcd", maxDist: 3, want: 4},
		{name: "length diff exceeds limit", s: "a", t: "abcdef", maxDist: 2, want: 3},
		{name: "single insertion", s: "tags", t: "tagss", maxDist: 2, want: 1},
		{name: "single deletion swapped", s: "tagss", t: "tags", maxDist: 2, want: 1},
		{name: "exact boundary match", s: "kitten", t: "sitting", maxDist: 3, want: 3},
		{name: "row min early exit", s: "kitten", t: "sitting", maxDist: 2, want: 3},
		{name: "completely disjoint early exit", s: "aaaaaa", t: "bbbbbb", maxDist: 2, want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := levenshteinWithLimit(tt.s, tt.t, tt.maxDist)
			if got != tt.want {
				t.Errorf("levenshteinWithLimit(%q, %q, %d) = %d; want %d", tt.s, tt.t, tt.maxDist, got, tt.want)
			}
		})
	}
}

func TestGetFuzzySuggestion_LengthCapsAndMixedHeaders(t *testing.T) {
	longHeader := strings.Repeat("a", maxFuzzyLen+10)
	longTarget := strings.Repeat("b", maxFuzzyLen+10)

	// Oversized target skips Levenshtein and yields no suggestion.
	if got := getFuzzySuggestion([]string{"Status", "Tags"}, longTarget); got != "" {
		t.Errorf("expected empty suggestion for oversized target, got %q", got)
	}

	// Oversized header is skipped, while normal headers still receive fuzzy suggestions.
	if got := getFuzzySuggestion([]string{longHeader, "Status"}, "statux"); got != "Status" {
		t.Errorf("expected suggestion %q alongside oversized header, got %q", "Status", got)
	}

	// Ties across multiple headers at the same best distance still return all tied matches.
	if got := getFuzzySuggestion([]string{"Cat", "Car"}, "Cap"); got != `"Cat" or "Car"` {
		t.Errorf("expected tied suggestions %q, got %q", `"Cat" or "Car"`, got)
	}
}

func TestResolveColumn_LongHeaderAndTargetBoundedResources(t *testing.T) {
	longHeader := strings.Repeat("a", 6000)
	longTarget := strings.Repeat("b", 6000)
	headers := []string{longHeader}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	start := time.Now()
	idx, col, err := ResolveColumn(headers, longTarget)
	elapsed := time.Since(start)

	runtime.ReadMemStats(&after)

	if err == nil {
		t.Fatalf("expected error for unrecognized column, got idx=%d col=%q", idx, col)
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected error to mention 'not found', got: %v", err)
	}
	if strings.Contains(err.Error(), "Did you mean") {
		t.Errorf("expected no fuzzy suggestion for oversized column, got: %v", err)
	}
	if elapsed > time.Second {
		t.Errorf("ResolveColumn took too long: %v (want < 1s)", elapsed)
	}
	allocatedBytes := after.TotalAlloc - before.TotalAlloc
	const maxAllowedAlloc = 10 * 1024 * 1024 // 10 MiB
	if allocatedBytes > maxAllowedAlloc {
		t.Errorf("ResolveColumn allocated %d bytes (want <= %d bytes)", allocatedBytes, maxAllowedAlloc)
	}
}
