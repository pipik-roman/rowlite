package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/pipik-roman/rowlite/internal/core"
)

// fileURIToPath converts an RFC 8089 file:// URI into a clean local OS filesystem path.
// Supports Windows drive letters, percent-unescaping, POSIX paths, and UNC network shares.
func fileURIToPath(uriStr string) (string, error) {
	if strings.TrimSpace(uriStr) == "" {
		return "", fmt.Errorf("URI cannot be empty")
	}

	u, err := url.Parse(uriStr)
	if err != nil {
		return "", fmt.Errorf("invalid URI %q: %w", uriStr, err)
	}

	if u.Scheme != "file" {
		return "", fmt.Errorf("unsupported URI scheme %q; expected 'file'", u.Scheme)
	}

	rawPath := u.Path
	unescapedPath, err := url.PathUnescape(rawPath)
	if err != nil {
		return "", fmt.Errorf("failed to unescape URI path %q: %w", rawPath, err)
	}

	host := u.Host
	if host != "" && host != "localhost" {
		if len(host) == 2 && isDriveLetter(host[0]) && host[1] == ':' {
			unescapedPath = host + unescapedPath
		} else {
			return filepath.Clean(`\\` + host + filepath.FromSlash(unescapedPath)), nil
		}
	}

	if len(unescapedPath) >= 3 && unescapedPath[0] == '/' && isDriveLetter(unescapedPath[1]) && unescapedPath[2] == ':' {
		unescapedPath = unescapedPath[1:]
	}

	return filepath.Clean(filepath.FromSlash(unescapedPath)), nil
}

func isDriveLetter(c byte) bool {
	return ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

// WorkspaceManager manages workspace root discovery and path resolution for the Rowlite MCP server.
type WorkspaceManager struct {
	cliRoot     string
	mu          sync.RWMutex
	clientRoots []string
	initialized bool
}

// NewWorkspaceManager constructs a WorkspaceManager with an optional explicit CLI root directory.
func NewWorkspaceManager(cliRoot string) *WorkspaceManager {
	cleanRoot := ""
	if strings.TrimSpace(cliRoot) != "" {
		abs, err := filepath.Abs(cliRoot)
		if err == nil {
			cleanRoot = filepath.Clean(abs)
		} else {
			cleanRoot = filepath.Clean(cliRoot)
		}
	}
	return &WorkspaceManager{
		cliRoot: cleanRoot,
	}
}

// SetClientRoots explicitly sets the cached client workspace roots in a thread-safe manner.
func (mgr *WorkspaceManager) SetClientRoots(roots []string) {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	cleanRoots := make([]string, 0, len(roots))
	for _, r := range roots {
		if strings.TrimSpace(r) != "" {
			cleanRoots = append(cleanRoots, filepath.Clean(r))
		}
	}
	mgr.clientRoots = cleanRoots
	mgr.initialized = true
}

// UpdateRootsFromSession queries the client's roots/list endpoint over the active session
// and updates the cached client workspace roots.
func (mgr *WorkspaceManager) UpdateRootsFromSession(ctx context.Context, session *mcp.ServerSession) error {
	if session == nil {
		return nil
	}
	res, err := session.ListRoots(ctx, nil)
	if err != nil {
		mgr.mu.Lock()
		mgr.initialized = true
		mgr.mu.Unlock()
		return err
	}
	var newRoots []string
	for _, r := range res.Roots {
		if r == nil || strings.TrimSpace(r.URI) == "" {
			continue
		}
		p, err := fileURIToPath(r.URI)
		if err != nil {
			continue
		}
		newRoots = append(newRoots, p)
	}

	mgr.mu.Lock()
	mgr.clientRoots = newRoots
	mgr.initialized = true
	mgr.mu.Unlock()

	return nil
}

// ResolvePath resolves a file path against configured workspace roots according to precedence:
// 1. Absolute paths are returned directly (cleaned).
// 2. Explicit CLI root (--root / -r) takes precedence over client roots.
// 3. Client roots (from roots/list) resolve via existence probing, falling back to root 0 for creation.
// 4. If no root is configured, returns an actionable fail-fast error.
func (mgr *WorkspaceManager) ResolvePath(ctx context.Context, session *mcp.ServerSession, path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", fmt.Errorf("path cannot be empty")
	}
	if filepath.IsAbs(trimmed) {
		return filepath.Clean(trimmed), nil
	}

	if mgr != nil && mgr.cliRoot != "" {
		return filepath.Clean(filepath.Join(mgr.cliRoot, trimmed)), nil
	}

	if mgr != nil {
		mgr.mu.RLock()
		needsInit := !mgr.initialized && session != nil
		mgr.mu.RUnlock()

		if needsInit {
			_ = mgr.UpdateRootsFromSession(ctx, session)
		}

		mgr.mu.RLock()
		defer mgr.mu.RUnlock()

		if len(mgr.clientRoots) == 1 {
			return filepath.Clean(filepath.Join(mgr.clientRoots[0], trimmed)), nil
		}

		if len(mgr.clientRoots) > 1 {
			for _, root := range mgr.clientRoots {
				candidate := filepath.Clean(filepath.Join(root, trimmed))
				if _, err := os.Stat(candidate); err == nil {
					return candidate, nil
				}
			}
			return filepath.Clean(filepath.Join(mgr.clientRoots[0], trimmed)), nil
		}
	}

	return "", fmt.Errorf("relative path '%s' provided but no workspace root is configured; provide an absolute path, configure 'rowlite mcp --root', or connect via a client supporting 'roots/list'", trimmed)
}

type cachedTableConfig struct {
	cfg     core.TableConfig
	modTime time.Time
	size    int64
}

const defaultMaxTrackedSessions = 1024

// TableConfigCache provides thread-safe in-memory caching of TableConfig by (filePath, modTime)
// and session-scoped tracking of the last observed file ETag per normalized file path.
type TableConfigCache struct {
	mu            sync.RWMutex
	items         map[string]cachedTableConfig
	lastSeenETag  map[*mcp.ServerSession]map[string]string
	sessionAccess map[*mcp.ServerSession]uint64
	accessSeq     uint64
	maxSessions   int
}

func NewTableConfigCache() *TableConfigCache {
	return &TableConfigCache{
		items:         make(map[string]cachedTableConfig),
		lastSeenETag:  make(map[*mcp.ServerSession]map[string]string),
		sessionAccess: make(map[*mcp.ServerSession]uint64),
		maxSessions:   defaultMaxTrackedSessions,
	}
}

func normalizeFilePath(filePath string) string {
	if abs, err := filepath.Abs(filePath); err == nil {
		return abs
	}
	return filepath.Clean(filePath)
}

func sessionFromRequest(req *mcp.CallToolRequest) *mcp.ServerSession {
	if req == nil {
		return nil
	}
	return req.Session
}

func (c *TableConfigCache) GetOrParse(ctx context.Context, filePath string, mode core.ContentMode) (core.TableConfig, [][]string, error) {
	stat, err := os.Stat(filePath)
	if err != nil {
		return core.TableConfig{}, nil, err
	}
	modTime := stat.ModTime()
	size := stat.Size()
	key := normalizeFilePath(filePath)

	c.mu.RLock()
	cached, ok := c.items[key]
	c.mu.RUnlock()

	if ok && cached.modTime.Equal(modTime) && cached.size == size {
		if mode == core.ContentModeNone {
			liveETag, err := core.ComputeFileETag(filePath)
			if err != nil {
				return core.TableConfig{}, nil, err
			}
			if liveETag != "" && liveETag == cached.cfg.ETag {
				return cached.cfg, nil, nil
			}
		}
	}

	cfg, rows, err := core.ParseFrontmatterAndContent(ctx, filePath, mode)
	if err != nil {
		return core.TableConfig{}, nil, err
	}

	c.mu.Lock()
	c.items[key] = cachedTableConfig{
		cfg:     cfg,
		modTime: modTime,
		size:    size,
	}
	c.mu.Unlock()

	return cfg, rows, nil
}

func (c *TableConfigCache) Invalidate(filePath string) {
	key := normalizeFilePath(filePath)
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

func (c *TableConfigCache) GetLastSeenETag(session *mcp.ServerSession, filePath string) string {
	key := normalizeFilePath(filePath)
	c.mu.RLock()
	files := c.lastSeenETag[session]
	etag := files[key]
	c.mu.RUnlock()
	return etag
}

func (c *TableConfigCache) SetLastSeenETag(session *mcp.ServerSession, filePath, etag string) {
	if etag == "" {
		return
	}
	key := normalizeFilePath(filePath)
	watchSession := false

	c.mu.Lock()
	files, exists := c.lastSeenETag[session]
	if !exists {
		if c.maxSessions > 0 && len(c.lastSeenETag) >= c.maxSessions {
			var oldestSession *mcp.ServerSession
			var oldestSeq uint64
			first := true
			for s, seq := range c.sessionAccess {
				if first || seq < oldestSeq {
					oldestSession = s
					oldestSeq = seq
					first = false
				}
			}
			if !first {
				delete(c.lastSeenETag, oldestSession)
				delete(c.sessionAccess, oldestSession)
			}
		}
		files = make(map[string]string)
		c.lastSeenETag[session] = files
		watchSession = session != nil
	}
	files[key] = etag
	c.accessSeq++
	c.sessionAccess[session] = c.accessSeq
	c.mu.Unlock()

	if watchSession {
		go func(s *mcp.ServerSession) {
			defer func() { _ = recover() }()
			_ = s.Wait()
			c.ClearSessionETags(s)
		}(session)
	}
}

func (c *TableConfigCache) ClearSessionETags(session *mcp.ServerSession) {
	c.mu.Lock()
	delete(c.lastSeenETag, session)
	delete(c.sessionAccess, session)
	c.mu.Unlock()
}

func (c *TableConfigCache) RefreshLastSeenETag(session *mcp.ServerSession, filePath string) {
	etag, err := core.ComputeFileETag(filePath)
	if err != nil || etag == "" {
		return
	}
	c.SetLastSeenETag(session, filePath, etag)
}

func preconditionFailedResult(err error) (*mcp.CallToolResult, bool) {
	var precondErr *core.PreconditionFailedError
	if !errors.As(err, &precondErr) {
		return nil, false
	}
	errPayload := map[string]any{
		"status":        "error",
		"error_code":    "PRECONDITION_FAILED",
		"message":       "Stale ETag; call rowlite_list or rowlite_get_structure and retry.",
		"expected_etag": precondErr.ExpectedETag,
		"current_etag":  precondErr.CurrentETag,
	}
	errBytes, _ := json.Marshal(errPayload)
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(errBytes)},
		},
	}, true
}

func parseIndexArg(raw any) string {
	if raw == nil {
		return ""
	}
	switch v := raw.(type) {
	case string:
		return v
	case float64:
		return strconv.Itoa(int(v))
	case int:
		return strconv.Itoa(v)
	case []any:
		var parts []string
		for _, item := range v {
			parts = append(parts, fmt.Sprint(item))
		}
		return strings.Join(parts, ",")
	case []int:
		var parts []string
		for _, item := range v {
			parts = append(parts, strconv.Itoa(item))
		}
		return strings.Join(parts, ",")
	case []string:
		return strings.Join(v, ",")
	default:
		return fmt.Sprint(v)
	}
}

// coerceMCPMapArg extracts a JSON object field (e.g. "row" or "set") from raw
// MCP tool arguments using token-preserving json.Decoder.UseNumber() decoding so
// 64-bit integers (> 2^53 - 1) do not lose precision through float64 unmarshaling.
// Falls back to the pre-unmarshaled map when raw wire arguments are unavailable.
func coerceMCPMapArg(req *mcp.CallToolRequest, field string, fallback map[string]any) (map[string]string, error) {
	if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(req.Params.Arguments, &envelope); err == nil {
			rawField, ok := envelope[field]
			if !ok {
				for k, v := range envelope {
					if strings.EqualFold(k, field) {
						rawField = v
						ok = true
						break
					}
				}
			}
			if ok {
				trimmed := strings.TrimSpace(string(rawField))
				if trimmed == "" || trimmed == "null" {
					return core.CoerceRow(fallback)
				}
				return core.ParseJSONRow(trimmed)
			}
		}
	}
	return core.CoerceRow(fallback)
}

// NewMcpServer constructs the Rowlite MCP server with default settings and no CLI root.
func NewMcpServer() *mcp.Server {
	return NewMcpServerWithRoot("")
}

// NewMcpServerWithRoot constructs the Rowlite MCP server bound to an explicit CLI root directory.
func NewMcpServerWithRoot(cliRoot string) *mcp.Server {
	return NewMcpServerWithManager(NewWorkspaceManager(cliRoot))
}

// NewMcpServerWithManager constructs the Rowlite MCP server with a given WorkspaceManager,
// minimal AI-first tool schemas, and shared server-level instructions to avoid per-tool description bloat.
func NewMcpServerWithManager(mgr *WorkspaceManager) *mcp.Server {
	if mgr == nil {
		mgr = NewWorkspaceManager("")
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "rowlite",
		Version: Version,
	}, &mcp.ServerOptions{
		Instructions: "Markdown GFM table engine. Column names match table headers; check structure if uncertain. Filter syntax for 'where': 'Col == val' (operators: ==, !=, like, regex). Sort syntax: 'Col:asc' or 'Col:desc'. Cell values in 'row'/'set' must be flat scalars (string, number, bool, null). File paths must be absolute, or relative to the workspace root. Writes verify the ETag observed on the session's last read or write; on PRECONDITION_FAILED, re-read with rowlite_list or rowlite_get_structure and retry.",
		RootsListChangedHandler: func(ctx context.Context, req *mcp.RootsListChangedRequest) {
			if req != nil && req.Session != nil {
				_ = mgr.UpdateRootsFromSession(ctx, req.Session)
			}
		},
	})

	cache := NewTableConfigCache()

	type InitTableArgs struct {
		File          string   `json:"file"`
		Columns       []string `json:"columns,omitempty"`
		Unique        []string `json:"unique,omitempty"`
		Required      []string `json:"required,omitempty"`
		Sort          string   `json:"sort,omitempty" jsonschema:"e.g. id:asc"`
		AutoIncrement string   `json:"autoincrement,omitempty" jsonschema:"e.g. id or id:10"`
		Audit         bool     `json:"audit,omitempty" jsonschema:"enable auto created_at/updated_at timestamps"`
		AuditInsert   string   `json:"audit_insert,omitempty" jsonschema:"custom insert timestamp column"`
		AuditEdit     string   `json:"audit_edit,omitempty" jsonschema:"custom edit timestamp column"`
		JournalLog    string   `json:"journal_log,omitempty" jsonschema:"path to change journal log file"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_init",
		Description: "Initialize table columns and constraints",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args InitTableArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		autoIncCol, autoIncStep := "", 0
		if args.AutoIncrement != "" {
			parts := strings.SplitN(args.AutoIncrement, ":", 2)
			autoIncCol = strings.TrimSpace(parts[0])
			autoIncStep = 1
			if len(parts) > 1 {
				if step, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && step > 0 {
					autoIncStep = step
				}
			}
		}

		auditInsert := args.AuditInsert
		auditEdit := args.AuditEdit
		if args.Audit {
			if auditInsert == "" {
				auditInsert = defaultAuditInsert
			}
			if auditEdit == "" {
				auditEdit = defaultAuditEdit
			}
		}

		cfg := core.TableConfig{
			Unique:     args.Unique,
			Required:   args.Required,
			Sort:       args.Sort,
			JournalLog: args.JournalLog,
			AutoIncrement: core.AutoIncrementConfig{
				Column: autoIncCol,
				Step:   autoIncStep,
			},
			Audit: core.AuditConfig{
				Insert: auditInsert,
				Edit:   auditEdit,
			},
		}

		fileExists := false
		if _, err := os.Stat(filePath); err == nil {
			fileExists = true
		}

		columns := args.Columns
		if len(columns) == 0 {
			if !fileExists {
				return nil, nil, fmt.Errorf("columns parameter is required when creating a new table")
			}
			cfgParsed, _, err := cache.GetOrParse(ctx, filePath, core.ContentModeNone)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to parse existing table structure: %w", err)
			}
			if len(cfgParsed.Headers) == 0 {
				return nil, nil, fmt.Errorf("existing file has no table headers; please specify columns to initialize a table")
			}
			for _, h := range cfgParsed.Headers {
				if !core.IsAuditColumn(h, cfg) {
					columns = append(columns, h)
				}
			}
		} else if fileExists {
			cfgParsed, _, err := cache.GetOrParse(ctx, filePath, core.ContentModeNone)
			if err == nil && len(cfgParsed.Headers) > 0 {
				var existingUserCols []string
				for _, h := range cfgParsed.Headers {
					if !core.IsAuditColumn(h, cfg) {
						existingUserCols = append(existingUserCols, h)
					}
				}
				if !reflect.DeepEqual(columns, existingUserCols) {
					return nil, nil, fmt.Errorf("specified columns %v do not match existing table structure %v; omit columns parameter to preserve structure", columns, existingUserCols)
				}
			}
		}

		session := sessionFromRequest(req)
		expectedETag := cache.GetLastSeenETag(session, filePath)
		if err := core.InitTableWithOptions(ctx, filePath, columns, cfg, expectedETag); err != nil {
			if res, ok := preconditionFailedResult(err); ok {
				cache.Invalidate(filePath)
				return res, nil, nil
			}
			return nil, nil, err
		}
		cache.Invalidate(filePath)
		cache.RefreshLastSeenETag(session, filePath)
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("Table successfully initialized in %s", args.File)},
			},
		}, nil, nil
	})

	type ListContentArgs struct {
		File   string   `json:"file"`
		Where  []string `json:"where,omitempty" jsonschema:"e.g. ['Status == active', 'Name like foo']"`
		Limit  *int     `json:"limit,omitempty"`
		Offset int      `json:"offset,omitempty"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_list",
		Description: "Query rows from a Markdown table",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args ListContentArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		filters, err := core.ParseFilters(args.Where)
		if err != nil {
			return nil, nil, err
		}

		posOpts := core.PositionalOptions{
			Offset: args.Offset,
			Limit:  args.Limit,
		}

		cfgParsed, rows, err := cache.GetOrParse(ctx, filePath, core.ContentModeAll)
		if err != nil {
			return nil, nil, err
		}
		cache.SetLastSeenETag(sessionFromRequest(req), filePath, cfgParsed.ETag)
		headers := cfgParsed.Headers

		matched, err := core.SelectRowsStream(headers, rows, filters, posOpts)
		if err != nil {
			return nil, nil, err
		}

		var sb strings.Builder
		_ = core.WriteGFMLine(&sb, headers)
		sb.WriteByte('\n')
		seps := make([]string, len(headers))
		for i := range seps {
			if i < len(cfgParsed.Alignments) && strings.TrimSpace(cfgParsed.Alignments[i]) != "" {
				seps[i] = cfgParsed.Alignments[i]
			} else {
				seps[i] = "---"
			}
		}
		_ = core.WriteGFMLine(&sb, seps)
		sb.WriteByte('\n')

		for _, mr := range matched {
			_ = core.WriteGFMLine(&sb, mr.Row)
			sb.WriteByte('\n')
		}

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: sb.String()},
			},
		}, nil, nil
	})

	type CountContentArgs struct {
		File  string   `json:"file"`
		Where []string `json:"where,omitempty"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_count",
		Description: "Count matching rows in a Markdown table",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args CountContentArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		session := sessionFromRequest(req)
		var count int
		if len(args.Where) == 0 {
			cfg, _, err := cache.GetOrParse(ctx, filePath, core.ContentModeNone)
			if err != nil {
				return nil, nil, err
			}
			cache.SetLastSeenETag(session, filePath, cfg.ETag)
			count = cfg.RowCount
		} else {
			count, err = core.CountWithOptions(ctx, filePath, args.Where, core.PositionalOptions{})
			if err != nil {
				return nil, nil, err
			}
			cache.RefreshLastSeenETag(session, filePath)
		}

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("%d", count)},
			},
		}, nil, nil
	})

	type AppendRowArgs struct {
		File string         `json:"file"`
		Row  map[string]any `json:"row"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_append",
		Description: "Append a row to a Markdown table",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args AppendRowArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		coercedRow, err := coerceMCPMapArg(req, "row", args.Row)
		if err != nil {
			return nil, nil, err
		}
		session := sessionFromRequest(req)
		expectedETag := cache.GetLastSeenETag(session, filePath)
		if err := core.AppendRowWithOptions(ctx, filePath, coercedRow, expectedETag); err != nil {
			if res, ok := preconditionFailedResult(err); ok {
				cache.Invalidate(filePath)
				return res, nil, nil
			}
			return nil, nil, err
		}
		cache.Invalidate(filePath)
		cache.RefreshLastSeenETag(session, filePath)
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "Row successfully appended"},
			},
		}, nil, nil
	})

	type UpdateRowsArgs struct {
		File  string         `json:"file"`
		Where []string       `json:"where,omitempty"`
		Index any            `json:"index,omitempty" jsonschema:"0-based index or range (e.g. 0, '2..5')"`
		Set   map[string]any `json:"set"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_update",
		Description: "Update matching rows in a Markdown table",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args UpdateRowsArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		posOpts := core.PositionalOptions{
			Index: parseIndexArg(args.Index),
		}

		coercedSet, err := coerceMCPMapArg(req, "set", args.Set)
		if err != nil {
			return nil, nil, err
		}

		session := sessionFromRequest(req)
		expectedETag := cache.GetLastSeenETag(session, filePath)
		count, err := core.UpdateWithOptions(ctx, filePath, args.Where, posOpts, coercedSet, expectedETag, false, false)
		if err != nil {
			if res, ok := preconditionFailedResult(err); ok {
				cache.Invalidate(filePath)
				return res, nil, nil
			}
			return nil, nil, err
		}

		cache.Invalidate(filePath)
		cache.RefreshLastSeenETag(session, filePath)

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("Successfully updated %d row(s)", count)},
			},
		}, nil, nil
	})

	type DeleteRowsArgs struct {
		File  string   `json:"file"`
		Where []string `json:"where,omitempty"`
		Index any      `json:"index,omitempty" jsonschema:"0-based index or range (e.g. 0, '2..5')"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_delete",
		Description: "Delete matching rows from a Markdown table",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args DeleteRowsArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		posOpts := core.PositionalOptions{
			Index: parseIndexArg(args.Index),
		}

		session := sessionFromRequest(req)
		expectedETag := cache.GetLastSeenETag(session, filePath)
		count, err := core.DeleteWithOptions(ctx, filePath, args.Where, posOpts, expectedETag, false, false)
		if err != nil {
			if res, ok := preconditionFailedResult(err); ok {
				cache.Invalidate(filePath)
				return res, nil, nil
			}
			return nil, nil, err
		}

		cache.Invalidate(filePath)
		cache.RefreshLastSeenETag(session, filePath)

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("Successfully deleted %d row(s)", count)},
			},
		}, nil, nil
	})

	type SortTableArgs struct {
		File string `json:"file"`
		By   string `json:"by,omitempty" jsonschema:"e.g. id:desc"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_sort",
		Description: "Sort table rows in-place",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args SortTableArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		session := sessionFromRequest(req)
		expectedETag := cache.GetLastSeenETag(session, filePath)
		if err := core.SortTableActionWithOptions(ctx, filePath, args.By, false, expectedETag); err != nil {
			if res, ok := preconditionFailedResult(err); ok {
				cache.Invalidate(filePath)
				return res, nil, nil
			}
			return nil, nil, err
		}
		cache.Invalidate(filePath)
		cache.RefreshLastSeenETag(session, filePath)
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "Table successfully sorted"},
			},
		}, nil, nil
	})

	type GetTableStructureArgs struct {
		File string `json:"file"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rowlite_get_structure",
		Description: "Inspect table columns and constraints",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args GetTableStructureArgs) (*mcp.CallToolResult, any, error) {
		filePath, err := mgr.ResolvePath(ctx, req.Session, args.File)
		if err != nil {
			return nil, nil, err
		}

		cfg, _, err := cache.GetOrParse(ctx, filePath, core.ContentModeNone)
		if err != nil {
			return nil, nil, err
		}
		cache.SetLastSeenETag(sessionFromRequest(req), filePath, cfg.ETag)

		var sb strings.Builder
		if cfg.ETag != "" {
			sb.WriteString(fmt.Sprintf("ETag: %s\n", cfg.ETag))
		}
		sb.WriteString(fmt.Sprintf("Columns: %s\n", strings.Join(cfg.Headers, ", ")))
		if len(cfg.Alignments) > 0 {
			sb.WriteString(fmt.Sprintf("Alignments: %s\n", strings.Join(cfg.Alignments, ", ")))
		}
		if len(cfg.Unique) > 0 {
			sb.WriteString(fmt.Sprintf("Unique Keys: %s\n", strings.Join(cfg.Unique, ", ")))
		}
		if len(cfg.Required) > 0 {
			sb.WriteString(fmt.Sprintf("Required Columns: %s\n", strings.Join(cfg.Required, ", ")))
		}
		if cfg.Sort != "" {
			sb.WriteString(fmt.Sprintf("Sort Configuration: %s\n", cfg.Sort))
		}
		if cfg.Audit.Insert != "" {
			sb.WriteString(fmt.Sprintf("Audit Insert Column: %s\n", cfg.Audit.Insert))
		}
		if cfg.Audit.Edit != "" {
			sb.WriteString(fmt.Sprintf("Audit Edit Column: %s\n", cfg.Audit.Edit))
		}
		if cfg.JournalLog != "" {
			sb.WriteString(fmt.Sprintf("Journal Log: %s\n", cfg.JournalLog))
		}
		if cfg.AutoIncrement.Column != "" {
			sb.WriteString(fmt.Sprintf("AutoIncrement Column: %s (step: %d)\n", cfg.AutoIncrement.Column, cfg.AutoIncrement.Step))
		}

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: sb.String()},
			},
		}, nil, nil
	})

	return server
}

// NewMcpCmd constructs the cobra command for starting the Rowlite stdio MCP server.
func NewMcpCmd() *cobra.Command {
	var rootPath string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Start Rowlite stdio MCP server",
		RunE: func(cmd *cobra.Command, args []string) error {
			server := NewMcpServerWithRoot(rootPath)
			if err := server.Run(cmd.Context(), &mcp.StdioTransport{}); err != nil {
				log.Printf("Server failed: %v", err)
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&rootPath, "root", "r", "", "Workspace root directory for resolving relative file paths")

	return cmd
}
