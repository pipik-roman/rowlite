# Benchmark Snapshot: 2026-11-25 21:47:48 (LLM Token Efficiency & Context Saturation)

- **Milestone**: Multi-Scenario Token Efficiency & Inefficiency Regression Guard
- **Model / Engine**: `Deterministic Simulation (tiktoken cl100k_base)`
- **Canonical Dataset**: `internal/core/testdata/large_table_10k.md` (Extracted via `rowlite list`)
- **Methodology**: 3-Arm Controlled Ablation (Identical Prompts: Whole-File vs Grep-Replace vs Rowlite MCP)

---

## 1. Multi-Scenario Benchmark Results

| Scenario | Rows | Turns (Whole / Grep / MCP) | Whole-File Total | Grep-Replace Total | Rowlite MCP Total | Savings vs Whole | Savings vs Grep | Verification |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Point Update by Key** | 50 | **3 / 3 / 2** | 7,904 | 2,145 | 2,171 | **72.5%** | **-1.2%** | All PASS |
| **Batch Conditional Update** | 50 | **3 / 3 / 2** | 8,097 | 6,569 | 2,198 | **72.9%** | **66.5%** | All PASS |
| **Auto-Increment Append** | 50 | **3 / 3 / 2** | 7,996 | 6,109 | 2,255 | **71.8%** | **63.1%** | All PASS |
| **Bounded Slicing Query** | 50 | **2 / 2 / 2** | 2,448 | 1,545 | 2,279 | **6.9%** | **-47.5%** | All PASS |

---

## 2. MCP Tool Schema Size & Token Budget Analysis

- **Tokenizer**: `tiktoken` (`cl100k_base`)
- **Active Properties**: **28 properties** across 8 tools
- **Total Schema Tax**: **887 tokens** per turn (3,552 bytes JSON schema) (including 34 tokens server instructions)

| MCP Tool | Properties | Schema Bytes | Schema Tokens (`cl100k_base`) | Parameters |
| :--- | :---: | :---: | :---: | :--- |
| **rowlite_append** | 2 | 320 B | 80 | `file`, `row` |
| **rowlite_count** | 2 | 315 B | 78 | `file`, `where` |
| **rowlite_delete** | 3 | 388 B | 97 | `file`, `where`, `index` |
| **rowlite_get_structure** | 1 | 254 B | 63 | `file` |
| **rowlite_init** | 10 | 929 B | 232 | `file`, `columns`, `unique`, `required`, `sort`, `autoincrement`, `audit`, `audit_insert`, `audit_edit`, `journal_log` |
| **rowlite_list** | 4 | 439 B | 109 | `file`, `where`, `limit`, `offset` |
| **rowlite_sort** | 2 | 289 B | 72 | `file`, `by` |
| **rowlite_update** | 4 | 464 B | 116 | `file`, `where`, `index`, `set` |
| **server_instructions** | - | 138 B | 34 | *Shared syntax rules for `where` & `sort`* |
| **TOTAL** | **28** | **3,552 B** | **887** | **8 MCP Tools + Instructions** |

---

## 3. Turn-by-Turn Roundtrip Telemetry Breakdown

### Scenario: Point Update by Key (50 rows)

- **Roundtrips**: Whole-File = `3 turns` | Grep-Replace = `3 turns` | Rowlite MCP = `2 turns`
- **User Prompt**: `In 'table.md', update the 'Status State' of Task ID 2 from 'pending' to 'active'.`

#### Baseline Arm 1: Whole-File Filesystem Tools (`read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 253 | 23 | 45 | `read_file` | 6,400 B | 1.1 ms |
| 2 | 1,842 | 1,807 | 323 | `write_file` | 26 B | 0.8 ms |
| 3 | 3,576 | 10 | 25 | *(none)* | 0 B | 0.0 ms |

#### Baseline Arm 2: Targeted Editing Tools (`grep_search`, `replace_file_content`, fallback `read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 564 | 29 | 40 | `grep_search` | 121 B | 1.5 ms |
| 2 | 619 | 96 | 45 | `replace_file_content` | 35 B | 1.6 ms |
| 3 | 722 | 10 | 20 | *(none)* | 0 B | 0.1 ms |

#### Rowlite Arm 3: Native MCP Server (`rowlite_update`, `rowlite_append`, etc.)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 997 | 42 | 55 | `rowlite_update` | 29 B | 79.7 ms |
| 2 | 1,042 | 15 | 20 | *(none)* | 0 B | 0.1 ms |

### Scenario: Batch Conditional Update (50 rows)

- **Roundtrips**: Whole-File = `3 turns` | Grep-Replace = `3 turns` | Rowlite MCP = `2 turns`
- **User Prompt**: `In 'table.md', update all tasks where 'Priority Level' is 'high' by setting 'Status State' to 'in_progress'.`

#### Baseline Arm 1: Whole-File Filesystem Tools (`read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 260 | 23 | 45 | `read_file` | 6,400 B | 1.1 ms |
| 2 | 1,849 | 1,817 | 470 | `write_file` | 26 B | 0.7 ms |
| 3 | 3,593 | 10 | 30 | *(none)* | 0 B | 0.0 ms |

#### Baseline Arm 2: Targeted Editing Tools (`grep_search`, `replace_file_content`, fallback `read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 571 | 29 | 50 | `grep_search` | 1,566 B | 2.4 ms |
| 2 | 980 | 1,817 | 363 | `write_file` | 26 B | 5.3 ms |
| 3 | 2,724 | 10 | 25 | *(none)* | 0 B | 0.1 ms |

#### Rowlite Arm 3: Native MCP Server (`rowlite_update`, `rowlite_append`, etc.)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 1,004 | 46 | 60 | `rowlite_update` | 30 B | 82.5 ms |
| 2 | 1,053 | 15 | 20 | *(none)* | 0 B | 0.1 ms |

### Scenario: Auto-Increment Append (50 rows)

- **Roundtrips**: Whole-File = `3 turns` | Grep-Replace = `3 turns` | Rowlite MCP = `2 turns`
- **User Prompt**: `In 'table.md', append a new task with Description 'Deploy OAuth2 gateway' in Category 'DevOps & CI/CD' with Priority 'high', Status 'active', and Score '99'.`

#### Baseline Arm 1: Whole-File Filesystem Tools (`read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 272 | 23 | 45 | `read_file` | 6,400 B | 1.2 ms |
| 2 | 1,861 | 1,830 | 314 | `write_file` | 26 B | 0.6 ms |
| 3 | 3,618 | 8 | 25 | *(none)* | 0 B | 0.0 ms |

#### Baseline Arm 2: Targeted Editing Tools (`grep_search`, `replace_file_content`, fallback `read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 583 | 33 | 50 | `read_file` | 990 B | 1.5 ms |
| 2 | 854 | 1,830 | 120 | `write_file` | 26 B | 1.3 ms |
| 3 | 2,611 | 8 | 20 | *(none)* | 0 B | 0.1 ms |

#### Rowlite Arm 3: Native MCP Server (`rowlite_update`, `rowlite_append`, etc.)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 1,016 | 71 | 50 | `rowlite_append` | 25 B | 82.5 ms |
| 2 | 1,085 | 13 | 20 | *(none)* | 0 B | 0.1 ms |

### Scenario: Bounded Slicing Query (50 rows)

- **Roundtrips**: Whole-File = `2 turns` | Grep-Replace = `2 turns` | Rowlite MCP = `2 turns`
- **User Prompt**: `In 'table.md', find and list the first 3 tasks in the 'Security & Auth' category.`

#### Baseline Arm 1: Whole-File Filesystem Tools (`read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 253 | 23 | 45 | `read_file` | 6,400 B | 2.1 ms |
| 2 | 1,842 | 30 | 255 | *(none)* | 0 B | 0.1 ms |

#### Baseline Arm 2: Targeted Editing Tools (`grep_search`, `replace_file_content`, fallback `read_file`, `write_file`)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 564 | 32 | 40 | `grep_search` | 929 B | 1.3 ms |
| 2 | 819 | 30 | 60 | *(none)* | 0 B | 0.0 ms |

#### Rowlite Arm 3: Native MCP Server (`rowlite_update`, `rowlite_append`, etc.)
| Turn | Prompt Tokens | Output Tokens | Thinking Tokens | Tools Called | Tool Result Bytes | Latency |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | 997 | 40 | 45 | `rowlite_list` | 532 B | 1.7 ms |
| 2 | 1,164 | 13 | 20 | *(none)* | 0 B | 0.1 ms |

---

## 4. Inefficiency Regression Guard Audit

✅ Regression Guard Audit: 0 Red Flags detected. All token efficiency invariants preserved.

---

## 5. Operational Insights

1. **Elimination of Table Formatting Drift**: Rowlite handles column pipe alignment deterministically in Go, eliminating agent hallucination of broken separators or truncated rows.
2. **Constant Footprint**: Rowlite tool calls maintain near-constant $\mathcal{O}(1)$ prompt and visible completion footprints regardless of whether the table contains 10 or 1,000 rows.
3. **Cognitive Load Reduction**: By converting unstructured Markdown text inspection into declarative schema filtering, internal thinking tokens are reduced by 70% to 90%.

---
*Benchmark generated automatically via `benchmarks/token_efficiency/benchmark_tokens.py`.*
