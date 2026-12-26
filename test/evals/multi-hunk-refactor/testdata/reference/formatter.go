package pipeline

// Header returns the report's title line, naming the active currency.
func Header(opts FormatOptions) string {
	return "Report (" + opts.Currency + ")"
}
