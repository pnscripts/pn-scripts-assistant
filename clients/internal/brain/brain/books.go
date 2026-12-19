package brain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/pro"
	"pn-scripts-assistant/internal/brain/tools"
)

// bookkeeping is what the bookkeeping tools and the Invoices page share: a
// model reads an invoice's text through the router like every other model
// call; the arithmetic and the rules are the books package's.
func (b *Brain) bookkeeping() tools.Bookkeeping {
	return tools.Bookkeeping{
		Book: b.DB,
		Ask: func(ctx context.Context, system, user string) (string, string, error) {
			return b.writeWithModel(ctx, system, user, 3*time.Minute)
		},
	}
}

// Bookkeeping is the same for the pages.
func (b *Brain) Bookkeeping() tools.Bookkeeping { return b.bookkeeping() }

// ErrNeedsPro is something of Pro asked for while Pro is not active.
var ErrNeedsPro = errors.New("this is part of PN Scripts Assistant Pro, and Pro is not active on this computer")

// ErrNothingInPeriod is a pack asked for a period with no invoice in it.
var ErrNothingInPeriod = errors.New("there is no invoice in that period")

/*
 * PackForAccountant (Pro) keeps one period's sales, purchases and VAT as a
 * workbook in the folder given (the person's documents), and says where. A new file
 * every time: one that is there is never written over (O_EXCL), the next
 * gets a number.
 *
 * Decided here, where every way of asking passes, not on the page.
 */
func (b *Brain) PackForAccountant(period, lang, folder string) (string, error) {
	if !b.ProHas(pro.Accountant) {
		return "", ErrNeedsPro
	}

	k := b.bookkeeping()

	sum, err := k.Summary(period)
	if err != nil {
		return "", err
	}

	if sum.Invoices == 0 {
		return "", ErrNothingInPeriod
	}

	name, body, err := k.AccountantPack(period, lang)
	if err != nil {
		return "", err
	}

	stem, ext := strings.TrimSuffix(name, filepath.Ext(name)), filepath.Ext(name)

	for n := 1; n < 100; n++ {
		path := filepath.Join(folder, name)
		if n > 1 {
			path = filepath.Join(folder, fmt.Sprintf("%s (%d)%s", stem, n, ext))
		}

		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}

		if err != nil {
			return "", err
		}

		_, err = f.Write(body)
		if closed := f.Close(); err == nil {
			err = closed
		}

		if err != nil {
			os.Remove(path)

			return "", err
		}

		return path, nil
	}

	return "", fmt.Errorf("there are already many packs for that period in %s", folder)
}
