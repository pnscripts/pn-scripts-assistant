package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPathIsReadWithoutWhatIsAroundIt(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "Office lease.docx")

	for given, want := range map[string]string{
		path: path, "[" + path + "]": path, "`" + path + "`": path, `"` + path + `"`: path, "'" + path + "'": path,
		"„" + path + "“": path, "“" + path + "”": path, "«" + path + "»": path, "<" + path + ">": path,
		" [ `" + path + "` ] ": path, "[lease]": "[lease]", "": "",
	} {
		if got := meantPath(given); got != want {
			t.Errorf("%q is %q, want %q", given, got, want)
		}
	}

	// A file whose own name holds the marks is that file.
	odd := filepath.Join(folder, "[draft]")
	if err := os.WriteFile(odd, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := meantPath(odd); got != odd {
		t.Errorf("%q", got)
	}
}

func TestTidyingLeavesTheRestOfACallAlone(t *testing.T) {
	for _, raw := range []string{`{"path":"/a/b.txt","other":[1,2]}`, `{"path":7}`, `not json`, `{"question":"when?"}`} {
		if got := string(ReadDocument{}.Tidy(context.Background(), json.RawMessage(raw))); got != raw {
			t.Errorf("%s became %s", raw, got)
		}
	}

	if got := string(ReadDocument{}.Tidy(context.Background(), json.RawMessage(`{"path":"[/a/b.txt]","other":[1,2]}`))); !strings.Contains(got, `"/a/b.txt"`) || !strings.Contains(got, `"other":[1,2]`) {
		t.Errorf("%s", got)
	}
}

func TestReadFileGivesWordsNeverBytes(t *testing.T) {
	folder := t.TempDir()

	for name, c := range map[string]struct {
		data string
		says string
		err  string
	}{
		"notes.txt":   {"Milk on Mondays.", "Milk on Mondays.", ""},
		"wide.txt":    {"\xff\xfeM\x00i\x00", "M", ""},
		"photo.bin":   {"\x89PNG\x00\x01\x02", "", "is not a text file"},
		"archive.zip": {"PK\x03\x04 whatever is in it", "", "is not a text file"},
		"broken.docx": {"PK\x03\x04 not really one", "", "docx"},
		"plain.doc":   {"Written as plain text under a document's ending.", "Written as plain text", ""},
		"empty.txt":   {"", "", ""},
	} {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte(c.data), 0o600); err != nil {
			t.Fatal(err)
		}

		args, _ := json.Marshal(map[string]string{"path": path})
		got, err := ReadFile{}.Execute(context.Background(), args)

		if c.err == "" && (err != nil || !strings.Contains(got, c.says)) || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) ||
			strings.HasPrefix(got, "PK") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestWhatMakesAFailedStepGood(t *testing.T) {
	for _, c := range []struct {
		failed, failedArgs, worked, workedArgs string
		want                                   bool
	}{
		{"read_document", `{"path":"[2]"}`, "read_document", `{"path":"/a/Lease.docx"}`, true},
		{"read_document", `{}`, "read_document", `{"question":"when does it end"}`, true},
		{"read_file", `{"path":"/x/Lease.docx"}`, "read_document", `{"path":"/a/lease.docx"}`, true},
		{"read_file", `{"path":"[3] “Lease.docx”"}`, "read_document", `{"path":"/a/Lease.docx"}`, true},
		{"read_document", `{"path":"/x/Prices.docx"}`, "read_document", `{"path":"/a/Lease.docx"}`, false},
		{"read_document", `{"path":"/x/Prices.docx"}`, "read_document", `{"question":"prices"}`, false},
		{"read_document", `{"path":"[2]"}`, "what_is_on", `{}`, false},
		{"draft_reply", `{"to":"mira@a.example","answers":"x"}`, "draft_reply", `{"to":"Mira@a.example"}`, true},
		{"draft_reply", `{"to":"mira@a.example"}`, "draft_reply", `{"to":"bob@a.example"}`, false},
		{"send_email", `{"body":"x"}`, "send_email", `{"body":"x","to":""}`, false},
		{"fetch_url", `{"url":"a","n":1}`, "fetch_url", `{"n":1, "url":"a"}`, true},
		{"fetch_url", `{"url":"a"}`, "fetch_url", `{"url":"b"}`, false},
	} {
		if got := MadeGood(c.failed, json.RawMessage(c.failedArgs), c.worked, json.RawMessage(c.workedArgs)); got != c.want {
			t.Errorf("%s %s then %s %s: %v", c.failed, c.failedArgs, c.worked, c.workedArgs, got)
		}
	}
}

func TestOnlyAReferenceShownHereIsBelieved(t *testing.T) {
	seen := func(texts ...string) context.Context {
		return WithShown(context.Background(), func() Shown { return Shown{Texts: texts} })
	}
	digest := "[Read mail]\n1. [imap:INBOX:12] Mira: Posters"

	for _, c := range []struct {
		name string
		ctx  context.Context
		ref  string
		want bool
	}{
		{"nobody says what was shown", context.Background(), "imap:INBOX:12", true},
		{"nothing shown", seen(), "imap:INBOX:12", false},
		{"in the digest", seen(digest), "imap:INBOX:12", true},
		{"a shorter number", seen(digest), "imap:INBOX:1", false},
		{"a longer one", seen(digest), "imap:INBOX:123", false},
		{"by its number in the list", seen("[List your recent email]\n7. Mira <mira@a.example>: Posters (Mon)"), "imap:INBOX:7", true},
		{"in the list of this turn", seen("[read_email]\n7. Mira <mira@a.example>: Posters (Mon)"), "imap:INBOX:7", true},
		{"a number in another list", seen("[Your reminders]\n7. Mon 28 Dec 10:00: call Mira"), "imap:INBOX:7", false},
		{"written by the person", seen("Reply to imap:INBOX:7 please"), "imap:INBOX:7", true},
		{"only in an earlier draft's own line", seen("[Keep a draft to mira@a.example imap:INBOX:123 (not sent)]\nError: x"), "imap:INBOX:123", false},
		{"само в реда на чернова", seen("[Запазване на чернова до mira@a.example imap:INBOX:123 (не се изпраща)]"), "imap:INBOX:123", false},
		{"opened by number", WithShown(context.Background(), func() Shown { return Shown{Opened: []int{5}} }), "imap:INBOX:5", true},
		{"not a reference", seen(digest), "the first one", false},
	} {
		if got := wasRead(c.ctx, c.ref); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestANewMessageNeedsNoOtherAndAReplyIsNotLost(t *testing.T) {
	ctx := WithShown(context.Background(), func() Shown { return Shown{} })

	for _, c := range []struct {
		words, answers, to string
		ref, warning       string
		err                error
	}{
		{"Send an email to Mira", "imap:INBOX:123", "mira@a.example", "", "", nil},
		{"Изпрати имейл до Мира", "imap:INBOX:123", "mira@a.example", "", "", nil},
		{"Reply to Mira", "imap:INBOX:123", "mira@a.example", "", "not tied to any message", nil},
		{"Отговори на Мира", "imap:INBOX:123", "mira@a.example", "", "не е свързана", nil},
		{"Reply to Mira", "imap:INBOX:123", "", "", "", ErrNotRead},
		{"Send an email to Mira", "", "mira@a.example", "", "", nil},
	} {
		ref, warning, err := meantReply(WithWords(ctx, c.words), c.answers, c.to)
		if ref != c.ref || !strings.Contains(warning, c.warning) || c.warning == "" && warning != "" || !errors.Is(err, c.err) {
			t.Errorf("%s (%s, %s): %q %q %v", c.words, c.answers, c.to, ref, warning, err)
		}
	}
}
