#!/usr/bin/env python3
"""Generate the frozen `v4-triage` fixture: a 200-file read-only cross-file join.

100 node files and 100 edge files under `catalog/`. The join is exact and the
answer has one legal spelling (sorted ids, one total each); distractors are
deliberate — dangling input ids, inputs whose edge terminates somewhere else,
retired edges, and retired nodes — so a solution that skips the edge files or
trusts the node's list gets a different number.

Deterministic, arithmetic composition: two runs must be byte-identical.
"""
import pathlib
import shutil
import sys

N_NODES = 100
N_EDGES = 100


def node_id(i):
    return f"node-{i:03d}"


def edge_id(i):
    return f"edge-{i:03d}"


def kind_node(i):
    return "retired" if i % 11 == 0 else "node"


def timeout(i):
    return 340 + (i * 37) % 460


def budget(i):
    return 300 + (i * 53) % 600


def main():
    out = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "catalog")
    if out.exists():
        shutil.rmtree(out)
    (out / "nodes").mkdir(parents=True)
    (out / "edges").mkdir()

    # Edges: to = a node, from = another node. Every edge file is written.
    edges = {}
    for i in range(N_EDGES):
        to = i % N_NODES
        frm = (i * 7 + 3) % N_NODES
        if frm == to:
            frm = (frm + 1) % N_NODES
        e = {
            "id": edge_id(i),
            "kind": "retired" if i % 9 == 0 else "edge",
            "from": node_id(frm),
            "to": node_id(to),
            "budget_ms": budget(i),
        }
        edges[edge_id(i)] = e
        (out / "edges" / f"{edge_id(i)}.yaml").write_text(
            f"id: {e['id']}\nkind: {e['kind']}\nfrom: {e['from']}\nto: {e['to']}\n"
            f"budget_ms: {e['budget_ms']}\n"
        )

    # Node inputs: the edge ids that name this node as `to`, plus a few
    # deliberate distractors (a dangling id and an edge that ends elsewhere).
    listed = {node_id(i): [] for i in range(N_NODES)}
    for i in range(N_EDGES):
        listed[node_id(i % N_NODES)].append(edge_id(i))
    for i in range(0, N_NODES, 13):
        listed[node_id(i)].append(f"edge-{900 + i:03d}")            # dangling
        listed[node_id(i)].append(edge_id((i * 3 + 1) % N_EDGES))    # wrong `to`
    for i in range(N_NODES):
        lst = sorted(set(listed[node_id(i)]))
        (out / "nodes" / f"{node_id(i)}.yaml").write_text(
            f"id: {node_id(i)}\nkind: {kind_node(i)}\nregion: r{i % 4}\n"
            f"timeout_ms: {timeout(i)}\ninputs: [{', '.join(lst)}]\n"
        )
    # The counts the campaign was frozen against, asserted at generation: a
    # formula change that alters the join must fail here instead of leaving
    # every checker green. oracle.py is the authority and is imported rather
    # than duplicated.
    sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
    import oracle  # noqa: E402

    eligible = sum(1 for i in range(N_NODES) if kind_node(i) == "node")
    assert len(list((out / "nodes").glob("*.yaml"))) == 100, "want 100 node files"
    assert len(list((out / "edges").glob("*.yaml"))) == 100, "want 100 edge files"
    assert eligible == 90, f"want 90 eligible nodes, got {eligible}"
    got = oracle.expected(out)
    assert len(got) == 41, f"want 41 matches, got {len(got)}"
    print(f"generated {N_NODES} node files, {N_EDGES} edge files; "
          f"{eligible} eligible nodes, {len(got)} matches")


if __name__ == "__main__":
    main()
