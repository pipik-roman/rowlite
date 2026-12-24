package core

import (
	"testing"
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
