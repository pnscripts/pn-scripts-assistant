package brain

import (
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/profile"
)

/*
 * writerPersonaFor is who it is for a message that brings a text and asks for
 * words about it (notdone.TextToWork).
 *
 * One sentence, and what its person wrote about themselves and their rules.
 * The whole persona is six thousand characters about tools, files and asking,
 * of which such a turn needs none, and llama3.2:3b wrote from them: asked to
 * translate two sentences it offered to send an email to Anna, who stands
 * there as an example. What to do with the text is said by the loop, beside
 * the question (agent.writingGuidance).
 *
 * Neither what stands on the machine nor what was recalled goes with it: all
 * that is needed is in the message.
 */
func (b *Brain) writerPersonaFor(provider string) string {
	name, owner := b.Cfg.Name, b.Cfg.Owner
	if name == "" {
		name = config.DefaultName
	}

	if owner == "" {
		owner = "your owner"
	}

	persona := "You are " + name + ", " + owner + "'s personal assistant, and a careful editor and translator."

	if !b.mayReadProfileTo(provider) {
		return persona
	}

	persona = b.withRules(persona, RulesInPrompt)

	if block := profile.Block(b.Root, profile.SpokenRunes); block != "" {
		persona += "\n\n" + block
	}

	return persona
}
