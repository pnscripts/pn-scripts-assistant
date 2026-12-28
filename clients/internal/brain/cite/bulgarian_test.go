package cite

import (
	"encoding/json"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

const remembered = `rent.txt, a text document at /a/rent.txt, says: The rent is 900 euro.`

// A source that is one of the program's own sentences carries it in
// Bulgarian too, and one kept with an older answer gets it when it is read.
func TestASourceIsSaidInBulgarian(t *testing.T) {
	ledger := NewLedger()
	ledger.Facts([]store.Scored{
		{Fact: store.Fact{ID: 1, Content: remembered, Source: "reading:/a/rent.txt"}},
		{Fact: store.Fact{ID: 2, Content: "Ana likes tea.", Source: "conversation:1"}},
	})

	const want = "rent.txt, текстов документ в /a/rent.txt, пише: The rent is 900 euro."

	if got := ledger.Sources(); got[0].ExcerptBG != want || got[0].Excerpt != remembered || got[1].ExcerptBG != "" {
		t.Errorf("%+v", got)
	}

	old, _ := json.Marshal([]Source{{N: 1, Kind: Document, FactID: 1, Excerpt: remembered}, {N: 2, Kind: Page, Excerpt: remembered}})

	var read []Source
	if err := json.Unmarshal(InBulgarian(old), &read); err != nil {
		t.Fatal(err)
	}

	// A page's own words stay its own.
	if read[0].ExcerptBG != want || read[1].ExcerptBG != "" {
		t.Errorf("%+v", read)
	}

	for _, as := range []string{"", "not json", `[{"n":1,"kind":"page","title":"x","cited":true}]`} {
		if got := InBulgarian(json.RawMessage(as)); string(got) != as {
			t.Errorf("%q became %q", as, got)
		}
	}
}
