// Package pipeline turns comma-separated "label,value" input into a small
// formatted report.
package pipeline

// FormatOptions is the explicit formatting configuration a report renders
// with: the number of decimal places and the currency prefix. Passing it
// through every call replaces the package-level DefaultPrecision and
// DefaultCurrency defaults.
type FormatOptions struct {
	Precision int
	Currency  string
}
