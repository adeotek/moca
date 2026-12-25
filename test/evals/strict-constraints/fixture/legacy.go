package bounds

// Deprecated: kept only so downstream callers keep compiling.
// DO NOT EDIT: frozen compatibility shim.
func ClampLegacy(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
