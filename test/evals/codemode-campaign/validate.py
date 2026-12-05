#!/usr/bin/env python3
"""Validate the campaign manifest against the frozen plan numbers.

Shape only: it proves the manifest still says 70/arm/scenario, 280 sessions, a
$30 ceiling, the A/B/C bands with exact-boundary semantics, the five failure
classes, and that every referenced fixture/oracle/prompt exists on disk. It
does not approve spend and does not run anything.
"""
import json
import pathlib
import sys

REPO = pathlib.Path(__file__).resolve().parents[3]
MANIFEST = REPO / "test/evals/codemode-campaign/manifest.json"


def main() -> int:
    m = json.loads(MANIFEST.read_text())
    bad = []

    def want(cond, msg):
        if not cond:
            bad.append(msg)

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
        want((REPO / a["config"]).is_file(), f"arm {a['id']}: missing config at {a['config']}")
    for s in scenarios:
        for key in ("prompt", "fixture", "oracle"):
            want((REPO / s[key]).exists(), f"{s['id']}: missing {key} at {s[key]}")
        want((REPO / s["dir"]).is_dir(), f"{s['id']}: missing dir")
    want({s["id"] for s in scenarios} == {"v4-bulk", "v4-triage"}, "scenario ids")

    if bad:
        print("FAIL manifest")
        for b in bad:
            print(" -", b)
        return 1
    print(f"PASS campaign manifest shape ({m.get('status')})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
