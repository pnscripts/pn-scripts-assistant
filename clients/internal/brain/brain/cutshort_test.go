package brain

import (
	"context"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

// unfinished is a model whose answer its window ended.
type unfinished struct{ *local }

func (u unfinished) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	reply, err := u.local.Chat(ctx, req)
	reply.OutOfRoom = true

	return reply, err
}

// A rewritten or translated text without its end is not given as the whole
// (third review of 2.0.8).
func TestAWritingCutAtItsWindowIsNotGivenAsWhole(t *testing.T) {
	b := testBrain(t)
	b.Router = llm.NewRouter(llm.ModeOpen, llm.Local, unfinished{&local{said: "The first half"}})

	if said, err := b.Rewrite(context.Background(), "A long text.", "simple", "en", 0); err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Errorf("%+v (%v)", said, err)
	}
}
