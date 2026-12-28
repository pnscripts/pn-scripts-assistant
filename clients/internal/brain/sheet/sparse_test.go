package sheet

import (
	"reflect"
	"testing"
)

// Rows are kept as long as they are: every step reads past the end of a
// short one as an empty cell, and what is shown is as wide as its header.
func TestShortRowsAreReadLikeFullOnes(t *testing.T) {
	table := func() Table {
		tab, err := FromRows("s", [][]string{{"Client", "Amount", "Net", "", ""}, {"Ann", "10", "5"}, {"Bob", "", ""}, {"Cy"}, {"Ann", "3", "2", "", " x "}, {"Total", "13"}})
		if err != nil {
			t.Fatal(err)
		}

		return tab
	}

	if got := len(table().Rows[2]); got != 1 {
		t.Errorf("a row of one cell is kept as %d", got)
	}

	for name, c := range map[string]struct {
		recipe Recipe
		want   [][]string
	}{
		"rows":   {Recipe{Sort: &Order{Column: "Amount"}, Limit: 3}, [][]string{{"Ann", "3", "2", "", "x"}, {"Ann", "10", "5", "", ""}, {"Bob", "", "", "", ""}}},
		"filter": {Recipe{Filter: []Filter{{Column: "Net", Op: "=", Value: "2"}}, GroupBy: []string{"Client"}, Aggregate: []Aggregate{{Column: "Net", Fn: "sum", As: "N"}}}, [][]string{{"Ann", "2"}}},
		"added":  {Recipe{Add: []Add{{Name: "Twice", Expr: "Amount * 2"}}, GroupBy: []string{"Client"}, Aggregate: []Aggregate{{Column: "Twice", Fn: "sum", As: "T"}}}, [][]string{{"Ann", "26"}, {"Bob", "0"}, {"Cy", "0"}}},
	} {
		res, err := Run(table(), c.recipe)
		if err != nil || !reflect.DeepEqual(res.Rows, c.want) {
			t.Errorf("%s: %q %v", name, res.Rows, err)
		}

		for _, f := range res.Checks {
			if !f.OK {
				t.Errorf("%s: %+v", name, f)
			}
		}
	}

	if s := Summarise(table()); s.Columns[3].Kind != "empty" || s.Columns[3].Blank != 4 || s.Columns[2].Blank != 2 || s.Columns[1].Sum != "13" {
		t.Errorf("%+v", s.Columns)
	}
}
