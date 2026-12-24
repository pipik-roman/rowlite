package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"math"
	"os"
	"strings"

	"github.com/adrg/frontmatter"
)

// RowActionType specifies the operation to perform on the table output stream.
type RowActionType int

const (
	ActionKeep RowActionType = iota
	ActionInsert
	ActionUpdate
	ActionDelete
)

// RowAction represents a single, self-contained row operation in the output stream.
type RowAction struct {
	Type           RowActionType
	Cells          []string          // Mutated or inserted cell values (for ActionUpdate and ActionInsert)
	JournalOp      string            // "APPEND", "INSERT", "UPDATE", "DELETE"
	JournalPayload map[string]string // Audit/journal metadata
}

// RowTransformer is invoked for each table data row (physicalRowIdx >= 0, cells != nil),
// and once at the table boundary (physicalRowIdx = totalExistingRows, cells = nil) for trailing inserts or appends.
// It returns an ordered slice of actions executed sequentially in the output stream.
type RowTransformer func(physicalRowIdx int, cells []string) ([]RowAction, error)

// StreamTransformTable streams a GFM table file line-by-line into a temporary workfile,
// validating table structure strictly, executing sequential actions via transformer, and atomically swapping the file.
// It preserves all pre-table frontmatter/headers/prose and post-table content verbatim.
func StreamTransformTable(
	ctx context.Context,
	filePath string,
	cfg TableConfig,
	transformer RowTransformer,
) (affectedCount int, err error) {
	_, _, headerLineNum, err := ScanTableHeaders(ctx, filePath)
	if err != nil {
		return 0, err
	}

	sourceFile, err := os.Open(filePath)
	if err != nil {
		return 0, err
	}
	defer func() {
		if sourceFile != nil {
			_ = sourceFile.Close()
		}
	}()

	tempFile, tempPath, err := createAtomicTempFile(filePath, 0644)
	if err != nil {
		return 0, err
	}
	renamed := false
	defer func() {
		if tempFile != nil {
			_ = tempFile.Close()
		}
		if !renamed {
			_ = os.Remove(tempPath)
		}
	}()

	writer := bufio.NewWriter(tempFile)
	scanner := bufio.NewScanner(sourceFile)

	type journalEntry struct {
		op      string
		rowKey  string
		payload map[string]string
	}
	var journalEntries []journalEntry

	lineNum := 0
	physicalRowIdx := 0
	tableEnded := false

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()

		// 1. Pre-table lines (frontmatter, markdown headers, prose)
		if lineNum < headerLineNum {
			if _, err := writer.WriteString(line + "\n"); err != nil {
				return 0, err
			}
			continue
		}

		// 2. Table header and separator lines
		if lineNum == headerLineNum {
			if _, err := writer.WriteString(FormatGFMLine(cfg.Headers) + "\n"); err != nil {
				return 0, err
			}
			continue
		}
		if lineNum == headerLineNum+1 {
			if _, err := writer.WriteString(FormatGFMLine(cfg.Alignments) + "\n"); err != nil {
				return 0, err
			}
			continue
		}

		// 3. Post-table lines (after table ends)
		if tableEnded {
			if _, err := writer.WriteString(line + "\n"); err != nil {
				return 0, err
			}
			continue
		}

		trimmed := strings.TrimSpace(line)
		if !isTableRow(trimmed) {
			tableEnded = true

			// Trigger table boundary action (e.g. trailing inserts/appends) before writing post-table line
			boundaryActions, err := transformer(physicalRowIdx, nil)
			if err != nil {
				return 0, err
			}
			for _, action := range boundaryActions {
				if action.Type == ActionInsert {
					if len(action.Cells) != len(cfg.Headers) {
						return 0, fmt.Errorf("inconsistent column count in table tail insert: got %d columns, expected %d", len(action.Cells), len(cfg.Headers))
					}
					if _, err := writer.WriteString(FormatGFMLine(action.Cells) + "\n"); err != nil {
						return 0, err
					}
					affectedCount++
					if cfg.JournalLog != "" && action.JournalOp != "" {
						fullMap := make(map[string]string, len(cfg.Headers))
						for cIdx, h := range cfg.Headers {
							if cIdx < len(action.Cells) {
								fullMap[h] = action.Cells[cIdx]
							}
						}
						rowKey := ComputeRowKey(cfg, physicalRowIdx+1, fullMap)
						journalEntries = append(journalEntries, journalEntry{op: action.JournalOp, rowKey: rowKey, payload: action.JournalPayload})
					}
				}
			}

			if _, err := writer.WriteString(line + "\n"); err != nil {
				return 0, err
			}
			continue
		}

		// 4. Table data body row
		cells, err := SplitGFMLine(line)
		if err != nil {
			return 0, fmt.Errorf("malformed table row at line %d: %w", lineNum, err)
		}
		if len(cells) != len(cfg.Headers) {
			return 0, fmt.Errorf("inconsistent column count at line %d: row has %d columns, expected %d", lineNum, len(cells), len(cfg.Headers))
		}

		actions, err := transformer(physicalRowIdx, cells)
		if err != nil {
			return 0, err
		}

		for _, action := range actions {
			switch action.Type {
			case ActionKeep:
				if _, err := writer.WriteString(FormatGFMLine(cells) + "\n"); err != nil {
					return 0, err
				}
			case ActionUpdate:
				if len(action.Cells) != len(cfg.Headers) {
					return 0, fmt.Errorf("inconsistent column count in update at line %d: got %d columns, expected %d", lineNum, len(action.Cells), len(cfg.Headers))
				}
				if _, err := writer.WriteString(FormatGFMLine(action.Cells) + "\n"); err != nil {
					return 0, err
				}
				affectedCount++
				if cfg.JournalLog != "" && action.JournalOp != "" {
					fullMap := make(map[string]string, len(cfg.Headers))
					sourceCells := action.Cells
					if len(sourceCells) == 0 {
						sourceCells = cells
					}
					for cIdx, h := range cfg.Headers {
						if cIdx < len(sourceCells) {
							fullMap[h] = sourceCells[cIdx]
						}
					}
					rowKey := ComputeRowKey(cfg, physicalRowIdx+1, fullMap)
					journalEntries = append(journalEntries, journalEntry{op: action.JournalOp, rowKey: rowKey, payload: action.JournalPayload})
				}
			case ActionDelete:
				affectedCount++
				if cfg.JournalLog != "" && action.JournalOp != "" {
					fullMap := make(map[string]string, len(cfg.Headers))
					for cIdx, h := range cfg.Headers {
						if cIdx < len(cells) {
							fullMap[h] = cells[cIdx]
						}
					}
					rowKey := ComputeRowKey(cfg, physicalRowIdx+1, fullMap)
					journalEntries = append(journalEntries, journalEntry{op: action.JournalOp, rowKey: rowKey, payload: action.JournalPayload})
				}
			case ActionInsert:
				if len(action.Cells) != len(cfg.Headers) {
					return 0, fmt.Errorf("inconsistent column count in insert at line %d: got %d columns, expected %d", lineNum, len(action.Cells), len(cfg.Headers))
				}
				if _, err := writer.WriteString(FormatGFMLine(action.Cells) + "\n"); err != nil {
					return 0, err
				}
				affectedCount++
				if cfg.JournalLog != "" && action.JournalOp != "" {
					fullMap := make(map[string]string, len(cfg.Headers))
					for cIdx, h := range cfg.Headers {
						if cIdx < len(action.Cells) {
							fullMap[h] = action.Cells[cIdx]
						}
					}
					rowKey := ComputeRowKey(cfg, physicalRowIdx+1, fullMap)
					journalEntries = append(journalEntries, journalEntry{op: action.JournalOp, rowKey: rowKey, payload: action.JournalPayload})
				}
			}
		}

		physicalRowIdx++
	}

	if err := scanner.Err(); err != nil {
		return 0, err
	}

	// If table went all the way to EOF without trailing non-table line, invoke boundary action now
	if !tableEnded {
		boundaryActions, err := transformer(physicalRowIdx, nil)
		if err != nil {
			return 0, err
		}
		for _, action := range boundaryActions {
			if action.Type == ActionInsert {
				if len(action.Cells) != len(cfg.Headers) {
					return 0, fmt.Errorf("inconsistent column count in table tail insert: got %d columns, expected %d", len(action.Cells), len(cfg.Headers))
				}
				if _, err := writer.WriteString(FormatGFMLine(action.Cells) + "\n"); err != nil {
					return 0, err
				}
				affectedCount++
				if cfg.JournalLog != "" && action.JournalOp != "" {
					rowKey := ComputeRowKey(cfg, physicalRowIdx+1, action.JournalPayload)
					journalEntries = append(journalEntries, journalEntry{op: action.JournalOp, rowKey: rowKey, payload: action.JournalPayload})
				}
			}
		}
	}

	if err := writer.Flush(); err != nil {
		return 0, err
	}

	// Close open file handles before atomic rename (critical on Windows)
	if err := tempFile.Close(); err != nil {
		return 0, err
	}
	tempFile = nil
	if err := sourceFile.Close(); err != nil {
		return 0, err
	}
	sourceFile = nil

	// Atomic swap
	if err := os.Rename(tempPath, filePath); err != nil {
		return 0, err
	}
	renamed = true

	// Commit journal records
	if cfg.JournalLog != "" {
		journalPath := ResolveJournalPath(filePath, cfg.JournalLog)
		for _, je := range journalEntries {
			if err := WriteJournalRecord(ctx, journalPath, je.op, je.rowKey, je.payload); err != nil {
				return affectedCount, fmt.Errorf("table updated successfully but journal logging failed: %w", err)
			}
		}
	}

	return affectedCount, nil
}

// PushdownStrategy defines the streaming evaluation strategy for positional queries.
type PushdownStrategy int

const (
	// StrategyAll collects all matched rows (unbounded query or complex fallback).
	StrategyAll PushdownStrategy = iota
	// StrategyEarlyExit breaks row scanning as soon as the upper positional limit is reached.
	StrategyEarlyExit
	// StrategyRingBuffer maintains a bounded circular buffer of capacity K for tail/negative index queries.
	StrategyRingBuffer
	// StrategyDualPartition collects top H matches in a fixed slice and streams remaining into a size-T ring buffer.
	StrategyDualPartition
)

// PushdownPlan specifies the execution parameters for stream scanning.
type PushdownPlan struct {
	Strategy       PushdownStrategy
	MaxMatches     int          // Upper match bound for StrategyEarlyExit (scanner breaks when matchCount >= MaxMatches)
	TargetSet      map[int]bool // Sparse match ordinals targeted (if non-nil)
	ContinuousMin  int          // Inclusive starting match ordinal for continuous slice
	ContinuousMax  int          // Inclusive ending match ordinal for continuous slice
	IsContinuous   bool         // If true, match is targeted if ContinuousMin <= matchCount <= ContinuousMax
	RingCapacity   int          // Capacity of circular ring buffer for StrategyRingBuffer
	HeadCapacity   int          // Head capacity for StrategyDualPartition
	TailCapacity   int          // Tail capacity for StrategyDualPartition
	ApplyWindow    bool         // True if offset/limit window should be applied post-collection
	WindowOffset   int
	WindowLimit    *int
	FallbackSlicing bool        // True if PositionalOptions.ApplyPositional should be executed on collected rows
	OriginalOpts   PositionalOptions
}

// MatchesTarget checks whether a 0-based match ordinal is targeted by this pushdown plan.
func (p *PushdownPlan) MatchesTarget(matchOrdinal int) bool {
	if p.IsContinuous {
		return matchOrdinal >= p.ContinuousMin && matchOrdinal <= p.ContinuousMax
	}
	if p.TargetSet != nil {
		return p.TargetSet[matchOrdinal]
	}
	return true
}

// PlanPushdown inspects PositionalOptions and constructs an optimized PushdownPlan.
func PlanPushdown(opts PositionalOptions) PushdownPlan {
	if opts.IsZero() {
		return PushdownPlan{
			Strategy:     StrategyAll,
			OriginalOpts: opts,
		}
	}

	// 1. Index specification priority
	if opts.Index != "" {
		spec, err := ParseRawIndexSpec(opts.Index)
		if err != nil {
			return PushdownPlan{Strategy: StrategyAll, FallbackSlicing: true, OriginalOpts: opts}
		}

		switch spec.Type {
		case IndexSpecSingle:
			if spec.Single >= 0 {
				plan := PushdownPlan{
					Strategy:      StrategyEarlyExit,
					ContinuousMin: spec.Single,
					ContinuousMax: spec.Single,
					IsContinuous:  true,
					MaxMatches:    spec.Single + 1,
					OriginalOpts:  opts,
				}
				if opts.Offset > 0 || opts.Limit != nil {
					plan.ApplyWindow = true
					plan.WindowOffset = opts.Offset
					plan.WindowLimit = opts.Limit
				}
				return plan
			}
			// Single negative index (e.g. -1 for last row)
			k := -spec.Single
			return PushdownPlan{
				Strategy:     StrategyRingBuffer,
				RingCapacity: k,
				OriginalOpts: opts,
			}

		case IndexSpecList:
			allNonNegative := true
			maxVal := 0
			targetSet := make(map[int]bool, len(spec.List))
			for _, v := range spec.List {
				if v < 0 {
					allNonNegative = false
					break
				}
				targetSet[v] = true
				if v > maxVal {
					maxVal = v
				}
			}
			if allNonNegative {
				plan := PushdownPlan{
					Strategy:     StrategyEarlyExit,
					TargetSet:    targetSet,
					MaxMatches:   maxVal + 1,
					OriginalOpts: opts,
				}
				if opts.Offset > 0 || opts.Limit != nil {
					plan.ApplyWindow = true
					plan.WindowOffset = opts.Offset
					plan.WindowLimit = opts.Limit
				}
				return plan
			}
			return PushdownPlan{Strategy: StrategyAll, FallbackSlicing: true, OriginalOpts: opts}

		case IndexSpecRange:
			if spec.RangeStart >= 0 && spec.RangeEnd >= 0 {
				minVal := spec.RangeStart
				maxVal := spec.RangeEnd
				if minVal > maxVal {
					minVal, maxVal = maxVal, minVal
				}
				if spec.RangeStep == 1 {
					plan := PushdownPlan{
						Strategy:      StrategyEarlyExit,
						ContinuousMin: minVal,
						ContinuousMax: maxVal,
						IsContinuous:  true,
						MaxMatches:    maxVal + 1,
						OriginalOpts:  opts,
					}
					if opts.Offset > 0 || opts.Limit != nil {
						plan.ApplyWindow = true
						plan.WindowOffset = opts.Offset
						plan.WindowLimit = opts.Limit
					}
					return plan
				}
				// Stepped range
				targetSet := make(map[int]bool)
				for i := spec.RangeStart; i <= spec.RangeEnd; i += spec.RangeStep {
					targetSet[i] = true
				}
				plan := PushdownPlan{
					Strategy:     StrategyEarlyExit,
					TargetSet:    targetSet,
					MaxMatches:   spec.RangeEnd + 1,
					OriginalOpts: opts,
				}
				if opts.Offset > 0 || opts.Limit != nil {
					plan.ApplyWindow = true
					plan.WindowOffset = opts.Offset
					plan.WindowLimit = opts.Limit
				}
				return plan
			}
			if spec.RangeStart < 0 && spec.RangeEnd < 0 && spec.RangeStep == 1 {
				minNeg := spec.RangeStart
				maxNeg := spec.RangeEnd
				if minNeg > maxNeg {
					minNeg, maxNeg = maxNeg, minNeg
				}
				k := -minNeg
				return PushdownPlan{
					Strategy:        StrategyRingBuffer,
					RingCapacity:    k,
					FallbackSlicing: true,
					OriginalOpts:    opts,
				}
			}
			return PushdownPlan{Strategy: StrategyAll, FallbackSlicing: true, OriginalOpts: opts}
		}
	}

	// 2. Dual Head and Tail
	if opts.Head != nil && opts.Tail != nil {
		plan := PushdownPlan{
			Strategy:     StrategyDualPartition,
			HeadCapacity: *opts.Head,
			TailCapacity: *opts.Tail,
			OriginalOpts: opts,
		}
		if opts.Offset > 0 || opts.Limit != nil {
			plan.ApplyWindow = true
			plan.WindowOffset = opts.Offset
			plan.WindowLimit = opts.Limit
		}
		return plan
	}

	// 3. Head Only
	if opts.Head != nil {
		h := *opts.Head
		if h <= 0 {
			return PushdownPlan{Strategy: StrategyEarlyExit, MaxMatches: 0, OriginalOpts: opts}
		}
		targetStart := 0
		targetEnd := h - 1
		if opts.Offset > 0 {
			targetStart = opts.Offset
		}
		if opts.Limit != nil {
			limEnd := targetStart + *opts.Limit - 1
			if limEnd < targetEnd {
				targetEnd = limEnd
			}
		}
		if targetStart > targetEnd {
			return PushdownPlan{Strategy: StrategyEarlyExit, MaxMatches: 0, OriginalOpts: opts}
		}
		return PushdownPlan{
			Strategy:      StrategyEarlyExit,
			ContinuousMin: targetStart,
			ContinuousMax: targetEnd,
			IsContinuous:  true,
			MaxMatches:    targetEnd + 1,
			OriginalOpts:  opts,
		}
	}

	// 4. Tail Only
	if opts.Tail != nil {
		t := *opts.Tail
		if t <= 0 {
			return PushdownPlan{Strategy: StrategyEarlyExit, MaxMatches: 0, OriginalOpts: opts}
		}
		plan := PushdownPlan{
			Strategy:     StrategyRingBuffer,
			RingCapacity: t,
			OriginalOpts: opts,
		}
		if opts.Offset > 0 || opts.Limit != nil {
			plan.ApplyWindow = true
			plan.WindowOffset = opts.Offset
			plan.WindowLimit = opts.Limit
		}
		return plan
	}

	// 5. Offset and Limit Window
	if opts.Limit != nil {
		l := *opts.Limit
		o := opts.Offset
		if l <= 0 {
			return PushdownPlan{Strategy: StrategyEarlyExit, MaxMatches: 0, OriginalOpts: opts}
		}
		return PushdownPlan{
			Strategy:      StrategyEarlyExit,
			ContinuousMin: o,
			ContinuousMax: o + l - 1,
			IsContinuous:  true,
			MaxMatches:    o + l,
			OriginalOpts:  opts,
		}
	}

	if opts.Offset > 0 {
		return PushdownPlan{
			Strategy:      StrategyEarlyExit,
			ContinuousMin: opts.Offset,
			ContinuousMax: math.MaxInt - 1,
			IsContinuous:  true,
			MaxMatches:    math.MaxInt,
			OriginalOpts:  opts,
		}
	}

	return PushdownPlan{Strategy: StrategyAll, OriginalOpts: opts}
}

// RingBuffer provides a fixed-capacity FIFO circular queue for MatchedRow items.
type RingBuffer struct {
	data     []MatchedRow
	capacity int
	size     int
	start    int
}

// NewRingBuffer allocates a circular buffer with a fixed capacity.
func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		capacity = 1
	}
	return &RingBuffer{
		data:     make([]MatchedRow, capacity),
		capacity: capacity,
	}
}

// Push adds an item to the circular buffer, overwriting the oldest element if full.
func (r *RingBuffer) Push(item MatchedRow) {
	if r.size < r.capacity {
		r.data[r.size] = item
		r.size++
	} else {
		r.data[r.start] = item
		r.start = (r.start + 1) % r.capacity
	}
}

// Slice returns the ordered elements currently stored in the circular buffer.
func (r *RingBuffer) Slice() MatchedRows {
	result := make(MatchedRows, r.size)
	for i := 0; i < r.size; i++ {
		result[i] = r.data[(r.start+i)%r.capacity]
	}
	return result
}

// rowVisitor is invoked for each validated table row that satisfies the scan filters.
// Returning keepGoing=false stops scanning immediately without reading further rows.
type rowVisitor func(physicalRowIdx int, cells []string) (keepGoing bool, err error)

// tableScanOptions configures optional behavior for scanTableRows.
type tableScanOptions struct {
	computeETag bool
	skipRows    bool
}

// lineCountingReader wraps an io.Reader to count lines in a single pass with zero extra allocations,
// matching countLines semantics.
type lineCountingReader struct {
	r         io.Reader
	newlines  int
	totalRead int
	lastByte  byte
}

func (l *lineCountingReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if n > 0 {
		l.newlines += bytes.Count(p[:n], []byte{'\n'})
		l.totalRead += n
		l.lastByte = p[n-1]
	}
	return n, err
}

func (l *lineCountingReader) lineCount() int {
	if l.totalRead == 0 {
		return 0
	}
	if l.lastByte != '\n' {
		return l.newlines + 1
	}
	return l.newlines
}

// scanTableRows parses frontmatter, headers, and alignments from filePath, optionally computes
// the file ETag in the same read pass, then streams and validates each table row, evaluating
// MatchesRow and invoking visitor for each matching row until EOF or early stop.
func scanTableRows(
	ctx context.Context,
	filePath string,
	filters []Filter,
	opts tableScanOptions,
	visitor rowVisitor,
) (TableConfig, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return TableConfig{}, err
	}
	defer file.Close()

	lcr := &lineCountingReader{r: file}
	var reader io.Reader = lcr
	var hasher hash.Hash
	if opts.computeETag {
		hasher = sha256.New()
		reader = io.TeeReader(lcr, hasher)
	}

	var raw rawFrontmatter
	var etag string
	var totalLines int
	restBytes, err := frontmatter.Parse(reader, &raw)
	if err != nil {
		if _, seekErr := file.Seek(0, 0); seekErr != nil {
			return TableConfig{}, seekErr
		}
		restBytes, err = io.ReadAll(file)
		if err != nil {
			return TableConfig{}, err
		}
		raw = rawFrontmatter{}
		totalLines = countLines(restBytes)
		if opts.computeETag {
			etag = ComputeETag(restBytes)
		}
	} else {
		totalLines = lcr.lineCount()
		if opts.computeETag {
			etag = hex.EncodeToString(hasher.Sum(nil)[:8])
		}
	}

	// Calculate frontmatter line offset
	restLines := countLines(restBytes)
	fmLineCount := 0
	if totalLines >= restLines {
		fmLineCount = totalLines - restLines
	}

	if IsDebug(ctx) {
		fmt.Fprintf(os.Stderr, "DEBUG [table scan]: reading %s (frontmatter lines: %d, total lines: %d)\n", filePath, fmLineCount, totalLines)
	}

	scanner := bufio.NewScanner(bytes.NewReader(restBytes))
	var headers []string
	var alignments []string
	headerLineNum := 0
	lineInRest := 0
	tableStarted := false
	var lastTableErr error

	// Step 1: Find headers and alignments
	for scanner.Scan() {
		lineInRest++
		lineNum := fmLineCount + lineInRest
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		if isTableRow(trimmed) {
			cells, err := SplitGFMLine(line)
			if err == nil {
				if !tableStarted {
					headers = cells
					headerLineNum = lineNum
					tableStarted = true
					if IsDebug(ctx) {
						fmt.Fprintf(os.Stderr, "DEBUG [table scan]: candidate table header found at line %d: %v\n", headerLineNum, headers)
					}
					continue
				}
				if len(alignments) == 0 {
					if lineNum == headerLineNum+1 {
						sepErr := ValidateSeparatorLine(cells)
						if sepErr != nil {
							if IsDebug(ctx) {
								fmt.Fprintf(os.Stderr, "DEBUG [table scan]: separator validation failed at line %d: %v\n", lineNum, sepErr)
							}
							lastTableErr = fmt.Errorf("invalid separator row at line %d: %w", lineNum, sepErr)
						} else if len(cells) != len(headers) {
							if IsDebug(ctx) {
								fmt.Fprintf(os.Stderr, "DEBUG [table scan]: column count mismatch at line %d (header has %d cols, separator has %d cols)\n", lineNum, len(headers), len(cells))
							}
							lastTableErr = fmt.Errorf("separator row column count (%d) at line %d mismatch with header row column count (%d) at line %d", len(cells), lineNum, len(headers), headerLineNum)
						} else {
							alignments = cells
							if IsDebug(ctx) {
								fmt.Fprintf(os.Stderr, "DEBUG [table scan]: valid table separator row found at line %d: %v\n", lineNum, alignments)
							}
							break
						}
					} else {
						break
					}
				}
			}
		}
	}

	if len(headers) == 0 || len(alignments) == 0 {
		if lastTableErr != nil {
			return TableConfig{}, fmt.Errorf("gfm table error in %s: %w", filePath, lastTableErr)
		}
		if tableStarted {
			return TableConfig{}, fmt.Errorf("gfm table error in %s: candidate header found at line %d, but no valid separator row followed", filePath, headerLineNum)
		}
		return TableConfig{}, fmt.Errorf("gfm table headers and alignments not found in %s", filePath)
	}

	cfg := TableConfig{
		Headers:       headers,
		Alignments:    alignments,
		JournalLog:    raw.Rowlite.JournalLog,
		Unique:        raw.Rowlite.Unique,
		Sort:          raw.Rowlite.Sort,
		Audit:         raw.Rowlite.Audit,
		AutoIncrement: raw.Rowlite.AutoIncrement,
		ETag:          etag,
	}
	if cfg.AutoIncrement.Column != "" && cfg.AutoIncrement.Step <= 0 {
		cfg.AutoIncrement.Step = 1
	}

	// Resolve derived configuration indices
	if cfg.Sort != "" {
		rulesParts := strings.Split(cfg.Sort, ",")
		for _, part := range rulesParts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			parts := strings.SplitN(part, ":", 2)
			sortColName := strings.TrimSpace(parts[0])
			dir := defaultSortDir
			if len(parts) > 1 {
				dir = strings.ToLower(strings.TrimSpace(parts[1]))
			}
			colIdx, _, err := ResolveColumn(headers, sortColName)
			if err != nil {
				return TableConfig{}, fmt.Errorf("sort column %w", err)
			}
			cfg.SortRules = append(cfg.SortRules, SortRule{ColIdx: colIdx, Dir: dir})
		}
	}
	for _, u := range cfg.Unique {
		if colIdx, _, err := ResolveColumn(headers, u); err == nil {
			cfg.UniqueIndices = append(cfg.UniqueIndices, colIdx)
		}
	}
	if len(cfg.UniqueIndices) > 0 && len(cfg.UniqueIndices) <= len(cfg.SortRules) {
		prefixMatch := true
		for i, uIdx := range cfg.UniqueIndices {
			if cfg.SortRules[i].ColIdx != uIdx {
				prefixMatch = false
				break
			}
		}
		cfg.IsSortColUnique = prefixMatch
	}

	if opts.skipRows {
		return cfg, nil
	}

	// Step 2: Stream and validate table data rows, invoking visitor on matched rows
	boundFilters, err := CompileFilters(headers, filters)
	if err != nil {
		return TableConfig{}, err
	}
	physicalRowIdx := 0
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if !isTableRow(trimmed) {
			break
		}

		cells, err := SplitGFMLine(line)
		if err != nil {
			return TableConfig{}, fmt.Errorf("malformed table row: %w", err)
		}
		if len(cells) != len(headers) {
			return TableConfig{}, fmt.Errorf("inconsistent column count: row has %d columns, expected %d", len(cells), len(headers))
		}

		matched := MatchesRowBound(cells, boundFilters)

		if matched && visitor != nil {
			keepGoing, err := visitor(physicalRowIdx, cells)
			if err != nil {
				return TableConfig{}, err
			}
			if !keepGoing {
				break
			}
		}

		physicalRowIdx++
	}

	if err := scanner.Err(); err != nil {
		return TableConfig{}, err
	}

	cfg.RowCount = physicalRowIdx

	if IsDebug(ctx) {
		if jsonBytes, err := json.MarshalIndent(cfg, "", "  "); err == nil {
			fmt.Fprintf(os.Stderr, "DEBUG TableConfig:\n%s\n", string(jsonBytes))
		} else {
			fmt.Fprintf(os.Stderr, "DEBUG TableConfig: %+v\n", cfg)
		}
	}

	return cfg, nil
}

func applyWindowToCount(n int, offset int, limit *int) int {
	if offset >= n {
		return 0
	}
	n -= offset
	if limit != nil && *limit < n {
		n = *limit
	}
	return n
}

// countPositionalIndices computes len(ResolvePositionalIndices(totalRows, opts)) in O(1) memory
// with identical validation and error semantics.
func countPositionalIndices(totalRows int, opts PositionalOptions) (int, error) {
	if err := opts.Validate(); err != nil {
		return 0, err
	}
	if totalRows <= 0 {
		return 0, nil
	}

	var rawCount int

	if strings.TrimSpace(opts.Index) != "" {
		raw, err := ParseRawIndexSpec(opts.Index)
		if err != nil {
			return 0, err
		}
		switch raw.Type {
		case IndexSpecSingle:
			if _, err := normalizeRelativeIndex(raw.Single, totalRows); err != nil {
				return 0, err
			}
			rawCount = 1
		case IndexSpecList:
			for _, val := range raw.List {
				if _, err := normalizeRelativeIndex(val, totalRows); err != nil {
					return 0, err
				}
			}
			rawCount = len(raw.List)
		case IndexSpecRange:
			startNorm, err := normalizeRelativeIndex(raw.RangeStart, totalRows)
			if err != nil {
				return 0, fmt.Errorf("invalid range start: %w", err)
			}
			endNorm, err := normalizeRelativeIndex(raw.RangeEnd, totalRows)
			if err != nil {
				return 0, fmt.Errorf("invalid range end: %w", err)
			}
			diff := endNorm - startNorm
			if diff < 0 {
				diff = -diff
			}
			rawCount = diff/raw.RangeStep + 1
		default:
			return 0, fmt.Errorf("unhandled index spec type")
		}
	} else if opts.Head != nil || opts.Tail != nil {
		headVal := 0
		if opts.Head != nil {
			headVal = *opts.Head
		}
		tailVal := 0
		if opts.Tail != nil {
			tailVal = *opts.Tail
		}
		if opts.Head != nil && opts.Tail == nil {
			rawCount = min(headVal, totalRows)
		} else if opts.Head == nil && opts.Tail != nil {
			rawCount = min(tailVal, totalRows)
		} else {
			rawCount = min(headVal+tailVal, totalRows)
		}
	} else {
		rawCount = totalRows
	}

	return applyWindowToCount(rawCount, opts.Offset, opts.Limit), nil
}

// countTableRows streams table rows through the shared scanner with an O(1)-memory counting visitor,
// skipping ETag computation and stopping early when PlanPushdown defines a forward upper bound.
func countTableRows(ctx context.Context, filePath string, filters []Filter, posOpts PositionalOptions) (int, error) {
	if err := posOpts.Validate(); err != nil {
		return 0, err
	}

	plan := PlanPushdown(posOpts)
	skipRows := plan.Strategy == StrategyEarlyExit && plan.MaxMatches <= 0

	matchCount := 0
	selectedCount := 0

	_, err := scanTableRows(ctx, filePath, filters, tableScanOptions{
		computeETag: false,
		skipRows:    skipRows,
	}, func(_ int, _ []string) (bool, error) {
		switch plan.Strategy {
		case StrategyEarlyExit:
			if plan.MatchesTarget(matchCount) {
				selectedCount++
			}
			matchCount++
			if matchCount >= plan.MaxMatches {
				return false, nil
			}
		default:
			matchCount++
		}
		return true, nil
	})
	if err != nil {
		return 0, err
	}
	if skipRows {
		return 0, nil
	}

	var count int
	switch plan.Strategy {
	case StrategyEarlyExit:
		count = selectedCount
	case StrategyRingBuffer:
		count = min(matchCount, plan.RingCapacity)
	case StrategyDualPartition:
		count = min(matchCount, plan.HeadCapacity+plan.TailCapacity)
	case StrategyAll:
		count = matchCount
	}

	if plan.FallbackSlicing {
		if count == 0 {
			return 0, nil
		}
		return countPositionalIndices(count, plan.OriginalOpts)
	}

	if plan.ApplyWindow {
		count = applyWindowToCount(count, plan.WindowOffset, plan.WindowLimit)
	}

	return count, nil
}

// ScanAndSelect parses table structure from disk and streams rows with predicate and positional pushdown.
func ScanAndSelect(ctx context.Context, filePath string, filters []Filter, posOpts PositionalOptions) (TableConfig, MatchedRows, error) {
	if err := posOpts.Validate(); err != nil {
		return TableConfig{}, nil, err
	}

	plan := PlanPushdown(posOpts)
	skipRows := plan.Strategy == StrategyEarlyExit && plan.MaxMatches <= 0

	var results MatchedRows
	var headResults MatchedRows
	var ring *RingBuffer
	if !skipRows {
		if plan.Strategy == StrategyRingBuffer {
			ring = NewRingBuffer(plan.RingCapacity)
		} else if plan.Strategy == StrategyDualPartition {
			ring = NewRingBuffer(plan.TailCapacity)
			headResults = make(MatchedRows, 0, plan.HeadCapacity)
		}
	}

	matchCount := 0

	cfg, err := scanTableRows(ctx, filePath, filters, tableScanOptions{
		computeETag: true,
		skipRows:    skipRows,
	}, func(physicalRowIdx int, cells []string) (bool, error) {
		rowItem := MatchedRow{
			Index: physicalRowIdx,
			Row:   cells,
		}

		switch plan.Strategy {
		case StrategyEarlyExit:
			if plan.MatchesTarget(matchCount) {
				results = append(results, rowItem)
			}
			matchCount++
			if matchCount >= plan.MaxMatches {
				return false, nil
			}

		case StrategyRingBuffer:
			ring.Push(rowItem)
			matchCount++

		case StrategyDualPartition:
			if matchCount < plan.HeadCapacity {
				headResults = append(headResults, rowItem)
			} else {
				ring.Push(rowItem)
			}
			matchCount++

		case StrategyAll:
			results = append(results, rowItem)
			matchCount++
		}

		return true, nil
	})
	if err != nil {
		return TableConfig{}, nil, err
	}
	if skipRows {
		return cfg, MatchedRows{}, nil
	}

	// Finalize result set based on strategy
	switch plan.Strategy {
	case StrategyRingBuffer:
		results = ring.Slice()
	case StrategyDualPartition:
		tailSlice := ring.Slice()
		results = append(headResults, tailSlice...)
	}

	// Apply post-processing window or fallback if needed
	if plan.FallbackSlicing {
		sliced, err := results.ApplyPositional(plan.OriginalOpts)
		return cfg, sliced, err
	}

	if plan.ApplyWindow {
		start := plan.WindowOffset
		if start > len(results) {
			start = len(results)
		}
		end := len(results)
		if plan.WindowLimit != nil {
			end = start + *plan.WindowLimit
			if end > len(results) {
				end = len(results)
			}
		}
		results = results[start:end]
	}

	return cfg, results, nil
}

// SelectRowsStream evaluates filters and positional pushdown directly over in-memory rows.
func SelectRowsStream(headers []string, rows [][]string, filters []Filter, posOpts PositionalOptions) (MatchedRows, error) {
	if err := posOpts.Validate(); err != nil {
		return nil, err
	}

	boundFilters, err := CompileFilters(headers, filters)
	if err != nil {
		return nil, err
	}

	plan := PlanPushdown(posOpts)
	if plan.Strategy == StrategyEarlyExit && plan.MaxMatches <= 0 {
		return MatchedRows{}, nil
	}

	var results MatchedRows
	var headResults MatchedRows
	var ring *RingBuffer
	if plan.Strategy == StrategyRingBuffer {
		ring = NewRingBuffer(plan.RingCapacity)
	} else if plan.Strategy == StrategyDualPartition {
		ring = NewRingBuffer(plan.TailCapacity)
		headResults = make(MatchedRows, 0, plan.HeadCapacity)
	}

	matchCount := 0

	for physicalRowIdx, row := range rows {
		matched := MatchesRowBound(row, boundFilters)

		if matched {
			rowItem := MatchedRow{
				Index: physicalRowIdx,
				Row:   row,
			}

			switch plan.Strategy {
			case StrategyEarlyExit:
				if plan.MatchesTarget(matchCount) {
					results = append(results, rowItem)
				}
				matchCount++
				if matchCount >= plan.MaxMatches {
					goto memoryScanComplete
				}

			case StrategyRingBuffer:
				ring.Push(rowItem)
				matchCount++

			case StrategyDualPartition:
				if matchCount < plan.HeadCapacity {
					headResults = append(headResults, rowItem)
				} else {
					ring.Push(rowItem)
				}
				matchCount++

			case StrategyAll:
				results = append(results, rowItem)
				matchCount++
			}
		}
	}

memoryScanComplete:
	switch plan.Strategy {
	case StrategyRingBuffer:
		results = ring.Slice()
	case StrategyDualPartition:
		tailSlice := ring.Slice()
		results = append(headResults, tailSlice...)
	}

	if plan.FallbackSlicing {
		return results.ApplyPositional(plan.OriginalOpts)
	}

	if plan.ApplyWindow {
		start := plan.WindowOffset
		if start > len(results) {
			start = len(results)
		}
		end := len(results)
		if plan.WindowLimit != nil {
			end = start + *plan.WindowLimit
			if end > len(results) {
				end = len(results)
			}
		}
		results = results[start:end]
	}

	return results, nil
}
