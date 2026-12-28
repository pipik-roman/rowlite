package cmd

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestGFMRenderer_BasicAndEscaping(t *testing.T) {
	tests := []struct {
		name       string
		alignments []string
		headers    []string
		rows       [][]string
		want       string
	}{
		{
			name:    "basic table with default alignments",
			headers: []string{"id", "name", "role"},
			rows: [][]string{
				{"1", "Alice", "admin"},
				{"2", "Bob", "user"},
			},
			want: "| id | name | role |\n" +
				"| --- | --- | --- |\n" +
				"| 1 | Alice | admin |\n" +
				"| 2 | Bob | user |\n",
		},
		{
			name:       "pipe and backslash escaping in headers and cells",
			alignments: []string{":---", "---:", ":---:"},
			headers:    []string{`a|b`, `c\d`, `e\|f`},
			rows: [][]string{
				{`foo | bar`, `path\to\file`, `combo \| \\ ||`},
				{`|`, `\`, ``},
			},
			want: `| a\|b | c\\d | e\\\|f |` + "\n" +
				`| :--- | ---: | :---: |` + "\n" +
				`| foo \| bar | path\\to\\file | combo \\\| \\\\ \|\| |` + "\n" +
				`| \| | \\ |  |` + "\n",
		},
		{
			name:       "alignment fallback to dashes when missing or whitespace",
			alignments: []string{":---", "   ", ""},
			headers:    []string{"c1", "c2", "c3", "c4"},
			rows: [][]string{
				{"v1", "v2", "v3", "v4"},
			},
			want: "| c1 | c2 | c3 | c4 |\n" +
				"| :--- | --- | --- | --- |\n" +
				"| v1 | v2 | v3 | v4 |\n",
		},
		{
			name:       "empty rows still emit header and separator",
			alignments: []string{":---", "---:"},
			headers:    []string{"id", "count"},
			rows:       nil,
			want: "| id | count |\n" +
				"| :--- | ---: |\n",
		},
		{
			name:    "empty rows slice with no alignments",
			headers: []string{"only"},
			rows:    [][]string{},
			want: "| only |\n" +
				"| --- |\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			r := GFMRenderer{Alignments: tt.alignments}
			if err := r.Render(&buf, tt.headers, tt.rows); err != nil {
				t.Fatalf("GFMRenderer.Render() unexpected error: %v", err)
			}
			if got := buf.String(); got != tt.want {
				t.Errorf("GFMRenderer.Render() mismatch:\n--- GOT ---\n%q\n--- WANT ---\n%q", got, tt.want)
			}
		})
	}
}

func TestGFMRenderer_WriteErrorPropagation(t *testing.T) {
	sentinel := errors.New("disk full")

	t.Run("flush error on small table", func(t *testing.T) {
		headers := []string{"id", "name"}
		rows := [][]string{{"1", "Alice"}}
		err := (GFMRenderer{}).Render(&failingWriter{limit: 0, err: sentinel}, headers, rows)
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected error %v, got %v", sentinel, err)
		}
	})

	t.Run("flush error on empty table", func(t *testing.T) {
		headers := []string{"id", "name"}
		err := (GFMRenderer{}).Render(&failingWriter{limit: 0, err: sentinel}, headers, nil)
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected error %v, got %v", sentinel, err)
		}
	})

	t.Run("mid-stream write error on large table", func(t *testing.T) {
		headers, rows, _ := makeBenchmarkDataset(2_000, 8)
		// Allow the first 64 KiB flush to succeed, then fail on the next flush.
		err := (GFMRenderer{}).Render(&failingWriter{limit: gfmStreamBufferSize, err: sentinel}, headers, rows)
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected mid-stream error %v, got %v", sentinel, err)
		}
	})
}

type countingWriter struct {
	writes int
	bytes  int
	buf    bytes.Buffer
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.writes++
	c.bytes += len(p)
	return c.buf.Write(p)
}

func TestGFMRenderer_BatchedWrites10k(t *testing.T) {
	headers, rows, _ := makeBenchmarkDataset(10_000, 8)
	cw := &countingWriter{}

	if err := (GFMRenderer{}).Render(cw, headers, rows); err != nil {
		t.Fatalf("GFMRenderer.Render() unexpected error: %v", err)
	}

	// Verify output line count: 1 header + 1 separator + 10,000 data rows = 10,002 lines.
	lines := strings.Count(cw.buf.String(), "\n")
	if lines != 10_002 {
		t.Fatalf("expected 10002 lines, got %d", lines)
	}

	// With a 64 KiB bufio.Writer, ~1.2 MiB of output should take ~20 writes,
	// nowhere near the 10,002 unbuffered per-row writes.
	maxExpectedWrites := (cw.bytes / gfmStreamBufferSize) + 2
	if cw.writes > maxExpectedWrites {
		t.Fatalf("expected batched writes <= %d, got %d (total bytes: %d)", maxExpectedWrites, cw.writes, cw.bytes)
	}
	if cw.writes == 0 {
		t.Fatalf("expected at least 1 write, got 0")
	}
}

func BenchmarkGFMRenderer_10k(b *testing.B) {
	headers, rows, _ := makeBenchmarkDataset(10_000, 8)
	renderer := GFMRenderer{}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := renderer.Render(io.Discard, headers, rows); err != nil {
			b.Fatal(err)
		}
	}
}
