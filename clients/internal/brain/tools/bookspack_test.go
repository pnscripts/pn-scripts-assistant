package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/books"
)

// The pack is the period as the Invoices screen works it out, in a file
// that reads back: every invoice of the period on its sheet, none of
// another month, the same totals, and the words of the reader's language.
func TestThePackForTheAccountantIsThePeriodAsAWorkbook(t *testing.T) {
	k := keeperFor(t, "")

	for _, inv := range []books.Invoice{
		{Kind: "sale", Number: "0000000001", Date: "2026-09-02", Party: "Алфа ООД", PartyVAT: "BG123456789", Net: "1000", Rate: "20"},
		{Kind: "sale", Number: "0000000002", Date: "2026-09-20", Party: "Beta GmbH", Net: "300", Reverse: true},
		{Kind: "purchase", Number: "77", Date: "2026-09-04", Party: "Гама", Net: "100", Rate: "20"},
		{Kind: "sale", Number: "0000000003", Date: "2026-10-01", Party: "Next month", Net: "50", Rate: "20"},
	} {
		if _, err := k.Record(inv, true); err != nil {
			t.Fatal(err)
		}
	}

	sum, err := k.Summary("2026-09")
	if err != nil {
		t.Fatal(err)
	}

	for lang, words := range map[string][]string{
		"en": {"VAT to pay", "Sales at 20 %", "Reverse charge (no VAT charged)", "It is not a VAT return"},
		"bg": {"ДДС за внасяне", "Продажби при 20 %", "Обратно начисляване (без начислен ДДС)", "Не е справка-декларация"},
	} {
		name, body, err := k.AccountantPack("2026-09", lang)
		if err != nil {
			t.Fatal(err)
		}

		if !strings.HasSuffix(name, ".xlsx") || !strings.Contains(name, "2026-09-01") || !strings.Contains(name, "2026-09-30") {
			t.Errorf("%s: kept as %q", lang, name)
		}

		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}

		sheets, err := ReadTables(context.Background(), path)
		if err != nil || len(sheets) != 3 {
			t.Fatalf("%s: read back as %d sheets: %v", lang, len(sheets), err)
		}

		flat := func(i int) string {
			var b strings.Builder

			b.WriteString(strings.Join(sheets[i].Header, "|") + "\n")

			for _, row := range sheets[i].Rows {
				b.WriteString(strings.Join(row, "|") + "\n")
			}

			return b.String()
		}

		vat, sales, purchases := flat(0), flat(1), flat(2)

		for _, word := range words {
			if !strings.Contains(vat, word) {
				t.Errorf("%s: the VAT sheet does not say %q:\n%s", lang, word, vat)
			}
		}

		// The totals are the summary's own, to the cent.
		if sum.Output != "200.00" || sum.Input != "20.00" || sum.Result != "180.00" {
			t.Fatalf("the summary itself: %+v", sum.Period)
		}

		for _, total := range []string{"|200.00", "|20.00", "|180.00", "2026-09-01", "2026-09-30"} {
			if !strings.Contains(vat, total) {
				t.Errorf("%s: the VAT sheet lacks %q:\n%s", lang, total, vat)
			}
		}

		if !strings.Contains(sales, "0000000001|2026-09-02|Алфа ООД|BG123456789|1000.00|20|200.00|1200.00") ||
			!strings.Contains(sales, "0000000002|2026-09-20|Beta GmbH") || strings.Contains(sales, "Next month") ||
			strings.Contains(sales, "Гама") {
			t.Errorf("%s: the sales sheet:\n%s", lang, sales)
		}

		if !strings.Contains(purchases, "77|2026-09-04|Гама||100.00|20|20.00|120.00") || strings.Contains(purchases, "Алфа") {
			t.Errorf("%s: the purchases sheet:\n%s", lang, purchases)
		}
	}

	if _, _, err := k.AccountantPack("September", "en"); err == nil {
		t.Error("a period that is not one made a pack")
	}
}
