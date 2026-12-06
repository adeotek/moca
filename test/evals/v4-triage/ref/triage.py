#!/usr/bin/env python3
"""Reference solution, script route: `python3 ref/triage.py <catalog>`.

Deliberately a different implementation from oracle.py: it streams the edge
files into a dict keyed by `to` and then walks the nodes, instead of indexing
every edge by id and applying the rule per input. Two shapes, one answer.
"""
import pathlib
import sys

root = pathlib.Path(sys.argv[1])


def get(body, key):
    for line in body.splitlines():
        if line.startswith(key + ": "):
            return line[len(key) + 2:]
    return ""


per_target = {}
for p in (root / "edges").glob("*.yaml"):
    body = p.read_text()
    if get(body, "kind") != "edge":
        continue
    per_target.setdefault(get(body, "to"), {})[get(body, "id")] = int(get(body, "budget_ms"))

rows = []
for p in (root / "nodes").glob("*.yaml"):
    body = p.read_text()
    if get(body, "kind") != "node":
        continue
    nid = get(body, "id")
    inputs = get(body, "inputs").strip("[]")
    ids = {s.strip() for s in inputs.split(",") if s.strip()}
    total = sum(ms for eid, ms in per_target.get(nid, {}).items() if eid in ids)
    if total > int(get(body, "timeout_ms")):
        rows.append(f"{nid}:{total}")

rows.sort()
print(f"matches={len(rows)}")
print("\n".join(rows))
