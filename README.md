# Rowlite

Rowlite is an open-source, lightweight CLI tool and MCP server that works with Markdown tables - create, read, append, update, and delete.
Instead of writing SQL queries or ad-hoc scripts, developers and AI agents interact with tabular data using simple, declarative actions (`list`, `append`, `update`, `delete`, `sort`) directly over columns.

<div align="center">
  <a href="https://github.com/pipik-roman/rowlite">
    <img src="docs/assets/rowlite-demo.gif" alt="Rowlite CLI and MCP Server Demonstration" width="100%" style="max-width: 950px; border-radius: 8px;" />
  </a>
  <p><em>Demonstration of Rowlite initializing tables, executing auto-increment appends, querying, updating, and formatting Markdown in Go.</em></p>
</div>

## Why I created rowlite

One day, I opened a precious Markdown table that was being managed by one of my LLM agents, and was quite surprised.
There should be ~300 entries, but there were around 20.

Because the agent was relying on fragile, ad-hoc scripts to update the file, there was difference in table column count between rows. Some rows had five columns, others had six, and the parsing/writing logic simply ate my data without warning.

I realized few things in that moment:

 - **Agents shouldn't write raw Markdown tables.** Letting an AI manually format pipe-delimited tables (even with prepared scripts) will backfire sooner or later. They need a strict, safe and predictable API. Also, it is a waste of precious tokens.
 - **The storage format shouldn't change.** I didn't want to migrate to SQLite or JSON and lose the beautiful, human-readable simplicity of a `.md` file.

I needed a tool that could guarantee the structural integrity of a standard Markdown table, but act like a database engine under the hood. It had to be simple, bulletproof, and bilingual—equally comfortable being queried by a human in a terminal or manipulated by an AI agent over an MCP connection.

And that is how rowlite was born.

*PS: The table was not in a Git repository, but I was able to recover it in the end.*

## The rowlite Philosophy
- **Schema Guardrails**: No more uneven rows or missing cells. If a row doesn't match the table definition, rowlite corrects it or indicate error.
- **100% Standard Markdown**: Your data remains completely open, human-readable, and perfectly rendered on GitHub or Obsidian.
- **Double-Agent Design**: Fast, native CLI commands for your terminal, and an out-of-the-box MCP server for your AI agents.

## Features
- **Zero-config by default**: Works with standard markdown table, no configuration needed. If you need simple CRUD, just use it.
- **Frontmatter-customization**: Advanced features can be triggered through frontmatter fields (`required`, `unique`, `sort`, `audit`, `journal_log`, `autoincrement`).
- **Auto-increment columns**: Automatically generate sequential integer IDs (e.g. `id:10` or `id:1`) for omitted cells on append.
- **Exact matches** accept `=` or `==` in the CLI and MCP.
- **In-place updates**: Safely edits Markdown GFM tables without disturbing surrounding headings, notes, or descriptions in the document.
- **Sorting and deduplication**: Declare primary columns and sorting columns for simple constraints and ordering.
- **Append**: Simple operation to append new row at the end, ideal for logging tables, preventing find-and-replace issues and inefficiency AI agents tend to have.
- **Auditing-info**: Automatic `created_at` / `updated_at` timestamps on rowlite operations.
- **Model Context Protocol native**: Fully compatible with the MCP specification for seamless integration with AI agent loops (Cursor, Claude Code, Antigravity, etc.) with thread-safe `TableConfig` caching.
- **4-Column Journal log**: Audit table change events to append-only `.log` files (`| timestamp | operation | row_key | details |`).

> 📖 **Parameter & Feature Matrix**: For a complete table of all CLI flags vs. MCP tool arguments with architectural evaluations for AI agentic design, see [**docs/features.md**](docs/features.md).

## Quickstart

### 1. Installation
Choose the installation method best suited for your environment:

#### Method 1: Package Managers (Recommended)
##### macOS & Linux (Homebrew)
```bash
brew tap pipik-roman/tap
brew install rowlite
```

##### Windows (Scoop)
```cmd
scoop bucket add rowlite https://github.com/pipik-roman/scoop-bucket.git
scoop install rowlite
```

#### Method 2: One-Line Install Scripts
##### Linux & macOS (POSIX Shell)
Quickly install the latest binary directly to `/usr/local/bin`:

```bash
curl -fsSL https://raw.githubusercontent.com/pipik-roman/rowlite/main/install.sh | sh
```

##### Windows (PowerShell)
Installs automatically to `%LOCALAPPDATA%\Programs\rowlite` and configures your User `PATH`:

```powershell
irm https://raw.githubusercontent.com/pipik-roman/rowlite/main/install.ps1 | iex
```

#### Method 3: Pre-compiled Binaries
1. Go to the [Releases Page](https://github.com/pipik-roman/rowlite/releases/latest).
2. Download the appropriate archive for your operating system and CPU architecture:
   - **Windows**: `rowlite_<version>_windows_amd64.zip` (or `arm64`)
   - **macOS**: `rowlite_<version>_darwin_arm64.tar.gz` (Apple Silicon) or `darwin_amd64.tar.gz` (Intel)
   - **Linux**: `rowlite_<version>_linux_amd64.tar.gz` (or `arm64`)
3. Extract the archive and move the `rowlite` executable into a folder included in your system's `PATH`.

#### Method 4: From Source (For Go Developers)
If you have Go installed on your machine (1.23+):

```bash
go install github.com/pipik-roman/rowlite/cmd/rowlite@latest
```

Ensure your Go bin directory (typically `~/go/bin` on Unix or `%USERPROFILE%\go\bin` on Windows) is in your system `PATH`.

### 2. Automatic MCP Setup
Rowlite includes an interactive setup driver that automatically configures host AI tools (Cursor, VS Code, Copilot CLI, Claude Desktop, Antigravity, Zed, Cline, Crush, etc.):

```bash
# Run the interactive setup wizard
rowlite mcp-setup

# Or target a specific client globally
rowlite mcp-setup --client cursor
rowlite mcp-setup --client copilot
```

> [!TIP]
> **Need manual JSON configurations or workspace-level setups?**
> Check out the [Complete MCP Configuration Guide](docs/mcp-setup.md) for manual JSON config blocks and setup flags.

## CLI Commands
- `rowlite help` - See CLI help for details
- `rowlite init <file> [--columns "id,name"] [--required "id,name"] [--autoincrement "id:10"] [--audit | --audit-insert | --audit-edit] [--unique "id"] [--sort "id:asc"] [--journal-log "journal.log"]` - Create new markdown table file or update frontmatter constraints in-place (also supports shorthand flags `-c`, `-r`, `-a`, `-i`, `-e`, or combined `-ie`, `-u`, `-s`, `-j`).
- `rowlite structure <file>` - Display column names, alignments, constraints, audit log mappings, and current ETag checksum.
- `rowlite list <file> [--where "..."] [--head N] [--tail N] [--index "..."] [--offset O] [--limit L] [--format auto|pretty|md|json|csv|tsv] [--include-row-number] [--include-metadata]` - Query, filter, and slice rows, e.g. `--where "id=1"`.
- `rowlite count <file> [--where "..."] [--head N] [--tail N] [--index "..."] [--offset O] [--limit L]` - Count queried, filtered, or sliced rows.
- `rowlite append <file> [data-string] [--row '{"col1": "val1"}'] [--if-match "<etag>" | --if-checksum "<etag>" | --checksum "<etag>"]` - Append a row formatted as JSON (supporting native primitives: numbers, booleans, and null) or CSV (or via stdin), applying validations and optional OCC precondition.
- `rowlite update <file> [data-string] [--where "..."] [--set "col=val"] [--data '{"col":"val"}'] [--index "..."] [--head N] [--tail N] [--all] [--dry-run] [--if-match "<etag>"]` - Update matching rows in-place (supports native JSON primitives, pre-state isolation, auto-audit stamping, OCC, and `--all` conditionless safety).
- `rowlite delete <file> [--where "..."] [--head N] [--tail N] [--index "..."] [--offset O] [--limit L] [--all] [--dry-run] [--if-match "<etag>"]` - Delete matching rows from table (supports WHERE filters, positional slicing, change journaling, dry-run, OCC, and `--all` conditionless safety).
- `rowlite sort <file> [--by "column:order,..."] [--trigger]` - Sort table in-place (optionally update frontmatter sort constraint permanently via `--trigger`).
- `rowlite mcp [--root <path>]` - Start Rowlite stdio MCP server (supports client workspace discovery via `roots/list`, dynamic root synchronization, and optional `--root` / `-r` path resolution).
- `rowlite mcp-setup [--client <name>] [--scale global|workspace] [--dry-run]` - Register rowlite MCP server in AI client configuration files.

### Table Initialization (`init`)
Create a new structured Markdown table or update frontmatter constraints in-place:

```bash
# Initialize a new table with autoincrement ID, required columns, and automatic created_at/updated_at audit columns
rowlite init tasks.md --columns "id,task,status,priority" --required "task,status" --autoincrement "id" --audit

# Initialize with custom unique key, autoincrement step, and auto-sort rule
rowlite init tasks.md --columns "id,task,status" --autoincrement "id:10" --unique "id" --sort "id:asc" --audit

# Sort by status first, then by task name within each status
rowlite init queue.md --columns "id,task,status" --required "task" --sort "status asc, task desc" --audit

# Update frontmatter constraints on an existing table without modifying rows
rowlite init existing_table.md --autoincrement "id" --audit
```

### Querying & Slicing Tables
You can filter table rows by content using `--where`, or select rows by position using `--head`, `--tail`, `--index`, and pagination flags (`--offset`, `--limit`).

When combined, positional flags slice directly within the filtered results (e.g. `--where "status == active" --head 5` returns the first 5 active tasks).

#### 1. Content Filtering (`--where`)
Filter rows based on column values. Column names are matched flexibly (e.g. `ITEM name`, `item_name`, or `item-name` all match the `Item Name` header).

* **Supported Operators**:
  * `=` or `==` for an exact match. For example, `--where "id=1"` and `--where "id==1"` select the same rows.
  * `!=` : Not equal.
  * `like` : Case-insensitive text search.
  * `regex` : Regular expression match.

An existing filter keeps its meaning. For example, `looks like rain=yes` searches the `looks` column for `rain=yes`. Use `looks like rain==yes` to compare the column named `looks like rain`.

If both `rate` and `rate=usd` are columns, `rate=usd=8` compares `rate=usd` with `8`. To compare `rate` with the literal value `usd=8`, use `rate==usd=8`.

#### 2. Selecting Rows by Position (0-Based Indexing)
Target rows by line position or paginate through large datasets using **0-based indexing** (matching standard programming language array slicing like `table[0]` and Python `.iloc`):

* `--head [N]`, `-H [N]` : Get the first $N$ rows ($0 \dots N-1$). Defaults to 10 rows when count is omitted; custom values require `=` syntax (e.g. `--head=5` or `-H=5`).
* `--tail [N]`, `-T [N]` : Get the last $N$ rows. Defaults to 10 rows when count is omitted; custom values require `=` syntax (e.g. `--tail=5` or `-T=5`).
* `--index <spec>`, `-i <spec>` : Target specific 0-based rows (`0` for first row), lists (`"0,2,4"`), ranges (`"2..10"`), or stepped slices (`"0..20..2"`). Negative numbers count from the end (e.g. `"-1"` is the last row).
* `--offset <O>` & `--limit <L>` : Skip $O$ rows (0-based) and take up to $L$ rows.
* `--include-row-number` : Include 0-based row numbers (`#` column or `__row_index__` in JSON) in the output.
* `--include-metadata`, `-m` : Include table ETag checksum and row totals in output.

> [!NOTE]
> **0-Based Slicing vs. 1-Based Auto-Increment IDs**:
> Positional parameters (`--index`, `--offset`, `--head`, `--tail`, `#`) are strictly **0-based** to align with programming memory offsets and array operations.
> In contrast, auto-increment surrogate keys (`autoincrement: "id:1"`) are **1-based** ($1, 2, 3, \dots$) to adhere to relational database primary key standards (like SQLite ROWID and MySQL AUTO_INCREMENT) and provide immutable entity identity across row mutations.
> 
> When rows are deleted, auto-increment surrogate keys continue monotonically calculating against the maximum remaining ID on subsequent appends—they do not re-number, decrement, or recycle IDs, ensuring stable entity references across deletions.

#### 3. Optimistic Concurrency Control (`--if-match` / `--if-checksum` / `--checksum`)
When multiple human users or AI agents interact with the same table, race conditions can cause lost updates or sequence conflicts. Rowlite computes a canonical SHA-256 ETag checksum over the table to guarantee state continuity:

```bash
# 1. Read table and obtain current ETag / Checksum
rowlite list tasks.md --format json --include-metadata
# Returns: "meta": { "etag": "a3f8c9b1", "total_rows": 42 }

# 2. Append safely with precondition guarantee (accepts --if-match, --if-checksum, or --checksum)
rowlite append tasks.md '{"task": "Deploy service"}' --if-match a3f8c9b1
# Or using the intuitive checksum alias:
rowlite append tasks.md '{"task": "Deploy service"}' --if-checksum a3f8c9b1
# If another process modified tasks.md in the meantime, the append safely aborts with PRECONDITION_FAILED
```

#### Examples
```powershell
# 1. Get the first 5 high-priority tasks (or omit count for default 10)
rowlite list tasks.md --where "Priority == High" --head=5

# 2. Get the second page of active items (10 per page)
rowlite list tasks.md --where "status like active" --offset 10 --limit 10

# 3. Inspect the last 3 completed tasks with row numbers
rowlite list tasks.md --where "status == done" --tail=3 --include-row-number

# 4. Count active tasks up to default limit of 10
rowlite count tasks.md --where "status == active" --head

# 5. Extract even-numbered rows across the table
rowlite list tasks.md --index "0..50..2"

# 6. Delete completed tasks safely with dry-run preview first
rowlite delete tasks.md --where "status == done" --dry-run
rowlite delete tasks.md --where "status == done"
```

## ⚡ Performance

Built in Go for speed, low memory overhead, and zero external dependencies. Benchmarked on a 10,000-row (1.25 MB) Markdown table:

| Operation | Execution Time |
| :--- | :--- |
| First Rows (`--head`) | **~2.6 ms** |
| Exact Match (`--where`, Windows) | **~13.0 ms** |
| [Exact Match on macOS arm64](benchmarks/2027-01-02_172940_where_equality.md) | **~8.48 ms** (`=`) / **~8.30 ms** (`==`) |
| Fast Count (no filters) | **~14.3 ms** |
| Add Row (Auto-Increment + Audit) | **~15.2 ms** |
| Text Search (`like`) | **~16.5 ms** |
| Row Slicing & Ranges (`--index`) | **~17.7 ms** |
| Sort Table | **~32.0 ms** |
| Streaming Update (`--head 10`) | **~44.8 ms** |
| Streaming Delete (`--head 10`) | **~41.2 ms** |
| In-Memory Row Mutation | **~362 ns** |

> For in-memory caching benchmarks, memory metrics, and reproduction steps, see [BENCHMARKS.md](BENCHMARKS.md).

## 🤖 AI Agent Token Efficiency & Safety (MCP)

When AI coding assistants and autonomous agents manipulate Markdown tables, standard filesystem tools force severe trade-offs:

1. **Whole-File Rewrites Explode Context & Latency**: Emitting hundreds of rows to `write_file` saturates the LLM context window with redundant data (~13,000 tokens for a single edit) and locks the GPU in 35-40 seconds of continuous autoregressive decoding.
2. **Targeted Grep/Replace Causes Table Drift**: Replacing text chunks alters column widths, breaking vertical pipe alignment across the document. Furthermore, regex replacement cannot enforce frontmatter schema constraints (`unique`, `sort`, `audit`), fails on multi-row non-contiguous batch updates, and cannot reliably infer auto-increment keys on unsorted datasets.
3. **Rowlite MCP Provides Deterministic $\mathcal{O}(1)$ Mutations**: Agents invoke declarative Go-native tools (`rowlite_update`, `rowlite_append`, `rowlite_list`) that guarantee table structural integrity, enforce schema constraints, and maintain minimal token footprints.

<div align="center">
  <img src="docs/assets/token-efficiency-tokens.png" alt="AI Agent Token Efficiency Benchmark" width="100%" style="max-width: 900px; border-radius: 8px;" />
  <p><em>Figure 1: Trajectory token breakdown (prompt vs. output + reasoning) across four table operations.</em></p>
  <img src="docs/assets/token-efficiency-latency.png" alt="AI Agent Execution Latency Benchmark" width="100%" style="max-width: 900px; border-radius: 8px; margin-top: 14px;" />
  <p><em>Figure 2: Wall-clock turn latency on NVIDIA DGX Spark architecture across the same four operations.</em></p>
</div>

| Operational Scenario | Whole-File | Grep+Fallback† | Strict Grep | Rowlite Native MCP | vs Strict Grep | Impact |
| :--- | :---: | :---: | :---: | :---: | :---: | :--- |
| **Batch Update (Multi-Row)** | 13,275 tok (39.1s) | 11,681 tok (22.6s) | 25,108 tok (28.7s) | **2,757 tok (3.1s)** | **-89.0%** | **9.3× faster**, atomic multi-row mutation |
| **Auto-Increment Append** | 13,346 tok (39.1s) | 8,880 tok (8.1s) | 17,135 tok (19.6s) | **4,485 tok (5.6s)** | **-73.8%** | **3.5× faster**, surrogate key + auto-audit |
| **Point Update (by Key)** | 13,047 tok (36.8s) | 8,585 tok (5.1s) | 8,003 tok (7.1s) | **2,768 tok (4.1s)** | **-65.4%** | **1.7× faster**, zero formatting drift |
| **Bounded Slicing Query** | 4,183 tok (4.1s) | 4,755 tok (4.1s) | **1,937 tok (3.6s)** | 6,310 tok (7.1s) | +225.8% | Structured schema filtering (grep wins small reads) |

> `†` In all four scenarios above, the Grep+Fallback arm skipped `grep_search` and read the entire file via `read_file` on Turn 1. Full 4-arm results (`qwen3.8-27b` on DGX Spark, 50 rows) are archived in the [Latest Snapshot](benchmarks/2026-11-12_140006_token_efficiency.md).

> Complete benchmark methodology, historical snapshots, and reproduction instructions are available in the [Token Efficiency Benchmark Guide](benchmarks/token_efficiency/README.md) and [Historical Archive](benchmarks/README.md).

## Roadmap
Currently rowlite supports table initialization, querying/filtering, slicing, appending, in-place updating, and row deletion.

Planned features for future releases:
- Insert row at index (`insert`)
- Views (auto-updated filtered copy of original table)
- Official package distributions and package registries

## Tech Stack
- Built in **Go** (for performance).
- CLI framework: [Cobra](https://github.com/spf13/cobra)
- Markdown GFM parsing: [Goldmark](https://github.com/yuin/goldmark)
- Frontmatter parsing: [frontmatter](https://github.com/adrg/frontmatter)
- MCP communication: [official Go SDK](https://github.com/modelcontextprotocol/go-sdk)

## License
MIT License. See [LICENSE](LICENSE) for details.
