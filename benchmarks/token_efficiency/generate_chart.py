#!/usr/bin/env python3
"""
Generates benchmark visualizations comparing:
  1. Whole-File Editing (read_file + write_file)
  2. Targeted Editing w/ Fallback (grep_search + replace_file_content + read_file + write_file)
  3. Strict Grep & Replace Only (grep_search + replace_file_content) [when present in snapshot]
  4. Rowlite Native MCP Server (rowlite_update, rowlite_append, etc.)

Loads benchmark data directly from snapshot JSON files (e.g. benchmarks/latest_token_efficiency.json).

Outputs:
  - docs/assets/token-efficiency-tokens.png   (Stacked Horizontal Bar: Prompt vs. Output Tokens)
  - docs/assets/token-efficiency-latency.png  (Horizontal Lollipop: Wall-Clock Turn Latency)
"""

import argparse
import glob
import json
import os
from typing import Any, Dict, List, Optional
import matplotlib.pyplot as plt
from matplotlib.ticker import FuncFormatter
import numpy as np


REPO_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))

# Colorblind-safe Accent Palette (Neutral Grays + Okabe-Ito Orange for Strict Grep + Okabe-Ito Blue for Rowlite)
PALETTE = {
    "whole_prompt": "#CBD5E1",
    "whole_output": "#94A3B8",
    "whole_dot": "#94A3B8",
    "grep_prompt": "#64748B",
    "grep_output": "#334155",
    "grep_dot": "#475569",
    "strict_prompt": "#FDE68A",
    "strict_output": "#E69F00",
    "strict_dot": "#D97706",
    "rowlite_prompt": "#56B4E9",
    "rowlite_output": "#0072B2",
    "rowlite_dot": "#0072B2",
    "alert": "#D55E00",        # Okabe-Ito Vermilion for regressions / OOM / FAIL
    "text_dark": "#0F172A",
    "text_muted": "#475569",
    "grid": "#CBD5E1",
}


def setup_matplotlib():
    plt.rcParams["font.sans-serif"] = ["Segoe UI", "DejaVu Sans", "Helvetica", "Arial"]
    plt.rcParams["font.family"] = "sans-serif"
    plt.rcParams["axes.edgecolor"] = "#CBD5E1"
    plt.rcParams["axes.linewidth"] = 0.8


def load_benchmark_data(input_path: Optional[str] = None) -> Dict[str, Any]:
    """Loads benchmark payload from specified file or discovers the latest snapshot JSON."""
    resolved_path = None
    if input_path and os.path.exists(input_path):
        resolved_path = input_path
    else:
        latest_file = os.path.join(REPO_ROOT, "benchmarks", "latest_token_efficiency.json")
        if os.path.exists(latest_file):
            resolved_path = latest_file
        else:
            json_files = sorted(glob.glob(os.path.join(REPO_ROOT, "benchmarks", "*_token_efficiency.json")))
            if json_files:
                resolved_path = json_files[-1]

    if not resolved_path or not os.path.exists(resolved_path):
        raise FileNotFoundError("No benchmark JSON found in benchmarks/. Please run benchmark_tokens.py --save-snapshot first.")

    with open(resolved_path, "r", encoding="utf-8") as f:
        data = json.load(f)
    print(f"[*] Loaded benchmark data from: {resolved_path}")
    return data


def _split_tokens(entry: Dict[str, Any]) -> tuple[int, int, int]:
    total = int(entry.get("total_tokens", 0))
    prompt = entry.get("total_prompt_tokens")
    completion = entry.get("total_completion_tokens")
    if prompt is None or completion is None:
        return total, 0, total
    return int(prompt), int(completion), total


def _did_use_grep(entry: Dict[str, Any]) -> Optional[bool]:
    turns = entry.get("turn_records")
    if not turns:
        return None
    return any("grep_search" in tr.get("tool_calls", []) for tr in turns)


def extract_chart_vectors(data: Dict[str, Any]) -> Dict[str, Any]:
    benchmarks = data.get("benchmarks", [])
    if not benchmarks:
        raise ValueError("Invalid benchmark JSON: 'benchmarks' list is empty.")

    name_map = {
        "point_update": "Point Update (by Key)",
        "batch_update": "Batch Update (Multi-Row)",
        "append": "Auto-Increment Append",
        "query": "Bounded Slicing Query",
    }

    has_strict_grep = all("baseline_strict_grep" in b for b in benchmarks)

    rows: List[Dict[str, Any]] = []
    num_rows = benchmarks[0].get("num_rows", 50)

    for b in benchmarks:
        sc_id = b.get("scenario", "")
        sc_name = name_map.get(sc_id) or b.get("scenario_name") or sc_id.replace("_", " ").title()

        bw = b.get("baseline_whole", {})
        bg = b.get("baseline_grep", {})
        bsg = b.get("baseline_strict_grep", {}) if has_strict_grep else {}
        r = b.get("rowlite", {})

        pw, cw, tw = _split_tokens(bw)
        pg, cg, tg = _split_tokens(bg)
        psg, csg, tsg = _split_tokens(bsg) if has_strict_grep else (0, 0, 0)
        pr, cr, tr = _split_tokens(r)

        lw = float(bw.get("wall_clock_seconds", 0.0))
        lg = float(bg.get("wall_clock_seconds", 0.0))
        lsg = float(bsg.get("wall_clock_seconds", 0.0)) if has_strict_grep else 0.0
        lr = float(r.get("wall_clock_seconds", 0.0))

        is_oom = (not bw.get("verified", True)) or ("oom" in str(bw.get("final_output", "")).lower())
        strict_failed = has_strict_grep and (not bsg.get("verified", True))
        grep_used = _did_use_grep(bg)

        # Primary comparison target: strict grep when available, otherwise targeted grep
        ref_tokens = tsg if has_strict_grep else tg
        delta_pct_vs_ref = ((tr - ref_tokens) / ref_tokens * 100.0) if ref_tokens > 0 else 0.0

        rows.append({
            "scenario": sc_name,
            "prompt_whole": pw,
            "comp_whole": cw,
            "total_whole": tw,
            "prompt_grep": pg,
            "comp_grep": cg,
            "total_grep": tg,
            "prompt_strict": psg,
            "comp_strict": csg,
            "total_strict": tsg,
            "prompt_rowlite": pr,
            "comp_rowlite": cr,
            "total_rowlite": tr,
            "latency_whole": round(lw, 1),
            "latency_grep": round(lg, 1),
            "latency_strict": round(lsg, 1),
            "latency_rowlite": round(lr, 1),
            "oom_whole": is_oom,
            "strict_failed": strict_failed,
            "grep_used": grep_used,
            "delta_pct_vs_ref": delta_pct_vs_ref,
        })

    # Order unordered categories by Rowlite token delta ascending (biggest savings at top)
    rows.sort(key=lambda item: item["delta_pct_vs_ref"])

    grep_usage_flags = [item["grep_used"] for item in rows if item["grep_used"] is not None]
    all_grep_unused = bool(grep_usage_flags) and not any(grep_usage_flags)
    some_grep_unused = bool(grep_usage_flags) and any(not flag for flag in grep_usage_flags) and not all_grep_unused

    return {
        "model": data.get("model", "qwen3.8-27b"),
        "num_rows": num_rows,
        "has_strict_grep": has_strict_grep,
        "all_grep_unused": all_grep_unused,
        "some_grep_unused": some_grep_unused,
        "scenarios": [item["scenario"] for item in rows],
        "prompt_whole": [item["prompt_whole"] for item in rows],
        "comp_whole": [item["comp_whole"] for item in rows],
        "total_whole": [item["total_whole"] for item in rows],
        "prompt_grep": [item["prompt_grep"] for item in rows],
        "comp_grep": [item["comp_grep"] for item in rows],
        "total_grep": [item["total_grep"] for item in rows],
        "prompt_strict": [item["prompt_strict"] for item in rows],
        "comp_strict": [item["comp_strict"] for item in rows],
        "total_strict": [item["total_strict"] for item in rows],
        "prompt_rowlite": [item["prompt_rowlite"] for item in rows],
        "comp_rowlite": [item["comp_rowlite"] for item in rows],
        "total_rowlite": [item["total_rowlite"] for item in rows],
        "latency_whole": [item["latency_whole"] for item in rows],
        "latency_grep": [item["latency_grep"] for item in rows],
        "latency_strict": [item["latency_strict"] for item in rows],
        "latency_rowlite": [item["latency_rowlite"] for item in rows],
        "oom_whole": [item["oom_whole"] for item in rows],
        "strict_failed": [item["strict_failed"] for item in rows],
        "grep_used": [item["grep_used"] for item in rows],
        "delta_pct_vs_ref": [item["delta_pct_vs_ref"] for item in rows],
    }


def _grep_arm_label(vectors: Dict[str, Any]) -> str:
    if vectors["all_grep_unused"]:
        return "Targeted Tools (read_file used; grep skipped)"
    if vectors["has_strict_grep"]:
        return "Targeted w/ Fallback (grep + read_file)"
    return "Targeted (grep/replace)"


def _style_horizontal_axes(ax):
    ax.invert_yaxis()
    ax.grid(axis="x", linestyle="--", alpha=0.45, color=PALETTE["grid"], zorder=0)
    ax.set_axisbelow(True)
    ax.spines["top"].set_visible(False)
    ax.spines["right"].set_visible(False)
    ax.spines["left"].set_color("#94A3B8")
    ax.spines["bottom"].set_color("#94A3B8")
    ax.tick_params(axis="y", length=0, pad=8, labelsize=10.5, colors=PALETTE["text_dark"])
    ax.tick_params(axis="x", labelsize=10, colors=PALETTE["text_muted"])


def generate_tokens_chart(vectors: Dict[str, Any], output_path: str):
    scenarios = vectors["scenarios"]
    y = np.arange(len(scenarios))
    has_strict = vectors["has_strict_grep"]
    ref_name = "strict grep" if has_strict else "grep"

    if has_strict:
        bar_h = 0.175
        offsets = [-1.65 * (bar_h + 0.025), -0.55 * (bar_h + 0.025), 0.55 * (bar_h + 0.025), 1.65 * (bar_h + 0.025)]
        fig_height = 6.3
    else:
        bar_h = 0.23
        step = bar_h + 0.04
        offsets = [-step, 0.0, step]
        fig_height = 5.6

    fig, ax = plt.subplots(figsize=(9.8, fig_height), dpi=300, constrained_layout=True)

    # Whole-File
    ax.barh(y + offsets[0], vectors["prompt_whole"], bar_h, color=PALETTE["whole_prompt"], linewidth=0, label="Whole-File (read/write)")
    ax.barh(y + offsets[0], vectors["comp_whole"], bar_h, left=vectors["prompt_whole"], color=PALETTE["whole_output"], linewidth=0)

    # Targeted w/ Fallback
    ax.barh(y + offsets[1], vectors["prompt_grep"], bar_h, color=PALETTE["grep_prompt"], linewidth=0, label=_grep_arm_label(vectors))
    ax.barh(y + offsets[1], vectors["comp_grep"], bar_h, left=vectors["prompt_grep"], color=PALETTE["grep_output"], linewidth=0)

    # Strict Grep (optional 4th arm)
    if has_strict:
        ax.barh(y + offsets[2], vectors["prompt_strict"], bar_h, color=PALETTE["strict_prompt"], linewidth=0, label="Strict Grep (grep + replace only)")
        ax.barh(y + offsets[2], vectors["comp_strict"], bar_h, left=vectors["prompt_strict"], color=PALETTE["strict_output"], linewidth=0)

    # Rowlite Native MCP
    r_idx = 3 if has_strict else 2
    ax.barh(y + offsets[r_idx], vectors["prompt_rowlite"], bar_h, color=PALETTE["rowlite_prompt"], linewidth=0, label="Rowlite Native MCP")
    ax.barh(y + offsets[r_idx], vectors["comp_rowlite"], bar_h, left=vectors["prompt_rowlite"], color=PALETTE["rowlite_output"], linewidth=0)

    max_tok = max(
        max(vectors["total_whole"]),
        max(vectors["total_grep"]),
        max(vectors["total_strict"]) if has_strict else 0,
        max(vectors["total_rowlite"]),
    )
    x_pad = max_tok * 0.015

    # Direct right-of-bar annotations
    for i in range(len(scenarios)):
        tw = vectors["total_whole"][i]
        tg = vectors["total_grep"][i]
        tr = vectors["total_rowlite"][i]
        delta = vectors["delta_pct_vs_ref"][i]

        if vectors["oom_whole"][i]:
            ax.text(tw + x_pad, y[i] + offsets[0], f"{tw:,} (OOM)", va="center", ha="left", fontsize=9, fontweight="bold", color=PALETTE["alert"])
        else:
            ax.text(tw + x_pad, y[i] + offsets[0], f"{tw:,}", va="center", ha="left", fontsize=9, color=PALETTE["text_muted"])

        grep_suffix = " (grep unused)" if (vectors["some_grep_unused"] and vectors["grep_used"][i] is False) else ""
        ax.text(tg + x_pad, y[i] + offsets[1], f"{tg:,}{grep_suffix}", va="center", ha="left", fontsize=9, color=PALETTE["text_muted"])

        if has_strict:
            ts = vectors["total_strict"][i]
            if vectors["strict_failed"][i]:
                ax.text(ts + x_pad, y[i] + offsets[2], f"{ts:,} (FAIL)", va="center", ha="left", fontsize=9, fontweight="bold", color=PALETTE["alert"])
            else:
                ax.text(ts + x_pad, y[i] + offsets[2], f"{ts:,}", va="center", ha="left", fontsize=9, color=PALETTE["strict_dot"], fontweight="600")

        delta_str = f"{delta:+.1f}% vs {ref_name}"
        delta_color = PALETTE["rowlite_output"] if delta <= 0 else PALETTE["alert"]
        ax.text(tr + x_pad, y[i] + offsets[r_idx], f"{tr:,}  ({delta_str})", va="center", ha="left", fontsize=9, fontweight="bold", color=delta_color)

    # Subtle inline Prompt / Output cue on top Whole-File bar
    if len(scenarios) > 0 and vectors["prompt_whole"][0] > 3000 and vectors["comp_whole"][0] > 1800:
        ax.text(vectors["prompt_whole"][0] * 0.5, y[0] + offsets[0], "Prompt", va="center", ha="center", fontsize=7.5, color=PALETTE["text_dark"], fontweight="600")
        ax.text(vectors["prompt_whole"][0] + vectors["comp_whole"][0] * 0.5, y[0] + offsets[0], "Output", va="center", ha="center", fontsize=7.5, color="white", fontweight="600")

    ax.set_yticks(y)
    ax.set_yticklabels(scenarios, fontweight="600")
    ax.set_xlim(0, max_tok * 1.32)
    ax.xaxis.set_major_formatter(FuncFormatter(lambda val, _: f"{int(val):,}"))
    ax.set_xlabel("Total Trajectory Tokens (Prompt + Output & Reasoning)", fontsize=10.5, fontweight="600", color=PALETTE["text_dark"], labelpad=8)

    _style_horizontal_axes(ax)

    ax.legend(
        loc="lower left",
        bbox_to_anchor=(0.0, 1.01),
        ncol=2 if has_strict else 3,
        frameon=False,
        fontsize=9,
        handlelength=1.4,
        columnspacing=1.4,
    )

    neg_savings = [-d for d in vectors["delta_pct_vs_ref"] if d < 0]
    if neg_savings:
        lo_s, hi_s = int(round(min(neg_savings))), int(round(max(neg_savings)))
        headline = (
            f"Rowlite MCP cuts mutation tokens by {lo_s}–{hi_s}% vs. {ref_name}"
            if lo_s != hi_s
            else f"Rowlite MCP cuts mutation tokens by {hi_s}% vs. {ref_name}"
        )
    else:
        headline = "AI Agent Trajectory Token Comparison Across Table Operations"

    title_obj = fig.suptitle(
        headline,
        fontsize=13,
        fontweight="bold",
        color=PALETTE["text_dark"],
        ha="left",
    )
    ax.set_title(
        f"{vectors['num_rows']}-row Markdown table · Light = prompt, dark = output + reasoning · {vectors['model']} (n = 1 run)",
        fontsize=9.5,
        color=PALETTE["text_muted"],
        loc="left",
        pad=38 if has_strict else 28,
    )

    fig.canvas.draw()
    title_obj.set_x(ax.get_position().x0)

    plt.savefig(output_path, dpi=300)
    plt.close()
    print(f"[+] Saved tokens chart: {output_path}")


def generate_latency_chart(vectors: Dict[str, Any], output_path: str):
    scenarios = vectors["scenarios"]
    y = np.arange(len(scenarios))
    has_strict = vectors["has_strict_grep"]
    ref_name = "strict grep" if has_strict else "grep"

    if has_strict:
        offsets = [-0.27, -0.09, 0.09, 0.27]
        fig_height = 6.1
    else:
        offsets = [-0.25, 0.0, 0.25]
        fig_height = 5.4

    fig, ax = plt.subplots(figsize=(9.8, fig_height), dpi=300, constrained_layout=True)

    lw_arr = vectors["latency_whole"]
    lg_arr = vectors["latency_grep"]
    ls_arr = vectors["latency_strict"]
    lr_arr = vectors["latency_rowlite"]
    oom_arr = vectors["oom_whole"]

    max_lat = max(
        max(lw_arr),
        max(lg_arr),
        max(ls_arr) if has_strict else 0.0,
        max(lr_arr),
        1.0,
    )
    x_pad = max_lat * 0.018

    # 1. Whole-File
    for i in range(len(scenarios)):
        y_pos = y[i] + offsets[0]
        val = lw_arr[i]
        if oom_arr[i]:
            ax.hlines(y_pos, 0, val, color=PALETTE["alert"], linewidth=1.8, linestyle="--", alpha=0.8, zorder=2)
            ax.scatter(val, y_pos, color=PALETTE["alert"], marker="X", s=80, zorder=3, label="Whole-File (read/write)" if i == 0 else None)
            ax.text(val + x_pad, y_pos, f"{val:.1f}s (OOM)", va="center", ha="left", fontsize=9, fontweight="bold", color=PALETTE["alert"])
        else:
            ax.hlines(y_pos, 0, val, color=PALETTE["whole_dot"], linewidth=2.0, alpha=0.75, zorder=2)
            ax.scatter(val, y_pos, color=PALETTE["whole_dot"], s=65, zorder=3, label="Whole-File (read/write)" if i == 0 else None)
            ax.text(val + x_pad, y_pos, f"{val:.1f}s", va="center", ha="left", fontsize=9, color=PALETTE["text_muted"])

    # 2. Targeted w/ Fallback
    for i in range(len(scenarios)):
        y_pos = y[i] + offsets[1]
        val = lg_arr[i]
        ax.hlines(y_pos, 0, val, color=PALETTE["grep_dot"], linewidth=2.0, alpha=0.85, zorder=2)
        ax.scatter(val, y_pos, color=PALETTE["grep_dot"], s=65, zorder=3, label=_grep_arm_label(vectors) if i == 0 else None)
        grep_suffix = " (grep unused)" if (vectors["some_grep_unused"] and vectors["grep_used"][i] is False) else ""
        ax.text(val + x_pad, y_pos, f"{val:.1f}s{grep_suffix}", va="center", ha="left", fontsize=9, color=PALETTE["text_muted"])

    # 3. Strict Grep (optional 4th arm)
    if has_strict:
        for i in range(len(scenarios)):
            y_pos = y[i] + offsets[2]
            val = ls_arr[i]
            if vectors["strict_failed"][i]:
                ax.hlines(y_pos, 0, val, color=PALETTE["alert"], linewidth=1.8, linestyle="--", alpha=0.8, zorder=2)
                ax.scatter(val, y_pos, color=PALETTE["alert"], marker="X", s=75, zorder=3, label="Strict Grep (grep + replace only)" if i == 0 else None)
                ax.text(val + x_pad, y_pos, f"{val:.1f}s (FAIL)", va="center", ha="left", fontsize=9, fontweight="bold", color=PALETTE["alert"])
            else:
                ax.hlines(y_pos, 0, val, color=PALETTE["strict_dot"], linewidth=2.0, alpha=0.9, zorder=2)
                ax.scatter(val, y_pos, color=PALETTE["strict_dot"], s=70, zorder=3, label="Strict Grep (grep + replace only)" if i == 0 else None)
                ax.text(val + x_pad, y_pos, f"{val:.1f}s", va="center", ha="left", fontsize=9, color=PALETTE["strict_dot"], fontweight="600")

    # 4. Rowlite Native MCP
    r_idx = 3 if has_strict else 2
    speedups = []
    for i in range(len(scenarios)):
        y_pos = y[i] + offsets[r_idx]
        val = lr_arr[i]
        ref_val = ls_arr[i] if has_strict else lg_arr[i]
        ax.hlines(y_pos, 0, val, color=PALETTE["rowlite_dot"], linewidth=2.6, alpha=0.95, zorder=2)
        ax.scatter(val, y_pos, color=PALETTE["rowlite_dot"], s=85, zorder=4, label="Rowlite Native MCP" if i == 0 else None)

        if val > 0 and abs(ref_val - val) < 0.05:
            note = f"same latency vs {ref_name}"
            color = PALETTE["rowlite_dot"]
        elif val > 0 and ref_val > val:
            speedup = ref_val / val
            speedups.append(speedup)
            note = f"{speedup:.1f}× faster vs {ref_name}"
            color = PALETTE["rowlite_dot"]
        else:
            diff = val - ref_val
            note = f"+{diff:.1f}s vs {ref_name}" if diff >= 0 else f"{diff:.1f}s vs {ref_name}"
            color = PALETTE["alert"] if diff > 0 else PALETTE["rowlite_dot"]

        ax.text(val + x_pad, y_pos, f"{val:.1f}s  ({note})", va="center", ha="left", fontsize=9, fontweight="bold", color=color)

    ax.set_yticks(y)
    ax.set_yticklabels(scenarios, fontweight="600")
    ax.set_xlim(0, max_lat * 1.28)
    ax.xaxis.set_major_formatter(FuncFormatter(lambda val, _: f"{val:g}s"))
    ax.set_xlabel("Wall-Clock Turn Latency (Seconds, lower is better)", fontsize=10.5, fontweight="600", color=PALETTE["text_dark"], labelpad=8)

    _style_horizontal_axes(ax)

    ax.legend(
        loc="lower left",
        bbox_to_anchor=(0.0, 1.01),
        ncol=2 if has_strict else 3,
        frameon=False,
        fontsize=9,
        handlelength=1.4,
        columnspacing=1.4,
    )

    if speedups and max(speedups) >= 1.2:
        headline = f"Rowlite MCP executes mutations up to {max(speedups):.1f}× faster than {ref_name}"
    else:
        headline = "AI Agent Turn Latency Across Table Operations"

    title_obj = fig.suptitle(
        headline,
        fontsize=13,
        fontweight="bold",
        color=PALETTE["text_dark"],
        ha="left",
    )
    ax.set_title(
        f"{vectors['num_rows']}-row Markdown table · End-to-end turn latency · {vectors['model']} (n = 1 run)",
        fontsize=9.5,
        color=PALETTE["text_muted"],
        loc="left",
        pad=38 if has_strict else 28,
    )

    fig.canvas.draw()
    title_obj.set_x(ax.get_position().x0)

    plt.savefig(output_path, dpi=300)
    plt.close()
    print(f"[+] Saved latency chart: {output_path}")


def generate_all_charts(data: Dict[str, Any], output_dir: str):
    setup_matplotlib()
    os.makedirs(output_dir, exist_ok=True)
    vectors = extract_chart_vectors(data)
    generate_tokens_chart(vectors, os.path.join(output_dir, "token-efficiency-tokens.png"))
    generate_latency_chart(vectors, os.path.join(output_dir, "token-efficiency-latency.png"))


def main():
    parser = argparse.ArgumentParser(description="Generate benchmark visualization charts")
    parser.add_argument("--input", type=str, default=None, help="Path to benchmark JSON snapshot file")
    parser.add_argument("--output-dir", type=str, default=None, help="Directory to save generated chart PNGs")
    args = parser.parse_args()

    data = load_benchmark_data(args.input)
    output_dir = args.output_dir if args.output_dir else os.path.join(REPO_ROOT, "docs", "assets")
    generate_all_charts(data, output_dir)


if __name__ == "__main__":
    main()
