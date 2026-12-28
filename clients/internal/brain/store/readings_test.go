package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// What came from one place is found by the place, not by going through all
// that is believed (leaving a large office did that once for each document).
func TestTheFactsOfAPlaceAreFoundByThePlace(t *testing.T) {
	d := open(t)

	rows, err := d.sql().Query("EXPLAIN QUERY PLAN "+factsFromSource, "reading:/a.txt", CorrectedFrom+"reading:/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	plan := ""

	for rows.Next() {
		var (
			id, parent, unused int
			detail             string
		)

		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}

		plan += detail + "\n"
	}

	if !strings.Contains(plan, "idx_facts_source") {
		t.Errorf("the plan: %s", plan)
	}
}

// A long list is written in bites; one that cannot be is said, and the rest
// is written all the same.
func TestALongListIsWrittenInBites(t *testing.T) {
	d := open(t)

	var ids []int

	for i := range 2*EachWrite + 7 {
		ids = append(ids, i)
	}

	refused := errors.New("refused")

	err := inBites(d, ids, func(tx *sql.Tx, i int) error {
		if i == EachWrite+3 {
			return refused
		}

		_, err := tx.Exec(`INSERT INTO read_again (source) VALUES (?)`, fmt.Sprintf("reading:/%d.txt", i))

		return err
	})

	if n, countErr := d.WaitingToBeReadAgain(); !errors.Is(err, refused) || countErr != nil || n != EachWrite+7 {
		t.Errorf("%d written, %v, %v", n, err, countErr)
	}
}
