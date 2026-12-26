package learning

import (
	"context"
	"errors"
	"os"
)

// ErrNotAFile refuses a pipe, a device or a folder that has a document's
// name: opening one can wait for ever.
var ErrNotAFile = errors.New("that is not an ordinary file")

/*
 * bounded runs one reading of a file and gives up on it when ctx is over.
 *
 * Opening and reading a file take no context: on a network share that has
 * stopped answering they do not return, and whoever read held the index
 * from everybody else. A reading given up on is left to end by itself.
 */
func bounded(ctx context.Context, read func() (string, error)) (string, error) {
	type got struct {
		text string
		err  error
	}

	done := make(chan got, 1)

	go func() {
		text, err := read()
		done <- got{text, err}
	}()

	select {
	case g := <-done:
		return g.text, g.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// ordinary is whether there is an ordinary file at path, a link to one
// included.
func ordinary(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}
