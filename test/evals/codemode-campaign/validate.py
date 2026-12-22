#!/usr/bin/env python3
"""Validate a campaign manifest against its frozen plan numbers.

  python3 test/evals/codemode-campaign/validate.py                 # manifest.json (v4)
  python3 test/evals/codemode-campaign/validate.py \\
      --manifest test/evals/codemode-campaign/manifest-mixed-r2.json
  python3 test/evals/codemode-campaign/validate.py --selftest

The legacy manifest is checked for 70/arm/scenario, 280 sessions, a $30
ceiling, the A/B/C bands, the five failure classes and the four vetoes. The
mixed-r2 manifest (Phase 2) is checked for its predeclared Tier-1 shape —
98/98/50 per arm = 492 sessions, $10 ceiling / $5 expected, one look, no
top-ups, 88/98 quality floors, the five exact gate clauses, Option I transport,
smoke exclusion — and its non-gating Tier-2 block (130 sessions; frontier
configs exist and match the tier model once a model is named). Every
referenced config, fixture, prompt, check and oracle must exist on disk. It
never approves spend and never runs a model.
"""
import argparse
import copy
import json
import pathlib
import re
import sys

REPO = pathlib.Path(__file__).resolve().parents[3]
DEFAULT_MANIFEST = REPO / "test/evals/codemode-campaign/manifest.json"
R2_MANIFEST = REPO / "test/evals/codemode-campaign/manifest-mixed-r2.json"

R2_MODEL = "opencode-go/deepseek-v4.1-flash"
R2_SCENARIOS = ("v4-bulk", "v4-triage", "bugfix", "feature", "reuse", "refactor", "vague")
R2_EVERYDAY = ("bugfix", "feature", "reuse", "refactor", "vague")
R2_CLAUSES = [
    {
        "id": "bulk-saving-preserved",
        "scenario": "v4-bulk",
        "rule": "TokensPerSolved Hi < 0.85 (Band A, pinned; need n <= 98) and off >= 88/98 and mixed >= 88/98 solves",
    },
    {
        "id": "triage-penalty-eliminated",
        "scenario": "v4-triage",
        "rule": "TokensPerSolved Point <= 1.05, off >= 88/98 and mixed >= 88/98 solves, and >= 70% of solved mixed triage runs use direct tools only (zero codemode calls)",
    },
    {
        "id": "everyday-corpus-parity",
        "scope": "everyday aggregate (bugfix, feature, reuse, refactor, vague; 50 sessions per arm)",
        "rule": "TokensPerSolved Hi <= 1.05 and mixed passes >= off passes - 1",
    },
    {
        "id": "mechanism-genuinely-used",
        "scenario": "v4-bulk",
        "rule": ">= 50% of solved mixed bulk runs use codemode and >= 1 solved run records a confirmed multi-target commit + verification",
    },
    {
        "id": "zero-vetoes",
        "rule": "zero authority, integrity, private-data projection, key-leak or off-identity regressions; 0 leak-scan hits, no quarantines; off transcripts declare the 8-tool off surface and make no codemode call, mixed transcripts carry mixed-stage-surface/1",
    },
]
R2_FAILURE_TAXONOMY = ["task/content", "policy/consent", "runtime/cap", "crash/unknown-effect", "measurement/infrastructure"]


def _want(bad, cond, msg):
    if not cond:
        bad.append(msg)


def _strip_jsonc(text):
    return re.sub(r"^\s*//.*$", "", text, flags=re.M)


def _load_jsonc(path):
    return json.loads(_strip_jsonc(pathlib.Path(path).read_text()))


def _is_number(v):
    return isinstance(v, (int, float)) and not isinstance(v, bool)


def validate_legacy(m, repo):
    """The frozen v4 manifest.json shape (unchanged)."""
    bad = []

    def want(cond, msg):
        _want(bad, cond, msg)

    # The manifest is shape-only until the instrument exists, then one transition
    # to approved-for-spend is allowed — and only with the approval recorded
    # (who/when and the measured basis), because an unapproved flip is exactly the
    # spend this campaign is not allowed to make silently.
    want(m.get("status") in ("unapproved-for-spend", "approved-for-spend"),
         "status must be unapproved-for-spend or approved-for-spend")
    if m.get("status") == "approved-for-spend":
        note = m.get("note") or ""
        want("Approved " in note, "approved-for-spend must record the approval in note")
        want("$" in note, "approved-for-spend must record the measured cost basis in note")
    d = m["design"]
    want(d["sessionsPerArmPerScenario"] == 70, "sessionsPerArmPerScenario must be 70")
    arms = d["arms"]
    scenarios = d["scenarios"]
    want(len(arms) == 2, "exactly two arms")
    want(len(scenarios) == 2, "exactly two scenarios")
    want(d["plannedSessions"] == 70 * 2 * 2, "plannedSessions must equal 70 x arms x scenarios")
    want(d["ceilingUSD"] == 30, "ceiling must be $30")
    want(d["expectedUSD"] < d["ceilingUSD"], "expected spend must sit under the ceiling")
    want(d["oneLook"] is True and d["topUps"] is False, "one look, no top-ups")
    want(d["qualityFloor"]["minSolvesPerArm"] == 63, "quality floor must be 63/70")
    want({a["codemode"] for a in arms} == {"off", "on"}, "one off and one on arm")

    dec = m["decision"]
    want(dec["metric"] == "TokensPerSolved", "metric must be TokensPerSolved")
    want(dec["compare"]["iters"] == 2000 and dec["compare"]["seed"] == 1, "compare iters/seed frozen")
    bands = {b["id"]: b["rule"] for b in dec["compare"]["bands"]}
    want(bands.get("A") == "Hi < 0.85", "band A rule")
    want(bands.get("B") == "0.85 <= Hi < 1.00", "band B rule")
    want("C" in bands, "band C present")
    want(len(m["failureTaxonomy"]) == 5, "five failure classes")
    want(len(dec["vetoes"]) == 4, "four veto classes")

    for a in arms:
        want((repo / a["config"]).is_file(), f"arm {a['id']}: missing config at {a['config']}")
    for s in scenarios:
        for key in ("prompt", "fixture", "oracle"):
            want((repo / s[key]).exists(), f"{s['id']}: missing {key} at {s[key]}")
        want((repo / s["dir"]).is_dir(), f"{s['id']}: missing dir")
    want({s["id"] for s in scenarios} == {"v4-bulk", "v4-triage"}, "scenario ids")
    return bad


def validate_r2(m, repo):
    """The mixed-r2 Phase 2 manifest shape (predeclared gate + Tier-2 block)."""
    bad = []

    def want(cond, msg):
        _want(bad, cond, msg)

    status = m.get("status")
    want(status in ("unapproved-for-spend", "approved-for-spend"),
         "status must be unapproved-for-spend or approved-for-spend")
    note = m.get("note") or ""
    want(isinstance(note, str) and bool(note.strip()), "note must explain the manifest state")
    if status == "approved-for-spend":
        want("Approved " in note, "approved-for-spend must record the approval in note")
        want("$" in note, "approved-for-spend must record the measured cost basis in note")
    want(m.get("model") == R2_MODEL, f"model must be {R2_MODEL}")

    transport = m.get("transport") or {}
    want(transport.get("chosen") == "I", "transport.chosen must be I (ACP allow-once)")
    want((m.get("instrumentation") or {}).get("tag") == "mixed-r2", "instrumentation.tag must be mixed-r2")

    d = m.get("design") or {}
    arms = d.get("arms") or []
    want([a.get("id") for a in arms] == ["off", "mixed"], "arms must be off then mixed")
    want([a.get("codemode") for a in arms] == ["off", "mixed"], "arm codemode modes must be off then mixed")
    for a in arms:
        arm_id = a.get("id")
        want(a.get("config") == f"test/evals/config.codemode-{arm_id}.jsonc",
             f"arm {arm_id}: config path must stay test/evals/config.codemode-{arm_id}.jsonc")
        cfg = repo / (a.get("config") or "")
        want(cfg.is_file(), f"arm {arm_id}: missing config at {a.get('config')}")
        if cfg.is_file():
            try:
                parsed = _load_jsonc(cfg)
            except Exception as exc:
                want(False, f"arm {arm_id}: config does not parse: {exc}")
            else:
                want(parsed.get("model") == R2_MODEL,
                     f"arm {arm_id}: config model {parsed.get('model')!r} != {R2_MODEL!r}")
                want((parsed.get("codemode") or {}).get("mode") == a.get("codemode"),
                     f"arm {arm_id}: config codemode.mode must be {a.get('codemode')!r}")

    scenarios = d.get("scenarios") or []
    ids = [s.get("id") for s in scenarios]
    want(len(scenarios) == 7 and set(ids) == set(R2_SCENARIOS) and len(set(ids)) == 7,
         f"scenario ids must be exactly {R2_SCENARIOS}")
    by_id = {s.get("id"): s for s in scenarios}
    for sid, bucket, n in (("v4-bulk", "bulk", 98), ("v4-triage", "triage", 98)):
        s = by_id.get(sid) or {}
        want(s.get("bucket") == bucket, f"{sid}: bucket must be {bucket}")
        want(s.get("sessionsPerArm") == n, f"{sid}: sessionsPerArm must be {n}")
    for sid in R2_EVERYDAY:
        s = by_id.get(sid) or {}
        want(s.get("bucket") == "everyday", f"{sid}: bucket must be everyday")
        want(s.get("sessionsPerArm") == 10, f"{sid}: sessionsPerArm must be 10")

    total_per_arm = sum(int(s.get("sessionsPerArm") or 0) for s in scenarios)
    want(d.get("sessionsPerArm") == 246 and total_per_arm == 246,
         f"sessionsPerArm must be 246 (scenarios sum to {total_per_arm})")
    want(d.get("plannedSessions") == 492 == 2 * total_per_arm,
         "plannedSessions must be 492 (2 arms x 246)")

    q = d.get("qualityFloor") or {}
    for sid in ("v4-bulk", "v4-triage"):
        want((q.get(sid) or {}).get("minSolvesPerArm") == 88 and (q.get(sid) or {}).get("of") == 98,
             f"{sid}: quality floor must be 88/98 per arm")
    want("everyday" in q and q["everyday"].get("rule") == "aggregate mixed passes >= off passes - 1",
         "everyday quality floor rule")
    want(d.get("ceilingUSD") == 10, "ceiling must be $10")
    want(d.get("expectedUSD") == 5.0 and d.get("expectedUSD") < d.get("ceilingUSD"),
         "expectedUSD must be 5.0 under the $10 ceiling")
    want(d.get("oneLook") is True, "oneLook must be true")
    want(d.get("topUps") is False, "topUps must be false")
    want(d.get("smokeSpendExcludedFromCeiling") is True,
         "smokeSpendExcludedFromCeiling must be true (smoke stays outside the funded ceiling)")

    dec = m.get("decision") or {}
    want(dec.get("metric") == "TokensPerSolved", "metric must be TokensPerSolved")
    compare = dec.get("compare") or {}
    want(compare.get("iters") == 2000 and compare.get("seed") == 1, "compare iters/seed frozen (2000/1)")
    want(compare.get("boundarySemantics") == "exact unrounded values; rounding may never promote a clause",
         "compare boundarySemantics frozen")
    want(dec.get("clauses") == R2_CLAUSES, "the five decision clauses/thresholds must match the plan exactly")
    want(m.get("failureTaxonomy") == R2_FAILURE_TAXONOMY, "failureTaxonomy must keep the five plan classes")

    want(isinstance((m.get("instrumentation") or {}).get("smoke"), dict),
         "instrumentation.smoke block must declare the pending smoke gate")

    for s in scenarios:
        sid = s.get("id")
        for key in ("dir", "prompt", "fixture", "check"):
            p = s.get(key)
            want(isinstance(p, str) and p != "" and (repo / p).exists(),
                 f"{sid}: missing {key} at {p!r}")
        if "oracle" in s:
            want((repo / str(s["oracle"])).exists(), f"{sid}: missing oracle at {s['oracle']}")
        if sid in ("v4-bulk", "v4-triage"):
            want("oracle" in s, f"{sid}: oracle path is required")

    t = m.get("tier2Pilot")
    want(isinstance(t, dict), "tier2Pilot block is required")
    if isinstance(t, dict):
        want(t.get("nonGating") is True, "tier2Pilot must be non-gating (nonGating: true)")
        want(t.get("tag") == "mixed-r2-tier2", "tier2Pilot.tag must be mixed-r2-tier2")
        t_status = t.get("status")
        want(t_status in ("pending-operator-model-choice", "approved-for-spend"),
             "tier2Pilot.status must be pending-operator-model-choice or approved-for-spend")
        t_arms = t.get("arms") or []
        want([a.get("id") for a in t_arms] == ["off", "mixed"], "tier2Pilot arms must be off then mixed")
        want([a.get("codemode") for a in t_arms] == ["off", "mixed"],
             "tier2Pilot arm codemode modes must be off then mixed")
        want([a.get("config") for a in t_arms] == [
            "test/evals/config.codemode-off-frontier.jsonc",
            "test/evals/config.codemode-mixed-frontier.jsonc",
        ], "tier2Pilot arm config paths must be the two frontier configs")
        want(t.get("sessionsPerArm") == {"v4-bulk": 20, "v4-triage": 20, "everydayPerScenario": 5},
             "tier2Pilot.sessionsPerArm must be v4-bulk 20, v4-triage 20, everydayPerScenario 5")
        want(t.get("plannedSessions") == 130 == 2 * (20 + 20 + 5 * len(R2_EVERYDAY)),
             "tier2Pilot.plannedSessions must be 130 (65/arm x 2 arms)")
        if t_status == "pending-operator-model-choice":
            want(t.get("model") is None, "tier2Pilot.model must stay null until the operator names one")
            want(t.get("expectedUSD") is None and t.get("ceilingUSD") is None,
                 "tier2Pilot expectedUSD/ceilingUSD must stay null while pending")
        elif t_status == "approved-for-spend":
            want(isinstance(t.get("model"), str) and bool(t["model"].strip()),
                 "approved tier2Pilot must name its frontier model")
            want(_is_number(t.get("expectedUSD")) and t["expectedUSD"] > 0,
                 "approved tier2Pilot must record numeric expectedUSD > 0")
            want(_is_number(t.get("ceilingUSD")) and t["ceilingUSD"] > t.get("expectedUSD", 0),
                 "approved tier2Pilot must record numeric ceilingUSD > expectedUSD")
            t_note = t.get("note") or ""
            want("Approved " in t_note, "approved tier2Pilot must record the approval in note")
            want("$" in t_note, "approved tier2Pilot must record the cost basis in note")
            for a in t_arms:
                arm_id = a.get("id")
                cfg = repo / (a.get("config") or "")
                want(cfg.is_file(), f"tier2 arm {arm_id}: missing frontier config at {a.get('config')}")
                if not cfg.is_file():
                    continue
                try:
                    parsed = _load_jsonc(cfg)
                except Exception as exc:
                    want(False, f"tier2 arm {arm_id}: config does not parse: {exc}")
                    continue
                want(parsed.get("model") == t.get("model"),
                     f"tier2 arm {arm_id}: config model {parsed.get('model')!r} != tier2 model {t.get('model')!r}")
                want((parsed.get("codemode") or {}).get("mode") == a.get("codemode"),
                     f"tier2 arm {arm_id}: config codemode.mode must be {a.get('codemode')!r}")
                base = repo / f"test/evals/config.codemode-{arm_id}.jsonc"
                if base.is_file():
                    try:
                        base_parsed = _load_jsonc(base)
                    except Exception:
                        base_parsed = None
                    if base_parsed is not None:
                        want({k: v for k, v in parsed.items() if k != "model"} ==
                             {k: v for k, v in base_parsed.items() if k != "model"},
                             f"tier2 arm {arm_id}: frontier config must equal the Tier-1 arm config except the model")
    return bad


def validate(m, repo=REPO):
    if "sessionsPerArmPerScenario" in (m.get("design") or {}):
        return validate_legacy(m, repo), "legacy"
    return validate_r2(m, repo), "mixed-r2"


def selftest():
    bad = []
    legacy = json.loads(DEFAULT_MANIFEST.read_text())
    errs, _ = validate(legacy, REPO)
    if errs:
        bad.append("checked-in manifest.json rejected: " + "; ".join(errs))
    try:
        r2 = json.loads(R2_MANIFEST.read_text())
    except Exception as exc:
        print(f"FAIL selftest: cannot load {R2_MANIFEST}: {exc}")
        return 1
    errs = validate_r2(r2, REPO)
    if errs:
        bad.append("checked-in manifest-mixed-r2.json rejected: " + "; ".join(errs))

    def set_clause_rule(x, rule):
        x["decision"]["clauses"][0]["rule"] = rule

    mutations = [
        ("changed threshold",
         lambda x: set_clause_rule(x, x["decision"]["clauses"][0]["rule"].replace("< 0.85", "< 0.90"))),
        ("changed expectedUSD", lambda x: x["design"].__setitem__("expectedUSD", 4.0)),
        ("changed ceilingUSD", lambda x: x["design"].__setitem__("ceilingUSD", 12)),
        ("changed plannedSessions", lambda x: x["design"].__setitem__("plannedSessions", 490)),
        ("changed quality floor",
         lambda x: x["design"]["qualityFloor"]["v4-bulk"].__setitem__("minSolvesPerArm", 80)),
        ("tier2 non-gating false", lambda x: x["tier2Pilot"].__setitem__("nonGating", False)),
        ("tier2 approved without model",
         lambda x: x["tier2Pilot"].__setitem__("status", "approved-for-spend")),
        ("tier2 pending with a model", lambda x: x["tier2Pilot"].__setitem__("model", "some/model")),
        ("approved status without an approval note",
         lambda x: (x.__setitem__("status", "approved-for-spend"), x.__setitem__("note", "pending"))),
    ]
    for name, mutate in mutations:
        cand = copy.deepcopy(r2)
        try:
            mutate(cand)
        except Exception as exc:
            bad.append(f"selftest mutation {name!r} could not be applied: {exc}")
            continue
        if not validate_r2(cand, REPO):
            bad.append(f"validator accepted a manifest with {name}")
    if bad:
        print("FAIL selftest")
        for b in bad:
            print(" -", b)
        return 1
    print("ok: validate.py selftest (legacy + mixed-r2 pass; changed threshold/ceiling/floor/tier2 rejected)")
    print("PASS")
    return 0


def main():
    ap = argparse.ArgumentParser(description="Validate a codemode campaign manifest's frozen shape.")
    ap.add_argument("--manifest", default=str(DEFAULT_MANIFEST),
                    help="manifest path to validate (default: test/evals/codemode-campaign/manifest.json)")
    ap.add_argument("--selftest", action="store_true", help="run the hermetic validator selftest")
    args = ap.parse_args()
    if args.selftest:
        return selftest()
    path = pathlib.Path(args.manifest)
    try:
        m = json.loads(path.read_text())
    except Exception as exc:
        print(f"FAIL manifest: cannot read {path}: {exc}")
        return 1
    errs, kind = validate(m, REPO)
    if errs:
        print(f"FAIL manifest ({kind})")
        for e in errs:
            print(" -", e)
        return 1
    print(f"PASS campaign manifest shape ({kind}: {m.get('status')})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
