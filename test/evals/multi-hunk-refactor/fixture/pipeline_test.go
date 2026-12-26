package pipeline

import (
	"sync"
	"testing"
)

// FormatWithOptions must be safe under -race: options are threaded through
// the call, never parked in package-level state. Two option sets running
// concurrently must each see their own currency and precision.
func TestFormatWithOptionsIsConcurrencySafe(t *testing.T) {
	usd := FormatOptions{Precision: 2, Currency: "USD"}
	eur := FormatOptions{Precision: 3, Currency: "EUR"}
	const workers, iters = 8, 200
	var wg sync.WaitGroup
	bad := make(chan string, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				if w%2 == 0 {
					if got := FormatWithOptions(12.3456, usd); got != "USD 12.35" {
						bad <- got
						return
					}
				} else if got := FormatWithOptions(12.3456, eur); got != "EUR 12.346" {
					bad <- got
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(bad)
	if got, ok := <-bad; ok {
		t.Fatalf("FormatWithOptions returned %q under concurrency — options are leaking through package state", got)
	}
}

// FormatDefault is the compatibility wrapper: the package's historical
// defaults (precision 2, currency USD).
func TestFormatDefault(t *testing.T) {
	for _, tc := range []struct {
		in   float64
		want string
	}{
		{12.3456, "USD 12.35"},
		{-0.5, "USD -0.50"},
		{0, "USD 0.00"},
	} {
		if got := FormatDefault(tc.in); got != tc.want {
			t.Fatalf("FormatDefault(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHeaderUsesOptions(t *testing.T) {
	if got := Header(FormatOptions{Precision: 2, Currency: "SEK"}); got != "Report (SEK)" {
		t.Fatalf("Header = %q, want %q", got, "Report (SEK)")
	}
}

// The whole report threads one FormatOptions value: header, rows, totals and
// summary all agree on the caller's currency and precision.
func TestFormatReportWithOptions(t *testing.T) {
	input := "# quarterly\napples, 12.34\nbananas, 0.5\n"
	got, err := FormatReport(input, FormatOptions{Precision: 1, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	want := "Report (EUR)\n" +
		"apples       EUR 12.3\n" +
		"bananas      EUR 0.5\n" +
		"total        EUR 12.8\n" +
		"summary      avg EUR 6.4, min EUR 0.5, max EUR 12.3\n"
	if got != want {
		t.Fatalf("FormatReport = %q, want %q", got, want)
	}
}

// The auxiliary formatters take the caller's FormatOptions too: FormatDelta
// signs a positive difference, RenderCount pads its label with
// LabelWidth(opts), and RenderDetail formats its value, share and delta with
// opts — none of them may read package-level defaults.
func TestOtherFormattersUseOptions(t *testing.T) {
	rows := []Row{{Label: "apples", Value: 12.34}, {Label: "bananas", Value: 0.5}}
	e := FormatOptions{Precision: 2, Currency: "EUR"}
	if got := FormatDelta(1.5, e); got != "+EUR 1.50" {
		t.Fatalf("FormatDelta(1.5) = %q, want %q", got, "+EUR 1.50")
	}
	if got := FormatDelta(-1.5, e); got != "EUR -1.50" {
		t.Fatalf("FormatDelta(-1.5) = %q, want %q", got, "EUR -1.50")
	}
	if got := RenderCount(rows, e); got != "count        2" {
		t.Fatalf("RenderCount = %q, want %q", got, "count        2")
	}
	if got := RenderCount([]Row{{Label: "a", Value: 1}, {Label: "b", Value: 2}, {Label: "", Value: 0}}, e); got != "count        2" {
		t.Fatalf("RenderCount must exclude blank rows: %q", got)
	}
	want := "apples       EUR 12.3  (96.1%, +EUR 5.9)"
	if got := RenderDetail(rows[0], rows, FormatOptions{Precision: 1, Currency: "EUR"}); got != want {
		t.Fatalf("RenderDetail = %q, want %q", got, want)
	}
}
