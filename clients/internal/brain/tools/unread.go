package tools

import (
	"fmt"
	"log/slog"
	"runtime"
	"strings"
)

// Unread is why a call that could not be judged is asked about: there is too
// much of it, or what judges it broke.
const Unread = "it cannot be read to its end, so it may change or delete anything"

/*
 * budget is how much is read to answer one question about a call, over
 * everything that is in it: a line in a line, and the same line once for each
 * value of a setting, all take from the same count. A line of 280 bytes could
 * be made to multiply at every level and hold the answer for good (review of
 * 2.0.3, pass 4, P2).
 *
 * A count and not a clock, so the answer is the same on every computer. An
 * ordinary script of some hundred lines takes a small part of it
 * (TestAnOrdinaryLongScriptIsReadToTheEnd).
 */
type budget struct {
	left int

	// plain is whether the switches of cmd are passed over (plainLine).
	plain bool
}

const mostRead = 100_000

func newBudget() *budget { return &budget{left: mostRead} }

/*
 * longestLine is how long a command line is read at all, in bytes and with
 * everything in it. A longer one is asked about before anything looks at it:
 * what is counted above is what the reading comes to, not how each expression
 * gets there, and three times one of them took a time that grew with the
 * square of the length (review of 2.0.3, passes 3, 5 and 6). Up to this
 * length the slowest line known takes under two seconds.
 */
const longestLine = 64 << 10

/*
 * budgetFor is the count for one question about a command line: used up from
 * the start for one that is too long to be read, and for one with a letter in
 * it that the reading borrows for its own signs: /oth/.. written with it was
 * taken for a path back into the goal (review of 2.0.3, pass 7, L1).
 */
func budgetFor(argv []string) *budget {
	long := len(argv)
	for _, word := range argv {
		long += len(word)
	}

	if long > longestLine {
		return &budget{left: -1}
	}

	for _, word := range argv {
		if strings.ContainsFunc(word, borrowed) {
			return &budget{left: -1}
		}
	}

	return newBudget()
}

// takes counts one more command, or line, to be read, and more for a long
// one. False is the end of the count.
func (b *budget) takes(words ...string) bool {
	b.left -= 1 + len(words)/8

	for _, word := range words {
		b.left -= len(word) / 64
	}

	return b.left >= 0
}

/*
 * command counts one more command to be read. One that hands a shell a line
 * costs more by the length of it: the line is read in some thirty ways
 * (readBothWays), and a long one in which every shell starts the next was
 * read whole once for each of them (2.0.3, after review pass 6).
 */
func (b *budget) command(argv []string) bool {
	if readsALine(argv) {
		long := len(argv)
		for _, word := range argv {
			long += len(word)
		}

		b.left -= long / 8
	}

	return b.takes(argv...)
}

// builds counts what is about to be written out or gone through, in bytes.
func (b *budget) builds(bytes int) bool {
	b.left -= bytes / 64

	return b.left >= 0
}

/*
 * folders is a question about a folder that is asked once for each path and
 * counted by how deep the path is: the disk is asked about every level that
 * is not there, and a line could have thousands of commands in a folder
 * thousands deep (review of 2.0.3, pass 5, S1). Past the count no path is
 * known to be inside.
 */
func (b *budget) folders(inside func(string) bool) func(string) bool {
	if inside == nil {
		return nil
	}

	known := map[string]bool{}

	return func(path string) bool {
		if is, asked := known[path]; asked {
			return is
		}

		levels := strings.Count(path, "/") + strings.Count(path, `\`)
		b.left -= 4*levels + 16*max(0, levels-32)

		if !b.builds(len(path)) {
			return false
		}

		known[path] = inside(path)

		return known[path]
	}
}

// use takes all that is left: what is too deep in other commands is not read.
func (b *budget) use() { b.left = -1 }

func (b *budget) spent() bool { return b.left < 0 }

/*
 * orAsk answers a question about a call, and answers "ask" when answering it
 * breaks: what could not be judged is not let through, and does not end the
 * program. The record says where it broke and nothing of the call, which may
 * hold a password.
 */
func orAsk[T any](question string, ask T, answer func() T) (out T) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("a call could not be judged, so it is asked about", "question", question, "why", kindOf(r), "at", whereItBroke())

			out = ask
		}
	}()

	return answer()
}

// kindOf is what broke, without the words somebody may have put in it.
func kindOf(r any) string {
	if err, ok := r.(runtime.Error); ok {
		return err.Error()
	}

	return fmt.Sprintf("%T", r)
}

// whereItBroke is the function and line a panic came from.
func whereItBroke() string {
	calls := make([]uintptr, 32)
	frames := runtime.CallersFrames(calls[:runtime.Callers(3, calls)])

	for {
		frame, more := frames.Next()
		if !strings.HasPrefix(frame.Function, "runtime.") {
			return fmt.Sprintf("%s:%d", frame.Function, frame.Line)
		}

		if !more {
			return ""
		}
	}
}
