package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

/*
 * Soak 12h-1: the page kept its conversation across a brain opened since
 * and every message was refused ("conversation 31 does not exist"). It
 * sends back the brain the last answer named; told a new conversation
 * began, it carries on in that one and says so once.
 */
func TestThePageSendsBackTheBrainItsConversationIsWith(t *testing.T) {
	src := readAsset(t, filepath.Join("js", "console.js"))

	got := inConsole(t, consoleFunction(t, src, "async function send(")+"\n"+consoleFunction(t, src, "function answersAQuestion("), `
    known.state = { busy: false, brainName: 'Assistant', conversationId: null, keptIn: null };
    known.talking = { on: false };
    known.window = { dispatchEvent() {} };
    known.document = { querySelectorAll: () => [], createElement: () => ({ appendChild() {}, addEventListener() {}, querySelectorAll: () => [] }) };
    known.addMessage = () => ({});
    known.words = (k) => k;
    const marks = [];
    known.markThread = (t) => marks.push(t);
    const bodies = [];
    const replies = [
        { reply: 'One.', conversation_id: 31, kept_in: 'abc/1' },
        { reply: 'Two.', conversation_id: 5, kept_in: 'abc/2', new_conversation: true },
        { reply: 'Three.', conversation_id: 5, kept_in: 'abc/2' },
    ];
    known.api = { post: async (path, body) => { bodies.push({ c: body.conversation_id, b: body.kept_in === undefined ? 'none' : body.kept_in }); return replies.shift(); } };
    await made.send('Remember note one.');
    await made.send('Remember note two.');
    await made.send('Remember note three.');
    out.sent = bodies;
    out.marks = marks;
    out.now = { c: known.state.conversationId, b: known.state.keptIn };
`)

	want(t, got, map[string]string{
		"sent":  `[{"c":null,"b":"none"},{"c":31,"b":"abc/1"},{"c":5,"b":"abc/2"}]`,
		"marks": `["cc.anotherBrain"]`,
		"now":   `{"c":5,"b":"abc/2"}`,
	})

	// Said aloud, the same.
	for _, line := range []string{
		"                    kept_in: state.keptIn || undefined,",
		"            state.keptIn = reply.kept_in || null;",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("console.js no longer has %q", line)
		}
	}

	// And in both languages.
	i18n := readAsset(t, filepath.Join("js", "i18n.js"))
	if !strings.Contains(i18n, `'cc.anotherBrain': ['A new conversation`) || !strings.Contains(i18n, `'Нов разговор: отвореният сега мозък не съдържа предишния'`) {
		t.Error("the line said is not in both languages")
	}
}

/*
 * Review 21.2: a conversation the page restores or opens from the server
 * was sent without the brain it is kept in until its first answer, so a
 * brain opened meanwhile got the old refusal, or an unrelated conversation
 * with the same number. The server says where each conversation it hands
 * over is kept, and the page takes it with the conversation.
 */
func TestAConversationHandedOverSaysWhereItIsKept(t *testing.T) {
	srv, db, b := newServer(t)
	b.Finding.ID = "this-brain"

	id, err := db.NewConversation("weather")
	if err != nil {
		t.Fatal(err)
	}

	db.AddMessage(id, "user", "", "", "what is the weather")
	db.AddMessage(id, "assistant", "", "", "Cloudy.")

	mark := b.BrainMark()
	if !strings.HasPrefix(mark, "this-brain/") {
		t.Fatalf("the brain's mark %q", mark)
	}

	for _, path := range []string{"/api/conversations/latest", "/api/conversations/" + jsonInt(id)} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}

		var got struct {
			KeptIn string `json:"kept_in"`
		}

		json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()

		if got.KeptIn != mark {
			t.Errorf("%s: kept_in %q, want %q", path, got.KeptIn, mark)
		}
	}

	src := readAsset(t, filepath.Join("js", "console.js"))

	got := inConsole(t, consoleFunction(t, src, "async function restoreConversation("), `
    known.state = { conversationId: null, keptIn: 'old/1', brainName: 'Assistant' };
    known.addMessage = () => ({});
    known.answeredBy = (said) => said.map((m) => ({ message: m, yours: m.role === 'user', text: m.content }));
    known.api = { get: async () => ({ id: 42, kept_in: 'abc/1', messages: [{ role: 'user', content: 'hi' }, { role: 'assistant', content: 'hello' }] }) };
    await made.restoreConversation();
    out.now = { c: known.state.conversationId, k: known.state.keptIn };
`)

	want(t, got, map[string]string{"now": `{"c":42,"k":"abc/1"}`})

	if !strings.Contains(src, "    state.keptIn = convo.kept_in || null;") {
		t.Error("a conversation opened from the history does not take where it is kept")
	}
}

func jsonInt(n int64) string { return strconv.FormatInt(n, 10) }
