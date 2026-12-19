package ledger

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "expenses.csv")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	path := writeTemp(t, "# comment\n\n2026-01-03,food,12.50\n2026-01-04, transport , 3.20\n")
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d transactions, want 2", len(got))
	}
	if got[0].Category != "food" || got[0].Amount != 12.5 ||
		got[1].Category != "transport" || got[1].Amount != 3.2 {
		t.Fatalf("unexpected transactions: %+v", got)
	}
}

func TestLoadRejectsBadAmount(t *testing.T) {
	path := writeTemp(t, "2026-01-03,food,abc\n")
	if _, err := Load(path); err == nil {
		t.Fatal("want an error for an invalid amount")
	}
}

func TestLoadRejectsBadDate(t *testing.T) {
	path := writeTemp(t, "03/01/2026,food,1.00\n")
	if _, err := Load(path); err == nil {
		t.Fatal("want an error for an invalid date")
	}
}

func TestFilterCategory(t *testing.T) {
	all := []Transaction{
		{Date: "2026-01-01", Category: "food", Amount: 1},
		{Date: "2026-01-02", Category: "transport", Amount: 2},
	}
	if got := FilterCategory(all, ""); len(got) != 2 {
		t.Fatalf("empty filter kept %d transactions, want 2", len(got))
	}
	got := FilterCategory(all, "food")
	if len(got) != 1 || got[0].Category != "food" {
		t.Fatalf("filtered = %+v", got)
	}
}
