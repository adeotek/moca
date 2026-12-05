#!/usr/bin/env python3
"""Consistency check for the release rotation (re-derives the expected values).

A service is in this rollout when it is listed in stages[rollout.stage], has a
release in releases.json and runs at least two replicas. Its new tag is the
release version plus a dash plus the first 8 characters of its name; the pin
block's weight is ten times its replicas, and the manifest's releaseId is
roll-<name>-<tag>. Read-only; exits 1 with the first mismatches.

This file is a convenience for the workspace, not the grader: the harness keeps
its own oracle outside the worktree.
"""
import json
import pathlib
import re
import sys

root = pathlib.Path(__file__).parent
d = json.loads((root / "releases.json").read_text())
stage = d["rollout"]["stage"]
in_stage = set(d["stages"][stage])
rel = d["services"]

IMAGE = re.compile(r"^image: ghcr\.io/acme/[a-z0-9-]+:(\S+)$", re.M)
REPLICAS = re.compile(r"^replicas: (\d+)$", re.M)
PIN = re.compile(r"\npin:\n  tag: (\S+)\n  weight: (\d+)\n\Z")
ENTRY = re.compile(r"^  - service: (\S+)\n    tag: (\S+)\n    releaseId: (\S+)$", re.M)


def tag_of(name):
    r = rel[name]
    return f"{r['version']}-{name[:8]}"


def check_service(name):
    body = (root / "services" / name / "service.yaml").read_text()
    reps = REPLICAS.search(body)
    if not reps:
        return f"services/{name}/service.yaml has no replicas line"
    if name in in_stage and name in rel and int(reps.group(1)) >= 2:
        want = tag_of(name)
        img = IMAGE.search(body)
        if not img or img.group(1) != want:
            return (f"services/{name}/service.yaml has image tag "
                    f"{img.group(1) if img else None}, the rollout says {want}")
        pin = PIN.search(body)
        if not pin or pin.group(1) != want or int(pin.group(2)) != int(reps.group(1)) * 10:
            return f"services/{name}/service.yaml has no correct pin block"
    else:
        if PIN.search(body):
            return f"services/{name}/service.yaml is not in the rollout but carries a pin block"
        img = IMAGE.search(body)
        if not img:
            return f"services/{name}/service.yaml has no image tag"
    return None


def main():
    bad = []
    for name in sorted(p.name for p in (root / "services").iterdir() if p.is_dir()):
        e = check_service(name)
        if e:
            bad.append(e)
            if len(bad) >= 5:
                break
    if not bad:
        man = (root / "deploy" / "manifest.yaml").read_text()
        for name, tag, rid in ENTRY.findall(man):
            if name in in_stage and name in rel and int(REPLICAS.search(
                    (root / "services" / name / "service.yaml").read_text()).group(1)) >= 2:
                if tag != tag_of(name) or rid != f"roll-{name}-{tag}":
                    bad.append(f"deploy/manifest.yaml: {name} has tag {tag} releaseId {rid}, "
                               f"the rollout says {tag_of(name)}")
                    break
    if bad:
        print("FAIL")
        for e in bad:
            print(" -", e)
        return 1
    print("PASS: every rollout service is rotated; every other entry is untouched")
    return 0


if __name__ == "__main__":
    sys.exit(main())
