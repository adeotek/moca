package pipeline

// Header returns the report's title line, naming the active currency.
func Header() string {
	return "Report (" + DefaultCurrency + ")"
}
