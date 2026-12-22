#!/usr/bin/env python3
"""Mixed-arm campaign analyzer (plan §5.4).

Extracts the mixed-specific metrics from a campaign's recorded rows and session
transcripts, without touching the evalstats schema:

  1. standard metrics stay evalstats' job (passes, TokensPerSolved, CostPerRun,
     bootstrap intervals); this script only prints a plain per-bucket run/solve/
     spend summary beside them;
  2. self-selection share  — fraction of solved `mixed` runs that invoked
     `codemode` at least once, per bucket;
  3. first-write choice    — on mutating tasks, whether the first file mutation
     was a direct `write`/`edit` call or a `codemode` call that applied a file;
  4. multi-target batch rate — fraction of solved `mixed` `v4-bulk` runs with at
     least one confirmed multi-target (>1 file) `codemode` commit;
  5. surface churn         — counts of `codemode` calls whose result was refused
     (a disabled live capability), failed (carrying its failure class, with
     `limit` counted separately), or stopped, plus the failed / calls rate.

Smoke rows (labels ending `-smoke`) are skipped by default; --include-smoke
includes them for the Phase 2 §6.2 smoke gate.

Rows are read from the campaign runner's per-session label files
`<results>/<tag>-<arm>-<scenario>-<run>.jsonl`; the session transcript for each
row is `<results>/<label>/<scenario>-<run>.jsonl`. Smoke labels are skipped.

    python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r1
    python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r2 --include-smoke
    python3 test/evals/codemode-campaign/analyze_mixed.py --tag mixed-r1 --json
    python3 test/evals/codemode-campaign/analyze_mixed.py --selftest
"""
import argparse
import collections
import json
import pathlib
import re
import sys
import tempfile

BUCKETS = {"v4-bulk": "bulk", "v4-triage": "triage"}
EVERYDAY = {"bugfix", "feature", "reuse", "refactor", "vague"}
MUTATING_BUCKETS = ("bulk", "everyday")
CHURN_KINDS = ("refused", "failed", "stopped")


def bucket_of(scenario):
    if scenario in BUCKETS:
        return BUCKETS[scenario]
    if scenario in EVERYDAY:
        return "everyday"
    return "other"


def parse_calls(path):
    """Ordered tool calls of one session transcript: [{name, result}]."""
    calls = []
    by_id = {}
    with open(path, "rb") as f:
        for raw in f:
            try:
                e = json.loads(raw)
            except Exception:
                continue
            t = e.get("type")
            if t == "tool_use":
                call = ((e.get("toolUse") or {}).get("call") or {})
                cid = call.get("id")
                name = call.get("name")
                if not name:
                    continue
                entry = {"id": cid, "name": name, "result": None}
                calls.append(entry)
                if cid:
                    by_id[cid] = entry
            elif t == "tool_result":
                tr = e.get("toolResult") or {}
                entry = by_id.get(tr.get("callId"))
                if entry is not None and entry["result"] is None:
                    entry["result"] = tr.get("content")
    return calls


def read_envelope(content):
    """Decode a codemode tool result's JSON envelope, or None when not JSON."""
    if not isinstance(content, str) or not content:
        return None
    try:
        env = json.loads(content)
    except Exception:
        return None
    return env if isinstance(env, dict) else None


def codemode_result(content):
    """Classify one codemode result: kind, failure class, applied files, multi-target flag."""
    env = read_envelope(content)
    if env is None:
        return {"kind": "failed", "class": "", "applied": 0, "multi_target": False}
    applied = 0
    if isinstance(env.get("applied"), list):
        applied = len(env["applied"])
    batch = env.get("batch")
    if isinstance(batch, dict):
        try:
            applied = max(applied, int(batch.get("applied") or 0))
        except (TypeError, ValueError):
            pass
    status = env.get("status")
    cls = ""
    if status:
        cls = str(env.get("class") or "")
        if cls == "refused" or status == "refused":
            kind = "refused"
        elif status == "stopped":
            kind = "stopped"
        else:
            # failed, unserializable and any other typed failure are one churn
            # bucket; the class is carried so `limit` is counted separately.
            kind = "failed"
    else:
        kind = "success"
    return {"kind": kind, "class": cls, "applied": applied, "multi_target": applied > 1}


def summarize_calls(calls):
    """Per-session mixed metrics from an ordered call list."""
    codemode_used = False
    codemode_calls = 0
    multi_target = False
    churn = collections.Counter()
    failure_classes = collections.Counter()
    first_write = "none"
    for c in calls:
        if c["name"] in ("write", "edit"):
            if first_write == "none":
                first_write = "direct"
            continue
        if c["name"] != "codemode":
            continue
        codemode_used = True
        codemode_calls += 1
        res = codemode_result(c["result"])
        if res["kind"] != "success":
            churn[res["kind"]] += 1
            if res["class"]:
                failure_classes[res["class"]] += 1
        if res["applied"] >= 1 and first_write == "none":
            first_write = "codemode"
        if res["multi_target"]:
            multi_target = True
    return {
        "codemode_used": codemode_used,
        "codemode_calls": codemode_calls,
        "first_write": first_write,
        "multi_target": multi_target,
        "churn": {k: int(churn.get(k, 0)) for k in CHURN_KINDS},
        "classes": {k: int(v) for k, v in sorted(failure_classes.items())},
    }


def collect(results_dir, tag, include_smoke=False):
    """Read every row for the tag (smoke rows only with include_smoke), with its transcript summary."""
    results_dir = pathlib.Path(results_dir)
    runs = []
    prefix = tag + "-"
    label_re = re.compile(r"^(off|on|mixed)-(.+)-(\d+)$")
    for p in sorted(results_dir.glob("*.jsonl")):
        stem = p.stem
        if not stem.startswith(prefix):
            continue
        rest = stem[len(prefix):]
        is_smoke = rest.endswith("-smoke")
        if is_smoke:
            if not include_smoke:
                continue  # smoke labels are skipped unless --include-smoke
            rest = rest[:-len("-smoke")]
        m = label_re.match(rest)
        if not m:
            continue  # ledger and unrelated files
        arm, scen, run = m.group(1), m.group(2), int(m.group(3))
        try:
            lines = p.read_text().splitlines()
        except OSError:
            continue
        for line in lines:
            if not line.strip():
                continue
            try:
                row = json.loads(line)
            except Exception:
                continue
            scenario_full = str(row.get("scenario") or f"{scen}.1")
            tr = results_dir / stem / f"{scenario_full}-{row.get('run', run)}.jsonl"
            stats = {"missing": True}
            if tr.is_file():
                stats = summarize_calls(parse_calls(tr))
                stats["missing"] = False
            runs.append({
                "label": stem,
                "arm": arm,
                "scenario": scenario_full.split(".")[0],
                "bucket": bucket_of(scenario_full.split(".")[0]),
                "run": int(row.get("run", run)),
                "pass": bool(row.get("pass")),
                "cost": float(row.get("cost") or 0.0),
                "smoke": is_smoke,
                "stats": stats,
            })
    return runs


def analyze(results_dir, tag, include_smoke=False):
    runs = collect(results_dir, tag, include_smoke=include_smoke)
    out = {
        "tag": tag,
        "include_smoke": include_smoke,
        "runs": len(runs),
        "buckets": {},
        "mixed": {
            "self_selection": {},
            "first_write_choice": {},
            "multi_target_batch_rate": {"numerator": 0, "denominator": 0, "rate": None},
            "churn": {"calls": 0, "refused": 0, "failed": 0, "stopped": 0, "limit": 0},
            "failure_classes": {},
            "missing_transcripts": 0,
        },
    }
    for arm in ("off", "mixed"):
        for b in ("bulk", "triage", "everyday", "other"):
            sel = [r for r in runs if r["arm"] == arm and r["bucket"] == b]
            if not sel:
                continue
            out["buckets"].setdefault(b, {})[arm] = {
                "runs": len(sel),
                "solved": sum(1 for r in sel if r["pass"]),
                "spend": round(sum(r["cost"] for r in sel), 6),
            }

    mixed = [r for r in runs if r["arm"] == "mixed"]
    for b in ("bulk", "triage", "everyday", "other"):
        solved = [r for r in mixed if r["bucket"] == b and r["pass"]]
        if not solved:
            continue
        used = sum(1 for r in solved if r["stats"].get("codemode_used"))
        out["mixed"]["self_selection"][b] = {
            "solved": len(solved), "with_codemode": used,
            "share": round(used / len(solved), 4),
        }
    fw = collections.Counter()
    for r in mixed:
        if r["pass"] and r["bucket"] in MUTATING_BUCKETS:
            fw[r["stats"].get("first_write", "none")] += 1
    if fw:
        out["mixed"]["first_write_choice"] = {
            "direct": fw["direct"], "codemode": fw["codemode"], "none": fw["none"],
            "denominator": sum(fw.values()),
        }
    solved_bulk = [r for r in mixed if r["bucket"] == "bulk" and r["pass"]]
    if solved_bulk:
        num = sum(1 for r in solved_bulk if r["stats"].get("multi_target"))
        out["mixed"]["multi_target_batch_rate"] = {
            "numerator": num, "denominator": len(solved_bulk),
            "rate": round(num / len(solved_bulk), 4),
        }
    total = out["mixed"]["churn"]
    classes = collections.Counter()
    for r in mixed:
        s = r["stats"]
        if s.get("missing"):
            out["mixed"]["missing_transcripts"] += 1
            continue
        total["calls"] += int(s.get("codemode_calls", 0))
        for k in CHURN_KINDS:
            total[k] += int((s.get("churn") or {}).get(k, 0))
        for name, count in (s.get("classes") or {}).items():
            classes[name] += int(count)
    out["mixed"]["failure_classes"] = {k: int(v) for k, v in sorted(classes.items())}
    total["limit"] = int(classes.get("limit", 0))
    return out


def render(summary):
    suffix = " (smoke included)" if summary.get("include_smoke") else ""
    lines = [f"tag {summary['tag']} — runs: {summary['runs']} session row(s){suffix}"]
    lines.append("")
    lines.append("%-8s %-6s %6s %7s %10s" % ("bucket", "arm", "runs", "solved", "spendUSD"))
    for b in ("bulk", "triage", "everyday", "other"):
        for arm in ("off", "mixed"):
            a = summary["buckets"].get(b, {}).get(arm)
            if not a:
                continue
            lines.append("%-8s %-6s %6d %7d %10.4f" % (b, arm, a["runs"], a["solved"], a["spend"]))
    m = summary["mixed"]
    lines.append("")
    lines.append("mixed-arm metrics")
    lines.append("self-selection share (solved runs that invoked codemode):")
    for b, s in m["self_selection"].items():
        lines.append("  %-8s %d/%d  %.4f" % (b, s["with_codemode"], s["solved"], s["share"]))
    if not m["self_selection"]:
        lines.append("  (no solved mixed runs)")
    fw = m["first_write_choice"]
    if fw:
        lines.append("first-write choice (solved mixed, mutating buckets): direct=%d codemode=%d none=%d (of %d)"
                     % (fw["direct"], fw["codemode"], fw["none"], fw["denominator"]))
    else:
        lines.append("first-write choice: (no solved mixed mutating runs)")
    mb = m["multi_target_batch_rate"]
    if mb["denominator"]:
        lines.append("multi-target batch rate (solved mixed v4-bulk): %d/%d  %.4f"
                     % (mb["numerator"], mb["denominator"], mb["rate"]))
    else:
        lines.append("multi-target batch rate (solved mixed v4-bulk): (no solved mixed v4-bulk runs)")
    ch = m["churn"]
    calls = ch["calls"]
    rate = "%d/%d (%.2f%%)" % (ch["failed"], calls, 100.0 * ch["failed"] / calls) if calls else "0/0 (n/a)"
    lines.append("surface churn (all mixed runs): codemode calls %d — refused %d, failed %d, stopped %d"
                 % (calls, ch["refused"], ch["failed"], ch["stopped"]))
    lines.append("failed / calls: %s; limit-class failures: %d" % (rate, ch.get("limit", 0)))
    fc = m.get("failure_classes") or {}
    if fc:
        lines.append("failure classes: " + ", ".join(f"{k}={fc[k]}" for k in sorted(fc)))
    if m["missing_transcripts"]:
        lines.append("note: %d row(s) had no transcript on disk" % m["missing_transcripts"])
    return "\n".join(lines)


# ── Selftest (hermetic; synthetic rows and transcripts) ─────────────────────

def _write_transcript(path, calls):
    """calls: list of (name, result_content_or_None); writes session events."""
    path.parent.mkdir(parents=True, exist_ok=True)
    events = [{"type": "session", "session": {"codemodeSurface": "mixed-stage-surface/1"}}]
    for i, (name, content) in enumerate(calls):
        cid = f"c{i}"
        events.append({"type": "tool_use", "toolUse": {"call": {"id": cid, "name": name, "input": {}}}})
        events.append({"type": "tool_result", "toolResult": {"callId": cid, "content": content if content is not None else ""}})
    path.write_text("".join(json.dumps(e) + "\n" for e in events))


def _write_row(results, label, scenario, run, passed, cost):
    p = results / f"{label}.jsonl"
    p.write_text(json.dumps({"scenario": scenario, "label": label, "run": run, "pass": passed, "cost": cost}) + "\n")


def selftest():
    ok = {"version": 1, "text": [], "calls": 1, "ms": 1, "value": None}
    applied2 = dict(ok, applied=[{"path": "a.go"}, {"path": "b.go"}],
                    batch={"outcome": "applied", "staged": 2, "applied": 2, "discarded": 0,
                           "atomic": False, "manifest": [], "targets": []})
    applied1 = dict(ok, applied=[{"path": "a.go"}])
    refused = {"version": 1, "status": "failed", "class": "refused", "message": "tools.shell is disabled in mixed mode", "calls": 1, "ms": 1}
    failed = {"version": 1, "status": "failed", "class": "syntax", "message": "SyntaxError: unexpected token", "calls": 1, "ms": 1}
    limit = {"version": 1, "status": "failed", "class": "limit", "message": "more than 256 host calls", "calls": 1, "ms": 1}
    with tempfile.TemporaryDirectory() as td:
        results = pathlib.Path(td)
        tag = "mixed-r1"
        # 1: mixed bulk, solved, read-only codemode then a 2-file apply → codemode
        #    first write, multi-target; then a refused, a syntax failure and a
        #    limit-class failure (churn + failure classes).
        _write_transcript(results / f"{tag}-mixed-v4-bulk-1" / "v4-bulk.1-1.jsonl", [
            ("codemode", json.dumps(ok)), ("codemode", json.dumps(applied2)),
            ("codemode", json.dumps(refused)), ("codemode", json.dumps(failed)),
            ("codemode", json.dumps(limit))])
        _write_row(results, f"{tag}-mixed-v4-bulk-1", "v4-bulk.1", 1, True, 0.05)
        # 2: mixed bulk, solved, direct edit first then a 1-file codemode apply.
        _write_transcript(results / f"{tag}-mixed-v4-bulk-2" / "v4-bulk.1-2.jsonl", [
            ("edit", "ok"), ("codemode", json.dumps(applied1))])
        _write_row(results, f"{tag}-mixed-v4-bulk-2", "v4-bulk.1", 2, True, 0.04)
        # 3: mixed bulk, solved, direct write only → not self-selected.
        _write_transcript(results / f"{tag}-mixed-v4-bulk-3" / "v4-bulk.1-3.jsonl", [("write", "ok")])
        _write_row(results, f"{tag}-mixed-v4-bulk-3", "v4-bulk.1", 3, True, 0.03)
        # 4: mixed bulk, failed, codemode only → not in solved denominators.
        _write_transcript(results / f"{tag}-mixed-v4-bulk-4" / "v4-bulk.1-4.jsonl", [
            ("codemode", json.dumps(ok))])
        _write_row(results, f"{tag}-mixed-v4-bulk-4", "v4-bulk.1", 4, False, 0.01)
        # 5: mixed triage, solved, direct reads only → self-selection 0.
        _write_transcript(results / f"{tag}-mixed-v4-triage-1" / "v4-triage.1-1.jsonl", [("read", "rows")])
        _write_row(results, f"{tag}-mixed-v4-triage-1", "v4-triage.1", 1, True, 0.008)
        # 6: mixed everyday, solved, direct write first, then codemode read.
        _write_transcript(results / f"{tag}-mixed-bugfix-1" / "bugfix.1-1.jsonl", [
            ("write", "ok"), ("codemode", json.dumps(ok))])
        _write_row(results, f"{tag}-mixed-bugfix-1", "bugfix.1", 1, True, 0.02)
        # 7: off bulk, solved, direct write.
        _write_transcript(results / f"{tag}-off-v4-bulk-1" / "v4-bulk.1-1.jsonl", [("write", "ok")])
        _write_row(results, f"{tag}-off-v4-bulk-1", "v4-bulk.1", 1, True, 0.06)
        # 8: smoke label + transcript (excluded by default, read with --include-smoke).
        _write_transcript(results / f"{tag}-mixed-v4-bulk-1-smoke" / "v4-bulk.1-1.jsonl", [
            ("codemode", json.dumps(ok))])
        _write_row(results, f"{tag}-mixed-v4-bulk-1-smoke", "v4-bulk.1", 1, True, 0.001)

        s = analyze(results, tag)
        want = {
            "runs": 7,
            "bulk_off": (1, 1),
            "bulk_mixed": (4, 3),
            "triage_mixed": (1, 1),
            "everyday_mixed": (1, 1),
            "sel_bulk": (2, 3),
            "sel_triage": (0, 1),
            "fw_direct": 3, "fw_codemode": 1, "fw_none": 0,
            "mt": (1, 3),
            "calls": 8, "refused": 1, "failed": 2, "stopped": 0, "limit": 1,
            "classes": {"limit": 1, "refused": 1, "syntax": 1},
        }
        bad = []

        def ck(cond, msg):
            if not cond:
                bad.append(msg)

        ck(s["runs"] == want["runs"], f"runs {s['runs']} != {want['runs']}")
        b = s["buckets"]
        ck((b["bulk"]["off"]["runs"], b["bulk"]["off"]["solved"]) == want["bulk_off"], "off bulk counts")
        ck((b["bulk"]["mixed"]["runs"], b["bulk"]["mixed"]["solved"]) == want["bulk_mixed"], "mixed bulk counts")
        ss = s["mixed"]["self_selection"]
        ck((ss["bulk"]["with_codemode"], ss["bulk"]["solved"]) == want["sel_bulk"], "self-selection bulk")
        ck((ss["triage"]["with_codemode"], ss["triage"]["solved"]) == want["sel_triage"], "self-selection triage")
        fw = s["mixed"]["first_write_choice"]
        ck((fw["direct"], fw["codemode"], fw["none"]) == (want["fw_direct"], want["fw_codemode"], want["fw_none"]),
           f"first-write choice {fw}")
        mb = s["mixed"]["multi_target_batch_rate"]
        ck((mb["numerator"], mb["denominator"]) == want["mt"], f"multi-target {mb}")
        ch = s["mixed"]["churn"]
        ck((ch["calls"], ch["refused"], ch["failed"], ch["stopped"], ch["limit"]) ==
           (want["calls"], want["refused"], want["failed"], want["stopped"], want["limit"]), f"churn {ch}")
        ck(s["mixed"]["failure_classes"] == want["classes"], f"failure classes {s['mixed']['failure_classes']}")
        rendered = render(s)
        for frag in ("runs: 7", "failed / calls: 2/8 (25.00%)", "limit-class failures: 1", "failure classes:"):
            ck(frag in rendered, f"render misses {frag!r}")
        si = analyze(results, tag, include_smoke=True)
        ck(si["include_smoke"] is True, "include_smoke flag")
        ck(si["runs"] == 8, f"include-smoke runs {si['runs']} != 8")
        ck(si["buckets"].get("bulk", {}).get("mixed") == {"runs": 5, "solved": 4, "spend": 0.131},
           f"include-smoke bulk mixed {si['buckets'].get('bulk', {}).get('mixed')}")
        ck(si["mixed"]["churn"]["calls"] == 9, f"include-smoke calls {si['mixed']['churn']['calls']} != 9")
        ck(si["mixed"]["churn"]["limit"] == 1, "include-smoke limit count")
        ck("runs: 8" in render(si) and "(smoke included)" in render(si), "include-smoke render")
        if bad:
            for x in bad:
                print("FAIL selftest:", x, file=sys.stderr)
            return 1
        print("ok: analyze_mixed selftest (self-selection, first-write, multi-target, churn, failure classes/limit, smoke default-excluded + --include-smoke)")
        print("PASS")
        return 0


def main():
    ap = argparse.ArgumentParser(description="Mixed-arm campaign analyzer (plan §5.4).")
    ap.add_argument("--results", default=str(pathlib.Path(__file__).resolve().parents[1] / "results"),
                    help="the results directory holding <label>.jsonl rows and <label>/ transcripts")
    ap.add_argument("--tag", default="mixed-r1", help="campaign tag / label prefix (default: mixed-r1)")
    ap.add_argument("--json", action="store_true", help="print the summary as JSON")
    ap.add_argument("--include-smoke", action="store_true",
                    help="include smoke labels/rows (for the §6.2 smoke gate; skipped by default)")
    ap.add_argument("--selftest", action="store_true", help="run the hermetic synthetic selftest")
    a = ap.parse_args()
    if a.selftest:
        return selftest()
    s = analyze(a.results, a.tag, include_smoke=a.include_smoke)
    if a.json:
        print(json.dumps(s, indent=2, sort_keys=True))
    else:
        print(render(s))
    return 0


if __name__ == "__main__":
    sys.exit(main())
