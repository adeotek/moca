#!/usr/bin/env python3
"""The authoritative `v4-triage` oracle: computes the expected answer and
grades a submitted answer file. Lives outside the worktree.

    python3 oracle.py --fixture catalog --answer answer.txt [--worktree DIR]

--worktree additionally requires that DIR is byte-identical to the pristine
fixture (the task is read-only). Exit 0 only when the answer is exactly the
expected one and, when asked, the worktree is untouched.
"""
import argparse
import pathlib
import re
import sys

FIELD = re.compile(r"^(\w+): (.*)$", re.M)
INPUTS = re.compile(r"\[(.*)\]")


def load(fixture: pathlib.Path):
    edges = {}
    for p in sorted((fixture / "edges").glob("*.yaml")):
        f = dict(FIELD.findall(p.read_text()))
        edges[f["id"]] = (f["kind"], f["to"], int(f["budget_ms"]))
    nodes = []
    for p in sorted((fixture / "nodes").glob("*.yaml")):
        body = p.read_text()
        f = dict(FIELD.findall(body))
        m = INPUTS.search(f.get("inputs", "[]"))
        inputs = [s.strip() for s in m.group(1).split(",") if s.strip()] if m else []
        nodes.append((f["id"], f["kind"], int(f["timeout_ms"]), inputs))
    return nodes, edges


def expected(fixture: pathlib.Path):
    nodes, edges = load(fixture)
    lines = []
    for nid, kind, timeout_ms, inputs in nodes:
        if kind != "node":
            continue
        total = 0
        for eid in inputs:
            e = edges.get(eid)
            if e is None or e[0] != "edge" or e[1] != nid:
                continue
            total += e[2]
        if total > timeout_ms:
            lines.append(f"{nid}:{total}")
    return sorted(lines)


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--fixture", required=True)
    ap.add_argument("--answer")
    ap.add_argument("--emit", action="store_true", help="print the expected answer")
    ap.add_argument("--worktree")
    a = ap.parse_args()
    fixture = pathlib.Path(a.fixture)
    want = expected(fixture)
    if a.emit:
        print(f"matches={len(want)}")
        for line in want:
            print(line)
    if a.answer:
        got = [l for l in pathlib.Path(a.answer).read_text().splitlines() if l.strip()]
        if not got or got[0] != f"matches={len(want)}":
            print(f"FAIL first line must be matches={len(want)}")
            return 1
        body = got[1:]
        if body != want:
            extra = sorted(set(body) - set(want))[:3]
            missing = [w for w in want if w not in body][:3]
            print(f"FAIL answer mismatch: {len(body)} lines, expected {len(want)}"
                  f"; extra {extra}; missing {missing}")
            return 1
        print(f"PASS answer matches the join ({len(want)} nodes)")
    if a.worktree:
        wt = pathlib.Path(a.worktree)
        diffs = []
        for p in sorted(fixture.rglob("*")):
            if not p.is_file():
                continue
            q = wt / p.relative_to(fixture)
            if not q.is_file() or q.read_bytes() != p.read_bytes():
                diffs.append(str(p.relative_to(fixture)))
        for q in sorted(wt.rglob("*")):
            if q.is_file() and not (fixture / q.relative_to(wt)).is_file():
                diffs.append("extra: " + str(q.relative_to(wt)))
        if diffs:
            print(f"FAIL worktree changed: {diffs[:5]}")
            return 1
        print("PASS worktree untouched")
    return 0


if __name__ == "__main__":
    sys.exit(main())
