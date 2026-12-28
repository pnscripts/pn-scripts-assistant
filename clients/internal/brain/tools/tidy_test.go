package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/mail"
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
		{"read_document", `{"path":"[2]"}`, "read_document", `{"path":"/a/Lease.docx"}`, false},
		{"read_document", `{}`, "read_document", `{"question":"when does it end"}`, false},
		{"read_file", `{"path":"/x/Lease.docx"}`, "read_document", `{"path":"/a/lease.docx"}`, false},
		{"read_file", `{"path":"[/a/Lease.docx]"}`, "read_document", `{"path":"/a/./Lease.docx"}`, true},
		{"read_file", `{"path":"[3] “Lease.docx”"}`, "read_document", `{"path":"/a/Lease.docx"}`, false},
		{"read_document", `{"path":"/x/Prices.docx"}`, "read_document", `{"path":"/a/Lease.docx"}`, false},
		{"read_document", `{"path":"/x/Prices.docx"}`, "read_document", `{"question":"prices"}`, false},
		{"read_document", `{"path":"[2]"}`, "what_is_on", `{}`, false},
		{"draft_reply", `{"to":"mira@a.example"}`, "send_email", `{"to":"mira@a.example"}`, false},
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

func TestOnlyMailThatWasFetchedHereIsBelieved(t *testing.T) {
	one := mail.Account{Host: "imap.a.example", User: "alex@a.example"}
	desk := MailDesk{Account: func() mail.Account { return one }}

	fetched := []SeenMail{{Ref: "imap:INBOX:12", Account: accountName(one), Key: "k"},
		{Ref: "imap:Archive:7", Account: accountName(mail.Account{Host: "imap.b.example", User: "alex@b.example"})},
		{Ref: "local:Inbox:3", Account: onThisComputer}}

	ctx := WithShown(context.Background(), Shown{Seen: func(ref, account string) (SeenMail, bool) {
		for _, m := range fetched {
			if m.Ref == ref && m.Account == account {
				return m, true
			}
		}

		return SeenMail{}, false
	}})

	for ref, want := range map[string]bool{
		"imap:INBOX:12": true, "[imap:inbox:12]": true, "imap:INBOX:1": false, "imap:INBOX:123": false, "imap:Archive:12": false,
		"imap:Archive:7": false, "imap:INBOX:3": false, "local:Inbox:3": true, "local:Inbox:12": false, "the first one": false,
	} {
		if _, got := desk.seen(ctx, tidyRef(ref)); got != want {
			t.Errorf("%s: %v", ref, got)
		}
	}

	if _, ok := desk.seen(context.Background(), "imap:INBOX:5"); !ok {
		t.Error("the Mail page's own call is not believed")
	}
}

func TestANewMessageNeedsNoOtherAndAReplyIsNotLost(t *testing.T) {
	ctx := WithShown(context.Background(), Shown{})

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
		ref, warning, err := MailDesk{}.meantReply(WithWords(ctx, c.words), c.answers, c.to)
		if ref != c.ref || !strings.Contains(warning, c.warning) || c.warning == "" && warning != "" || !errors.Is(err, c.err) {
			t.Errorf("%s (%s, %s): %q %q %v", c.words, c.answers, c.to, ref, warning, err)
		}
	}
}
