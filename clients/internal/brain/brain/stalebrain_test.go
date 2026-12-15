package brain

import (
	"context"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

/*
 * Soak 12h-1: 816 messages refused with "conversation 31 does not exist":
 * the client kept the conversation it had with one brain and sent it to
 * another brain opened since. The reply names the brain it came from; a
 * client that sends that back is told when the brain is another one, or
 * the conversation is not in it, and its message starts a new conversation
 * there instead of being refused or landing in an unrelated conversation
 * that happens to carry the same number. A client that names no brain is
 * answered as before.
 */
func TestAConversationOfAnotherBrainStartsANewOne(t *testing.T) {
	b := quietBrain(t)
	b.Finding.ID = "this-brain"
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", phrasing{said: "Noted."})
	b.Agent.Model = nil

	ctx := context.Background()

	first, err := b.Chat(ctx, ChatRequest{Message: "Remember note one.", Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	if first.KeptIn == "" || !strings.HasPrefix(first.KeptIn, "this-brain/") {
		t.Fatalf("the reply names the brain %q", first.KeptIn)
	}

	// The same brain, the same conversation: carried on.
	again, err := b.Chat(ctx, ChatRequest{ConversationID: first.ConversationID, KeptIn: first.KeptIn, Message: "And note two.", Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	if again.ConversationID != first.ConversationID || again.NewConversation {
		t.Errorf("the same brain: conversation %d (new %v), want %d carried on", again.ConversationID, again.NewConversation, first.ConversationID)
	}

	// Another brain's conversation, by the same number: a new one here.
	other, err := b.Chat(ctx, ChatRequest{ConversationID: first.ConversationID, KeptIn: "another-brain/x", Message: "Note three.", Provider: "ollama"})
	if err != nil {
		t.Fatalf("another brain's conversation was refused: %v", err)
	}

	if other.ConversationID == first.ConversationID || !other.NewConversation {
		t.Errorf("another brain's conversation: %d (new %v), want a new one", other.ConversationID, other.NewConversation)
	}

	// This brain, a conversation not in it (the brain opened is a copy
	// that lacks it): a new one.
	gone, err := b.Chat(ctx, ChatRequest{ConversationID: 9999, KeptIn: first.KeptIn, Message: "Note four.", Provider: "ollama"})
	if err != nil {
		t.Fatalf("a conversation not in the brain was refused for a client naming the brain: %v", err)
	}

	if gone.ConversationID == 9999 || !gone.NewConversation {
		t.Errorf("a conversation not in the brain: %d (new %v), want a new one", gone.ConversationID, gone.NewConversation)
	}

	// A client that names no brain: as before, refused.
	if _, err := b.Chat(ctx, ChatRequest{ConversationID: 9999, Message: "Note five.", Provider: "ollama"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a client naming no brain: %v, want refused as before", err)
	}
}
