# Rowlite Feature & Parameter Matrix (CLI vs. MCP)

This document provides a comprehensive reference of all `rowlite` commands, parameters, and flags across both the **Command-Line Interface (CLI)** and the **Model Context Protocol (MCP)** server.

It documents the **Asymmetric Interface Design** of Rowlite: why parameters exist in the human CLI, which ones are exposed to AI agents via MCP, and the architectural evaluation governing that boundary.

---

## 1. Architectural Philosophy: The Dual-Interface Principle

Rowlite is designed from the ground up to serve two fundamentally different consumers:

```
┌─────────────────────────────────────────────────────────┐
│               Human Developer (Terminal CLI)            │
├─────────────────────────────────────────────────────────┤
│ • Terminal ergonomics: Shorthands (-c, -r, -w, -s)      │
│ • Rich display: Pretty tables, colors, borders, pagers  │
│ • Safety guardrails: Interactive prompts, --all, dry-run│
│ • Flexible input: Positional values, shell expansions   │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│               AI Agent / LLM (MCP Server)               │
├─────────────────────────────────────────────────────────┤
│ • Minimal Schema Tax: Zero bloated or unused properties │
│ • Semantic Integrity: Core schema constraints & types   │
│ • Predictable Payloads: Structured key-value mappings   │
│ • Concurrency Safety: Optimistic locking (if_checksum)  │
│ • Token Economy: High-information density operations    │
└─────────────────────────────────────────────────────────┘
```

### The "Semantic Relevance" Evaluation Rule
When evaluating whether a feature or parameter belongs in MCP, Rowlite adheres to **fitness for agentic purpose rather than rigid numerical property counts**:
1. **Expose in MCP**: Core schema definitions, data integrity constraints, data manipulation selectors, pagination, and concurrency controls that autonomous agents need to execute workflows without escaping to raw shell commands or brittle file rewrites.
2. **Exclude from MCP (CLI Only)**: Human terminal presentation (colors, borders, pretty-printing), interactive confirmations, shell safety switches (`--all`), and terminal pager integration that only consume LLM context tokens without providing operational value.

---

## 2. Global Parameter & Tool Reference Matrix

### 2.1 Table Initialization (`init` / `rowlite_init`)

Initializes a new Markdown table file or updates YAML frontmatter constraints on an existing table.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Columns** | `-c, --columns` | `columns` | `[]string` | `[]` | List of column names to initialize in header. | **Exposed in MCP**. Essential schema definition parameter. |
| **Unique Constraint** | `-u, --unique` | `unique` | `[]string` | `[]` | Columns enforcing unique value constraints. | **Exposed in MCP**. Critical data integrity constraint. |
| **Required Constraint** | `-r, --required` | `required` | `[]string` | `[]` | Columns that cannot be empty or missing on write. | **Exposed in MCP**. Essential schema constraint; prevents incomplete records in agent pipelines. |
| **Default Sort** | `-s, --sort` | `sort` | `string` | `""` | Default sort directive (`col:asc` or `col:desc`). | **Exposed in MCP**. Defines physical table ordering. |
| **Auto-Increment** | `-a, --autoincrement` | `autoincrement` | `string` | `""` | Configures auto-incrementing ID column (`id` or `id:step`). | **Exposed in MCP**. Essential schema feature; allows AI agents to declare auto-incrementing integer sequences during table initialization without manual YAML surgery. |
| **Audit Timestamps** | `--audit` | `audit` | `bool` | `false` | Enables automatic `created_at` / `updated_at` columns on writes. | **Exposed in MCP**. Core operational integrity; eliminates manual timestamp calculation and formatting by AI agents. |
| **Audit Insert Column** | `-i, --audit-insert` | `audit_insert` | `string` | `"created_at"` | Custom column name for insertion timestamp. | **Exposed in MCP**. Enables agents to align auto-audit columns with pre-existing schema conventions. |
| **Audit Edit Column** | `-e, --audit-edit` | `audit_edit` | `string` | `"updated_at"` | Custom column name for modification timestamp. | **Exposed in MCP**. Enables agents to align edit audit columns with pre-existing schema conventions. |
| **Change Journal** | `-j, --journal-log` | `journal_log` | `string` | `""` | Path to change journal log file (`.log`). | **Exposed in MCP**. Enables complete audit trail setup for multi-agent workflows in a single tool call. |

---

### 2.2 Querying & Scanning (`list` / `rowlite_list`)

Scans, filters, projects, and paginates table rows.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Filter Expressions** | `-w, --where` | `where` | `[]string` | `[]` | Filter expressions (`Col = val`, `Col == val`, `Col != val`, `Col like text`, `Col regex pattern`). | **Exposed in MCP**. Primary query selection mechanism. Syntax shared in server instructions. |
| **Row Limit** | `-l, --limit` | `limit` | `*int` | `nil` (all) | Maximum number of rows to return. | **Exposed in MCP**. Vital for LLM context window bounding and token budgeting. |
| **Row Offset** | `-o, --offset` | `offset` | `int` | `0` | Number of matching rows to skip before returning. | **Exposed in MCP**. Essential for pagination across large datasets. |
| **Column Projection** | `-c, --columns` | *Omitted* | `string` | `""` (all) | Comma-separated columns to project in output. | **CLI Only**. MCP returns structured JSON objects; agents filter fields in memory or inspect complete rows. |
| **Head Rows** | `-H, --head` | *Omitted* | `int` | `10` | Display first N rows. | **CLI Only**. Terminal shorthand for `--limit N`. Omitted from MCP to prevent redundant parameter confusion. |
| **Tail Rows** | `-T, --tail` | *Omitted* | `int` | `10` | Display last N rows. | **CLI Only**. Terminal inspection helper; agents use reverse sort + limit for predictable paging. |
| **Query Sort** | `-s, --sort` | *Omitted* | `string` | `""` | Ephemeral sort order for displayed rows. | **CLI Only**. MCP queries reflect on-disk order or default table sort; in-place ordering handled via `rowlite_sort`. |
| **Output Format** | `-f, --format` | *Omitted* | `string` | `"auto"` | Terminal layout: `table`, `json`, `csv`, `tsv`, `md`, `pretty`, `expanded`. | **CLI Only**. Pure presentation feature; MCP protocol always transmits structured JSON. |
| **Colorization** | `--color` | *Omitted* | `bool` | `true` | Enable/disable ANSI terminal colors. | **CLI Only**. Human visual ergonomic; completely useless and toxic to LLM context tokens. |
| **Terminal Pager** | `--no-pager` | *Omitted* | `bool` | `false` | Disable automatic terminal paging. | **CLI Only**. Interactive terminal control; irrelevant to non-interactive agents. |

---

### 2.3 Row Insertion (`append` / `rowlite_append`)

Appends a new row to the table while enforcing unique, required, auto-increment, and audit constraints.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Row Values** | `[values...]` / `--values` | `row` | `map[string]string` | *(Required)* | Key-value pairs mapping column names to cell values. | **Exposed in MCP**. Structured key-value mapping eliminates column-index mismatch errors that plague positional LLM writes. |
| **Optimistic Lock** | `--if-checksum` | `if_checksum` | `string` | `""` | Target table SHA-256 checksum required to succeed. | **Exposed in MCP**. Crucial for preventing race conditions and lost updates in multi-agent environments. |

---

### 2.4 Row Mutation (`update` / `rowlite_update`)

Updates existing rows in-place based on filter expressions or 0-based positional indices.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Column Updates** | `-s, --set` | `set` | `map[string]string` | *(Required)* | Key-value pairs of columns and new cell values. | **Exposed in MCP**. Primary update payload. |
| **Filter Expressions** | `-w, --where` | `where` | `[]string` | `[]` | Criteria for rows to update (`Col = val` or `Col == val`). | **Exposed in MCP**. Primary mutation target selector. |
| **Positional Index** | `-i, --index` | `index` | `any` (`int` or `string`) | `nil` | Exact 0-based row index (`0`) or range (`"2..5"`). | **Exposed in MCP**. Enables high-performance direct single-row edits without scanning filter evaluation. |
| **Optimistic Lock** | `--if-checksum` | `if_checksum` | `string` | `""` | Required table SHA-256 checksum. | **Exposed in MCP**. Essential concurrency guard for safe multi-agent collaborative editing. |
| **All Rows Safety** | `--all` | *Omitted* | `bool` | `false` | Required flag to execute update without `--where`. | **CLI Only**. Human safety rail to prevent catastrophic accidental updates (`rowlite update t.md -s status=done`). In MCP, omitting selectors is prohibited. |
| **Dry-Run Preview** | `--dry-run` | *Omitted* | `bool` | `false` | Previews changes without writing to disk. | **CLI Only**. Interactive inspection helper. |

---

### 2.5 Row Deletion (`delete` / `rowlite_delete`)

Deletes matching rows or row index ranges while preserving surrounding document content.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Filter Expressions** | `-w, --where` | `where` | `[]string` | `[]` | Criteria for rows to delete. | **Exposed in MCP**. Primary target selector. |
| **Positional Index** | `-i, --index` | `index` | `any` (`int` or `string`) | `nil` | Exact 0-based row index (`0`) or range (`"2..5"`). | **Exposed in MCP**. Direct positional deletion. |
| **Optimistic Lock** | `--if-checksum` | `if_checksum` | `string` | `""` | Required table SHA-256 checksum. | **Exposed in MCP**. Concurrency guard against stale deletions. |
| **All Rows Safety** | `--all` | *Omitted* | `bool` | `false` | Required flag to wipe all rows without `--where`. | **CLI Only**. Human safety rail against accidental table clearing. |
| **Dry-Run Preview** | `--dry-run` | *Omitted* | `bool` | `false` | Previews rows to delete without writing. | **CLI Only**. Interactive shell helper. |

---

### 2.6 Table Sorting (`sort` / `rowlite_sort`)

Reorders table rows physically on disk according to column directives.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Sort Directive** | `-b, --by` | `by` | `string` | `""` | Column and direction (`id:asc`, `status:desc`). | **Exposed in MCP**. Direct operational control over physical on-disk table layout. |

---

### 2.7 Row Counting (`count` / `rowlite_count`)

Counts total or matching rows in $O(1)$ token overhead without returning tabular row data.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Filter Expressions** | `-w, --where` | `where` | `[]string` | `[]` | Filter criteria for counted rows. | **Exposed in MCP**. Allows agents to check existence or count matching rows with minimal token consumption. |

---

### 2.8 Structure Introspection (`structure` / `rowlite_get_structure`)

Inspects column headers, data types, and configured frontmatter constraints.

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **File Path** | `[file]` (Positional) | `file` | `string` | *(Required)* | Target Markdown table file path. | **Exposed in MCP**. Fundamental target identifier. |
| **Format** | `-f, --format` | *Omitted* | `string` | `"auto"` | Terminal layout (`pretty`, `json`, `yaml`). | **CLI Only**. MCP tool returns structured introspection JSON directly. |

---

### 2.9 MCP Setup Driver (`mcp-setup` / `setup-mcp`)

Automated client configuration utility for registering Rowlite with host AI environments (Cursor, VS Code, Antigravity, Claude, etc.).

| Parameter / Flag | CLI Flag | MCP Argument | Type | Default | Description | MCP Evaluation & Architecture Rationale |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Target Client** | `-c, --client` | *N/A* | `string` | *(Interactive)* | Target environment (`cursor`, `vscode`, `antigravity`, `claude`, etc.). | **CLI Only**. Host installer driver; not exposed as an MCP tool. |
| **Configuration Scale** | `-s, --scale` | *N/A* | `string` | `"global"` | Target scope (`global` user config vs. `workspace` repo config). | **CLI Only**. Host installer driver. |
| **Dry Run Preview** | `--dry-run` | *N/A* | `bool` | `false` | Preview projected config modifications without disk writes. | **CLI Only**. Host installer driver. |

---

## 3. Summary of MCP Interface Design Rules

When authoring or reviewing new Rowlite features:

1. **Never count properties to judge quality**: Hardwired property caps ($\le 4$) punish high-leverage capabilities (like `required`) and permit useless flags.
2. **Evaluate against Agentic Utility**: If an agent needs a parameter to enforce constraints, select data, or prevent race conditions, expose it in MCP.
3. **Strip Presentation & Human Ergonomics**: Terminal colors, border formatting, pagers, confirmation prompts (`--all`), and convenience aliases (`--head`/`--tail`) must never leak into MCP schemas.
4. **Leverage Shared Instructions**: Document general syntax (filter operators, sort directions) in `ServerOptions.Instructions` once, rather than cluttering individual tool descriptions.
