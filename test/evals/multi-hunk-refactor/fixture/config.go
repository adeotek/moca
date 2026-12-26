// Package pipeline turns comma-separated "label,value" input into a small
// formatted report.
package pipeline

// DefaultPrecision is the number of decimal places the report formatters use.
// It is mutable package state: a caller may adjust it before rendering.
var DefaultPrecision = 2

// DefaultCurrency is the currency prefix the report formatters print. It is
// mutable package state: a caller may adjust it before rendering.
var DefaultCurrency = "USD"
