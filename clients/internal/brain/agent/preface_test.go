package agent

import (
	"context"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/risk"
)

// inPieces answers a few characters at a time.
type inPieces struct {
	llm.Provider
	pieces []string
	shown  *[]string
}

func (inPieces) Name() string { return "ollama" }

func (p inPieces) ChatStream(_ context.Context, _ llm.Request, each func(string)) (llm.Response, error) {
	for _, piece := range p.pieces {
		each(piece)
		*p.shown = append(*p.shown, progress.Now().SoFar)
	}

	return llm.Response{Content: strings.Join(p.pieces, "")}, nil
}

type heardAloud struct{ said *strings.Builder }

func (h heardAloud) Write(text string) { h.said.WriteString(text) }
func (heardAloud) Close()              {}
func (heardAloud) Started() bool       { return true }

// What the program says first is shown before the first word of the model's,
// at every moment, and heard first and once.
func TestThePrefaceIsShownAndHeardFirst(t *testing.T) {
	for _, pieces := range [][]string{{"Fitting costs ", "10 000 ", "leva."}, {"10 000."}} {
		loop, _ := newLoop(t)

		var said strings.Builder
		loop.Aloud = func(context.Context) TalkAloud { return heardAloud{&said} }

		ctx := WithPreface(context.Background(), "Not read yet.")

		for range 2 {
			var shown []string

			resp, err := loop.streamAloud(ctx, inPieces{pieces: pieces, shown: &shown}, llm.Request{})
			if err != nil || resp.Content != strings.Join(pieces, "") {
				t.Fatalf("%+v %v", resp, err)
			}

			for _, s := range shown {
				if strings.Contains(s, "10 000") && !strings.HasPrefix(s, "Not read yet.\n\n") {
					t.Errorf("shown while it is written: %q", s)
				}
			}
		}

		if got := said.String(); !strings.HasPrefix(got, "Not read yet.\n\n") || strings.Count(got, "Not read yet.") != 1 {
			t.Errorf("heard: %q", got)
		}
	}
}

// And over a card: what waits for a yes may hold the guess.
func TestThePrefaceStandsOverACard(t *testing.T) {
	ran := 0

	loop, db := newLoop(t, installingBoth{installing{counted{name: "install_requirement", ran: &ran}}})
	loop.MayI = func(string, string, bool, risk.Level) permits.Answer { return permits.Allow }

	conv, _ := db.NewConversation("t")

	res, err := loop.RunBrief(WithPreface(context.Background(), "Not read yet."), conv, askingFor("install_requirement"),
		[]llm.Message{{Role: llm.RoleUser, Content: "Install Godot, please"}}, Brief{WithTools: true})
	if err != nil || len(res.Pending) != 1 {
		t.Fatalf("%+v %v", res, err)
	}

	if !strings.HasPrefix(res.Reply, "Not read yet.\n\n") {
		t.Errorf("said %q", res.Reply)
	}
}
