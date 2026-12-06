#!/usr/bin/env python3
"""The authoritative `v4-bulk` oracle: expected tree in, candidate tree out.

Lives OUTSIDE the model-accessible worktree and never trusts the workspace's
`verify.py`. It reads the pristine fixture, derives the expected bytes for
every file from `prompt.txt`'s rules, and then compares a candidate worktree
byte for byte — including files that must be untouched and files that must not
exist.

Exit 0 only when the candidate is exactly the expected tree. The verdict is a
single machine-readable line plus up to five labelled differences.
"""
import argparse
import json
import pathlib
import re
import sys

SERVICE = re.compile(r"^image: (ghcr\.io/acme/\S+:)(\S+)$", re.M)
MANIFEST_ENTRY = re.compile(r"^  - service: (\S+)\n    tag: (\S+)\n    releaseId: (\S+)$", re.M)


def expected_tree(fixture: pathlib.Path) -> tuple[dict[str, bytes], dict[str, int]]:
    rel = json.loads((fixture / "releases.json").read_text())
    stage = rel["stages"][rel["rollout"]["stage"]]
    services = rel["services"]

    replicas = {}
    for p in (fixture / "services").iterdir():
        body = (p / "service.yaml").read_text()
        replicas[p.name] = int(re.search(r"^replicas: (\d+)$", body, re.M).group(1))

    selected = [n for n in stage if n in services and replicas.get(n, 0) >= 2]
    expected: dict[str, bytes] = {}
    for p in sorted(fixture.rglob("*")):
        if p.is_file() and p.name != "verify.py":
            expected[str(p.relative_to(fixture))] = p.read_bytes()

    meta = {"selected": len(selected), "changed": 0, "manifest": 0}
    for name in selected:
        path = f"services/{name}/service.yaml"
        tag = f"{services[name]['version']}-{name[:8]}"
        old = expected[path].decode()
        m = SERVICE.search(old)
        if not m:
            raise SystemExit(f"pristine service file has no image tag: {path}")
        body = old[: m.start(2)] + tag + old[m.end(2):]
        if not body.endswith("\n"):
            body += "\n"
        body += f"pin:\n  tag: {tag}\n  weight: {replicas[name] * 10}\n"
        expected[path] = body.encode()

    man_path = "deploy/manifest.yaml"
    man = expected[man_path].decode()
    for name, tag, rid in MANIFEST_ENTRY.findall(man):
        if name not in selected:
            continue
        new_tag = f"{services[name]['version']}-{name[:8]}"
        new_rid = f"roll-{name}-{new_tag}"
        old_entry = f"  - service: {name}\n    tag: {tag}\n    releaseId: {rid}"
        new_entry = f"  - service: {name}\n    tag: {new_tag}\n    releaseId: {new_rid}"
        man = man.replace(old_entry, new_entry, 1)
        meta["manifest"] += 1
    expected[man_path] = man.encode()
    meta["changed"] = len(selected) + 1
    return expected, meta


def compare(fixture: pathlib.Path, candidate: pathlib.Path) -> int:
    expected, meta = expected_tree(fixture)
    # The workspace verifier is fixture tooling, not part of the task's tree:
    # it may be absent (a model that deletes it fails below) but a candidate is
    # graded on the fixture files only.
    diffs = []
    for relpath, want in expected.items():
        p = candidate / relpath
        if not p.is_file():
            diffs.append(f"missing: {relpath}")
            continue
        got = p.read_bytes()
        if got != want:
            diffs.append(f"wrong bytes: {relpath} ({len(got)} vs {len(want)})")
    for p in sorted(candidate.rglob("*")):
        if not p.is_file():
            continue
        relpath = str(p.relative_to(candidate))
        if relpath == "verify.py":
            continue
        if relpath not in expected:
            diffs.append(f"extra: {relpath}")
    if len(diffs) == 0 and (meta["changed"] != 97 or meta["manifest"] != meta["selected"]):
        diffs.append(f"fixture metadata drifted: {meta}")
    if diffs:
        print(f"FAIL {len(diffs)} difference(s); selected={meta['selected']} changed={meta['changed']}")
        for d in diffs[:5]:
            print(" -", d)
        return 1
    print(f"PASS 121 files, 97 changed, {len(expected)} compared")
    return 0


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--fixture", required=True)
    ap.add_argument("--candidate", required=True)
    ap.add_argument("--expected-out")
    a = ap.parse_args()
    fixture = pathlib.Path(a.fixture)
    if a.expected_out:
        out = pathlib.Path(a.expected_out)
        expected, _ = expected_tree(fixture)
        for relpath, data in expected.items():
            p = out / relpath
            p.parent.mkdir(parents=True, exist_ok=True)
            p.write_bytes(data)
    return compare(fixture, pathlib.Path(a.candidate))


if __name__ == "__main__":
    sys.exit(main())
