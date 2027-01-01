package core

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// CoerceValue converts a supported JSON/Go primitive value into a standard
// Markdown table cell string representation.
//
// Coercion rules:
//   - nil -> "" (empty cell)
//   - string -> unchanged
//   - bool -> "true" or "false" (lowercase)
//   - json.Number -> exact integer token, or non-scientific decimal string for floats/exponents
//   - integer types -> formatted decimal string
//   - float32/float64 -> formatted decimal string via strconv.FormatFloat ('f', -1, bitSize)
//   - slices/maps/other -> returns an error (nested structures cannot be stored in table cells)
func CoerceValue(v any) (string, error) {
	if v == nil {
		return "", nil
	}

	switch val := v.(type) {
	case string:
		return val, nil
	case bool:
		return strconv.FormatBool(val), nil
	case json.Number:
		return coerceJSONNumber(val)
	case int:
		return strconv.Itoa(val), nil
	case int8:
		return strconv.FormatInt(int64(val), 10), nil
	case int16:
		return strconv.FormatInt(int64(val), 10), nil
	case int32:
		return strconv.FormatInt(int64(val), 10), nil
	case int64:
		return strconv.FormatInt(val, 10), nil
	case uint:
		return strconv.FormatUint(uint64(val), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(val), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(val), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(val), 10), nil
	case uint64:
		return strconv.FormatUint(val, 10), nil
	case float32:
		f := float64(val)
		if math.IsNaN(f) {
			return "", fmt.Errorf("invalid float value: NaN")
		}
		if math.IsInf(f, 0) {
			return "", fmt.Errorf("invalid float value: infinity (%v)", val)
		}
		return strconv.FormatFloat(f, 'f', -1, 32), nil
	case float64:
		if math.IsNaN(val) {
			return "", fmt.Errorf("invalid float value: NaN")
		}
		if math.IsInf(val, 0) {
			return "", fmt.Errorf("invalid float value: infinity (%v)", val)
		}
		return strconv.FormatFloat(val, 'f', -1, 64), nil
	case map[string]any, []any:
		return "", fmt.Errorf("unsupported cell value type %T: nested objects and arrays cannot be stored in table cells", v)
	default:
		return "", fmt.Errorf("unsupported cell value type %T: only scalar values can be stored in table cells", v)
	}
}

// coerceJSONNumber validates a json.Number token and formats it as a decimal string
// without float64 integer truncation or scientific notation where representable.
func coerceJSONNumber(val json.Number) (string, error) {
	s := val.String()
	if s == "" || strings.TrimSpace(s) != s || (s[0] != '-' && (s[0] < '0' || s[0] > '9')) || !json.Valid([]byte(s)) {
		return "", fmt.Errorf("invalid json.Number value: %q", s)
	}
	if !strings.ContainsAny(s, ".eE") {
		return s, nil
	}
	if !strings.ContainsAny(s, "eE") {
		intPart, fracPart, ok := strings.Cut(s, ".")
		if ok {
			trimmedFrac := strings.TrimRight(fracPart, "0")
			if trimmedFrac == "" {
				return intPart, nil
			}
			return intPart + "." + trimmedFrac, nil
		}
	}
	if f, err := val.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	}
	return s, nil
}

// CoerceRow converts a map of raw primitive values into a map of table cell strings.
func CoerceRow(raw map[string]any) (map[string]string, error) {
	if raw == nil {
		return nil, nil
	}
	result := make(map[string]string, len(raw))
	for k, v := range raw {
		coerced, err := CoerceValue(v)
		if err != nil {
			return nil, fmt.Errorf("column %q: %w", k, err)
		}
		result[k] = coerced
	}
	return result, nil
}

// ParseJSONRow parses a single JSON object string into a map of strings using token-preserving number decoding.
func ParseJSONRow(input string) (map[string]string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, fmt.Errorf("empty JSON input")
	}

	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()

	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("invalid row JSON: %w", err)
	}
	if raw == nil {
		return nil, fmt.Errorf("invalid row JSON: expected JSON object, got null")
	}

	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("invalid row JSON: unexpected trailing data")
	}

	return CoerceRow(raw)
}

// ParseJSONRows parses a single JSON object or JSON array of objects into a slice of string maps with type coercion.
func ParseJSONRows(input string) ([]map[string]string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, fmt.Errorf("empty JSON input")
	}

	// Single JSON object
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		row, err := ParseJSONRow(trimmed)
		if err != nil {
			return nil, err
		}
		return []map[string]string{row}, nil
	}

	// JSON array of objects
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()

		var rawList []map[string]any
		if err := dec.Decode(&rawList); err != nil {
			return nil, fmt.Errorf("invalid rows JSON array: %w", err)
		}

		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			return nil, fmt.Errorf("invalid rows JSON array: unexpected trailing data")
		}

		rows := make([]map[string]string, 0, len(rawList))
		for idx, raw := range rawList {
			if raw == nil {
				return nil, fmt.Errorf("row %d: expected JSON object, got null", idx)
			}
			row, err := CoerceRow(raw)
			if err != nil {
				return nil, fmt.Errorf("row %d: %w", idx, err)
			}
			rows = append(rows, row)
		}
		return rows, nil
	}

	return nil, fmt.Errorf("input is neither a JSON object nor a JSON array")
}
