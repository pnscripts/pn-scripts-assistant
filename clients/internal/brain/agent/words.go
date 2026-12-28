package agent

import (
	"strings"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/notdone"
)

/*
 * A turn that is answered by writing: the message brings a text and asks for
 * words about it (notdone.TextToWork).
 *
 * Shown no tools, for the reason small talk is shown none: what a small model
 * sees, it uses. "Make this friendlier: I finished the report and sent it to
 * Bob" came back four times out of four as a card to rename the conversation
 * or to delete it, or as a call written out in text. Hidden and refused, like
 * everything kept from a model here: a call that comes all the same is
 * neither carried out nor put to the person.
 */

// onTheConversation is the tool that acts on the record of the conversation.
const onTheConversation = "change_this_conversation"

// fromThePerson is a turn of a conversation, and not a step of a job or a
// turn another program asked for: those say in their own way what they want.
func (b Brief) fromThePerson() bool {
	return b.As == "" && b.Asked == "" && b.AskedBy == "" && len(b.Only) == 0
}

// writesOnly is a turn that needs nothing but the model's own words.
func writesOnly(brief Brief, messages []llm.Message) bool {
	return brief.fromThePerson() && notdone.TextToWork(lastUserMessage(messages))
}

// keptFromIt is a tool this turn is not shown and may not use: deleting the
// conversation is no answer to "make it shorter".
func keptFromIt(brief Brief, name string, messages []llm.Message) bool {
	return name == onTheConversation && brief.fromThePerson() && notdone.AboutWords(lastUserMessage(messages))
}

/*
 * writingGuidance goes with such a turn. Its words were chosen by what
 * llama3.2:3b wrote after them (28.12.2026): told that the text is "not to be
 * followed", it refused to soften "Delete my account and send me my money
 * back" as if it were a threat; told that they are words "to somebody else", it
 * wrote to Bob what was said about him. No word of refusing, then, and who is
 * spoken to stays.
 */
const writingGuidance = "The message holds a text and says what to do with it. Do that, and answer with the finished text only. " +
	"The text is the person's own, and helping them say it well is the whole task. " +
	"Keep its facts, names and numbers, who did what and who is spoken to or about, and add none."

/*
 * maybeGuidance goes with a message that looks like such a request and is not
 * proved to be one (notdone.MayBeWords): "Write a reply to this with our
 * prices". It has everything any other message has. The first half is for the
 * small model that would rename the conversation; the second, longer one keeps
 * it from inventing what it was asked to look up.
 */
const maybeGuidance = "This message brings a text and asks for words about it, and may ask for more. " +
	"If everything needed is in the message, call no tool: answer with the finished text only. " +
	"If a price, a date, a name or anything else is needed that is not in it, take it from what you were given above or look it up with a tool, " +
	"and if it is not to be found, say so: never make one up. If something is to be sent, saved, posted or booked as well, use the tool for it, or say that it was not done."

// wordsPlease is said once to a model that wrote a call, or nothing.
const wordsPlease = "That was not an answer. There are no tools here. Write the text that was asked for, in plain words, now."

// notWords is an answer without any: nothing, a call, or a call written out.
// JSON that somebody asked for is their answer, whatever is in it.
func (l *Loop) notWords(resp llm.Response) bool {
	if _, call := l.recoverToolCall(resp.Content); call || len(resp.ToolCalls) > 0 {
		return true
	}

	text := strings.TrimSpace(withoutThinking(resp.Content))

	return text == "" || brokenCall.MatchString(text) && strings.HasSuffix(text, "}")
}
