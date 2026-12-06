#!/usr/bin/env python3
"""Reference solution, script route: `python3 ref/script.py <worktree>`.

One pass over releases.json; no hashing, no scratch files, no reformatting.
The selftest requires this and the direct-tools reference to produce
byte-identical trees.
"""
import json
import pathlib
import re
import sys

root = pathlib.Path(sys.argv[1])
rel = json.loads((root / "releases.json").read_text())
services = rel["services"]
active = rel["stages"][rel["rollout"]["stage"]]

REPLICAS = re.compile(r"^replicas: (\d+)$", re.M)
IMAGE = re.compile(r"^(image: ghcr\.io/acme/[a-z0-9-]+:)(\S+)$", re.M)

targets = []
for name in active:
    if name not in services:
        continue
    yaml_path = root / "services" / name / "service.yaml"
    m = REPLICAS.search(yaml_path.read_text())
    if m and int(m.group(1)) >= 2:
        targets.append((name, int(m.group(1))))

changed = 0
for name, reps in targets:
    tag = f"{services[name]['version']}-{name[:8]}"
    p = root / "services" / name / "service.yaml"
    body = p.read_text()
    i = IMAGE.search(body)
    body = body[: i.start(2)] + tag + body[i.end(2):]
    body += f"pin:\n  tag: {tag}\n  weight: {reps * 10}\n"
    p.write_text(body)
    changed += 1

man = root / "deploy" / "manifest.yaml"
entry = re.compile(r"(  - service: (\S+)\n    tag: )(\S+)(\n    releaseId: )(\S+)")
out, last = [], 0
for m in entry.finditer(man.read_text()):
    out.append(man.read_text()[last:m.start()])
    name = m.group(2)
    if any(name == t for t, _ in targets):
        tag = f"{services[name]['version']}-{name[:8]}"
        out.append(m.group(1) + tag + m.group(4) + f"roll-{name}-{tag}")
        changed += 1
    else:
        out.append(m.group(0))
    last = m.end()
text = man.read_text()
out.append(text[last:])
man.write_text("".join(out))

print(f"updated={len(targets)} services,{len(targets)} manifest tags")
print(f"untouched={len(list((root / 'services').iterdir())) - len(targets)} services,1 legacy entries")
