package tools

import (
	"fmt"
	"strings"

	"pn-scripts-assistant/internal/brain/books"
)

/*
 * The pack for the accountant (Pro): one period's sales, purchases and VAT
 * as a workbook an accountant opens in any office program. It is what the
 * Invoices screen already shows, put in a file: nothing is worked out here
 * that the free summary does not work out, and nothing is rounded again.
 *
 * It is a working list, not a tax form: it is not the sales and purchase
 * ledger in the format a revenue agency takes, and it says so on its first
 * sheet.
 */

// packWords are the words of the pack, English then Bulgarian.
var packWords = map[string][2]string{
	"summary":   {"VAT", "ДДС"},
	"sales":     {"Sales", "Продажби"},
	"purchases": {"Purchases", "Покупки"},
	"period":    {"Period", "Период"},
	"from":      {"From", "От"},
	"to":        {"To", "До"},
	"line":      {"Line", "Ред"},
	"count":     {"Invoices", "Фактури"},
	"net":       {"Net", "Данъчна основа"},
	"vat":       {"VAT", "ДДС"},
	"gross":     {"Total", "Общо"},
	"salesAt":   {"Sales at %s %%", "Продажби при %s %%"},
	"buysAt":    {"Purchases at %s %%", "Покупки при %s %%"},
	"reverse":   {"Reverse charge (no VAT charged)", "Обратно начисляване (без начислен ДДС)"},
	"output":    {"VAT charged on sales", "Начислен ДДС по продажби"},
	"input":     {"VAT on purchases", "ДДС по покупки"},
	"toPay":     {"VAT to pay", "ДДС за внасяне"},
	"toDeduct":  {"VAT to deduct", "ДДС за приспадане"},
	"due":       {"Due", "Срок"},
	"currency":  {"Currency", "Валута"},
	"number":    {"Number", "Номер"},
	"date":      {"Date", "Дата"},
	"party":     {"Customer or supplier", "Клиент или доставчик"},
	"partyVAT":  {"VAT number", "ДДС номер"},
	"rate":      {"Rate %", "Ставка %"},
	"isReverse": {"Reverse charge", "Обратно начисляване"},
	"yes":       {"yes", "да"},
	"note":      {"Note", "Бележка"},
	"what":      {"Findings to look at on the Invoices screen", "Забележки за преглед в екрана „Фактури“"},
	"notAForm": {
		"A working list from the register of PN Scripts Assistant. It is not a VAT return or a ledger in the format of a revenue agency.",
		"Работен списък от регистъра на PN Scripts Assistant. Не е справка-декларация и не е дневник във формата на приходната агенция.",
	},
}

func packWord(key, lang string) string {
	w := packWords[key]
	if lang == "bg" {
		return w[1]
	}

	return w[0]
}

// AccountantPack is one period as a workbook, and the name it is kept under.
func (b Bookkeeping) AccountantPack(period, lang string) (string, []byte, error) {
	if lang != "bg" {
		lang = "en"
	}

	sum, err := b.Summary(period)
	if err != nil {
		return "", nil, err
	}

	list, err := b.Register(sum.From, sum.To)
	if err != nil {
		return "", nil, err
	}

	w := func(key string) string { return packWord(key, lang) }

	vat := [][]string{
		{w("notAForm")},
		{},
		{w("period"), strings.ToUpper(strings.TrimSpace(period))},
		{w("from"), sum.From},
		{w("to"), sum.To},
		{w("currency"), sum.Pack.Currency},
		{},
		{w("line"), w("count"), w("net"), w("vat")},
	}

	for _, l := range sum.Sales {
		vat = append(vat, []string{fmt.Sprintf(w("salesAt"), l.Rate), fmt.Sprint(l.N), l.Net, l.VAT})
	}

	if sum.Reverse.N > 0 {
		vat = append(vat, []string{w("reverse"), fmt.Sprint(sum.Reverse.N), sum.Reverse.Net, ""})
	}

	for _, l := range sum.Purchases {
		vat = append(vat, []string{fmt.Sprintf(w("buysAt"), l.Rate), fmt.Sprint(l.N), l.Net, l.VAT})
	}

	result := w("toDeduct")
	if sum.ToPay {
		result = w("toPay")
	}

	vat = append(vat, []string{}, []string{w("output"), "", "", sum.Output}, []string{w("input"), "", "", sum.Input},
		[]string{result, "", "", strings.TrimPrefix(sum.Result, "-")})

	if sum.Due != "" {
		vat = append(vat, []string{w("due"), sum.Due})
	}

	head := []string{w("number"), w("date"), w("party"), w("partyVAT"), w("net"), w("rate"), w("vat"), w("gross"),
		w("currency"), w("isReverse"), w("note")}
	sales, purchases := [][]string{head}, [][]string{head}

	for _, inv := range list {
		reverse := ""
		if inv.Reverse {
			reverse = w("yes")
		}

		row := []string{inv.Number, inv.Date, inv.Party, inv.PartyVAT, inv.Net, inv.Rate, inv.VAT, inv.Gross, inv.Currency,
			reverse, inv.Note}

		if inv.Kind == books.Purchase {
			purchases = append(purchases, row)
		} else {
			sales = append(sales, row)
		}
	}

	// What the checks found is said on the Invoices screen, in the reader's
	// language; here only how many there are to look at, so that a list
	// with open questions is not taken for a clean one.
	open := 0

	for _, f := range sum.Findings {
		if !f.OK {
			open++
		}
	}

	vat = append(vat, []string{}, []string{w("what"), fmt.Sprint(open)})

	body, err := BuildWorkbook([]Sheet{
		{Title: w("summary"), Rows: vat},
		{Title: w("sales"), Rows: sales},
		{Title: w("purchases"), Rows: purchases},
	})
	if err != nil {
		return "", nil, err
	}

	name := "accountant-" + sum.From + "-to-" + sum.To + ".xlsx"
	if lang == "bg" {
		name = "za-schetovoditelya-" + sum.From + "-do-" + sum.To + ".xlsx"
	}

	return name, body, nil
}
