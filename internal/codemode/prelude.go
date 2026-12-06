package codemode

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
)

//go:embed prelude.js
var preludeJS string

// maxBatch is how many requests one tools.batchRead call may carry (§3: 1–16).
// It is rendered into the prelude and enforced again by the host.
const maxBatch = 16

// guestAPIJSON is the catalog exactly as the guest sees it: compact JSON with
// sorted keys, so the rendered prelude is byte-stable.
var guestAPIJSON = mustGuestJSON()

func mustGuestJSON() string {
	b, err := json.Marshal(TheABI.Guest)
	if err != nil {
		panic("codemode: guest API: " + err.Error())
	}
	return string(b)
}

// renderPrelude substitutes the catalog and the frame limits. Nothing else is
// runtime state: the guest can neither read nor change the table, and the
// limits are literals rather than values it could compare against.
func renderPrelude() string {
	return strings.NewReplacer(
		"__API__", guestAPIJSON,
		"__REQ_MAX__", strconv.Itoa(TheABI.Limits.RequestBytes),
		"__RES_MAX__", strconv.Itoa(TheABI.Limits.ResponseBytes),
		"__BATCH_MAX__", strconv.Itoa(maxBatch),
	).Replace(preludeJS)
}

// renderedPrelude is the prelude every execution runs: rendered once, since the
// catalog and the limits are build constants. instance() verifies it against
// abi.json before the first guest exists.
var renderedPrelude = renderPrelude()

// PreludeSource exposes the rendered prelude for the tests and the build
// report.
func PreludeSource() string { return renderedPrelude }
