package brain

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/places"
)

/*
 * What the program says of a document that was not read is true (fifth
 * review, 27.12.2026).
 */

const (
	nothingFromIt   = "Nothing below comes from there"
	nothingFromItBG = "Нищо по-долу не идва оттам"
)

// replyOf puts one question to a model that gives this reply.
func replyOf(t *testing.T, b *Brain, model *citing, message string) string {
	t.Helper()

	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	reply, err := b.Chat(context.Background(), ChatRequest{Message: message, Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	return reply.Reply
}

// savedAgain writes a document anew, a minute after it was last written.
func savedAgain(t *testing.T, path, text string) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	written(t, path, text)

	if err := os.Chtimes(path, time.Now(), info.ModTime().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}

// A document read before and saved again since is in the answer, as it was:
// "nothing below comes from it" was false, and the model was told that it
// knew nothing of what stood in front of it.
func TestAnEarlierVersionThatWasReadIsNotCalledUnread(t *testing.T) {
	b := newlyInstalled(t)
	path := delivered(t, b, "Prices 2027.txt", "Fitting an air conditioner costs 180 euro without tax.\n")

	const question = "What does fitting an air conditioner cost in the document Prices 2027?"

	model := &citing{reply: "It costs 180 euro [1]."}
	if got := replyOf(t, b, model, question); got != "It costs 180 euro [1]." {
		t.Fatalf("as it was read: %q", got)
	}

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	savedAgain(t, path, "Fitting an air conditioner costs 200 euro without tax.\n")

	got := replyOf(t, b, model, question)
	if !strings.HasPrefix(got, "Read in an earlier version: “Prices 2027.txt”.") || !strings.HasSuffix(got, "\n\nIt costs 180 euro [1].") ||
		strings.Contains(got, nothingFromIt) || strings.Contains(got, "Not read yet") || !strings.Contains(got, "paused") {
		t.Errorf("saved again: %q", got)
	}

	if model.wasShown("Not read, so nothing in them is known to you: \"Prices 2027.txt\"") || !model.wasShown("180 euro without tax") ||
		!model.wasShown("an earlier version") {
		t.Error("the model was told that it knows nothing of what it was shown")
	}

	got = replyOf(t, b, &citing{reply: "180 евро [1]."}, "Колко струва монтажът според документа „Prices 2027“?")
	if !strings.HasPrefix(got, "Прочетено в по-ранен вид: „Prices 2027.txt“.") || strings.Contains(got, nothingFromItBG) {
		t.Errorf("in Bulgarian: %q", got)
	}

	// Its name only touched, and an answer with no source: true there too.
	if got = replyOf(t, b, &citing{reply: "I am not sure."}, "Which prices rose this winter?"); strings.Contains(got, "Not read yet") {
		t.Errorf("a word of its name: %q", got)
	}

	// Read as it is now: nothing to say.
	if err := b.PauseDocuments(false); err != nil {
		t.Fatal(err)
	}

	if got = replyOf(t, b, &citing{reply: "It costs 200 euro [1]."}, question); got != "It costs 200 euro [1]." {
		t.Errorf("read again: %q", got)
	}
}

// An earlier version that held no words was never read.
func TestAnEarlierVersionWithNoWordsIsStillUnread(t *testing.T) {
	b := newlyInstalled(t)
	path := delivered(t, b, "Prices 2027.txt", "\n")

	readAll(b)

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	savedAgain(t, path, "Fitting costs 200 euro.\n")

	if got := replyOf(t, b, &citing{reply: "10 000 leva."}, "What is in the document Prices 2027?"); !strings.HasPrefix(got, "Not read yet: ") || !strings.Contains(got, nothingFromIt) {
		t.Errorf("%q", got)
	}
}

// Two documents of one name, one of them read: the answer may well come from
// that one.
func TestOneOfTwoDocumentsOfANameWasRead(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Prices 2027.txt", "Fitting an air conditioner costs 180 euro without tax.\n")
	readAll(b)

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	written(t, filepath.Join(places.Knowledge(b.Root), "Prices 2027.txt"), "Another list of prices.\n")

	got := replyOf(t, b, &citing{reply: "It costs 180 euro [1]."}, "What does fitting an air conditioner cost in the document Prices 2027?")
	if !strings.HasPrefix(got, "Not read yet: another document called “Prices 2027.txt”.") || strings.Contains(got, nothingFromIt) || !strings.HasSuffix(got, "\n\nIt costs 180 euro [1].") {
		t.Errorf("%q", got)
	}
}

/*
 * Asked for as a job, the answer comes from the job: that a document it
 * names was not read is said as it starts and over its report, and the model
 * that does the work is told.
 */
func TestAJobThatNamesAnUnreadDocumentSaysSo(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Prices 2027.txt", "Fitting an air conditioner costs 180 euro.\n")
	delivered(t, b, "Цени 2027.txt", pricesText)

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ message, says string }{
		{"As a task: write an offer from the document Prices 2027", "Not read yet: “Prices 2027.txt”. The reading of documents is paused; resume it on the Documents page. " +
			"Unless the job opens it, a price, a date or a name from that document in its result would be a guess."},
		{"Като задача: напиши оферта по документа Цени 2027", "Още непрочетено: „Цени 2027.txt“. Четенето на документи е на пауза; пуснете го на страницата „Документи“. " +
			"Ако при работата не бъде отворен, цена, дата или име от този документ в резултата би било предположение."},
	} {
		model := &citing{reply: "The offer: 10 000 leva."}
		b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
		b.Agent.Model = nil

		reply, err := b.Chat(context.Background(), ChatRequest{Message: c.message, Provider: "ollama"})
		if err != nil || reply.TaskID == 0 {
			t.Fatalf("%q made no task: %+v %v", c.message, reply, err)
		}

		if !strings.HasPrefix(reply.Reply, c.says+"\n\nStarted: ") {
			t.Errorf("as it starts: %q", reply.Reply)
		}

		soon(t, 20*time.Second, "the task did not end", func() bool {
			task, err := b.DB.Task(reply.TaskID)

			return err == nil && task.Report != ""
		})

		history, err := b.DB.History(reply.ConversationID)
		if err != nil {
			t.Fatal(err)
		}

		report := history[len(history)-1].Content
		if !strings.Contains(report, "10 000 leva") || !strings.HasPrefix(report, c.says+"\n\n") {
			t.Errorf("the report: %q", report)
		}

		if !model.wasShown("Not read when this job began") {
			t.Error("the model that did the work was not told")
		}
	}

	// A job about nothing that waits begins as it always did.
	reply, err := b.Chat(context.Background(), ChatRequest{Message: "As a task: write a poem about the sea", Provider: "ollama"})
	if err != nil || !strings.HasPrefix(reply.Reply, "Started: ") {
		t.Errorf("a poem: %q %v", reply.Reply, err)
	}
}
