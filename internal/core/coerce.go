package core

import "fmt"

// CoerceValue coerces a primitive value (string, number, bool, nil) into its standard string representation.
func CoerceValue(v any) (string, error) {
	return "", fmt.Errorf("not implemented: CoerceValue")
}

// CoerceRow coerces a map of raw values into a map of string values.
func CoerceRow(raw map[string]any) (map[string]string, error) {
	return nil, fmt.Errorf("not implemented: CoerceRow")
}

// ParseJSONRow parses a JSON object string into a map of strings with type coercion.
func ParseJSONRow(input string) (map[string]string, error) {
	return nil, fmt.Errorf("not implemented: ParseJSONRow")
}

// ParseJSONRows parses a JSON object or JSON array string into a slice of string maps with type coercion.
func ParseJSONRows(input string) ([]map[string]string, error) {
	return nil, fmt.Errorf("not implemented: ParseJSONRows")
}
