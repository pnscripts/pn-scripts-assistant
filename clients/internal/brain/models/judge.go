package models

/*
 * Judge says what this machine will make of a model that wants this much
 * memory (moved here from the server's catalogue so the Settings screen
 * says the same thing as the list of models, interface 2.0 step 9).
 *
 * Memory that could not be read (0) is not a small memory: nothing is said
 * not to fit by it, and nothing larger than a small model is said to run
 * well.
 */
func (p Power) Judge(needsGB float64, embedding bool) (fits, comfortable bool, verdict, key string) {
	const gb = 1 << 30

	room := float64(p.RAMBytes) / gb

	if embedding {
		// Small, and run once per thing remembered rather than per answer.
		// The tier does not change the answer.
		return true, true, "fine on any machine", "anyMachine"
	}

	if p.Accelerated && p.VRAMBytes > 0 {
		card := float64(p.VRAMBytes) / gb

		switch {
		case needsGB <= card:
			return true, true, "fits on your graphics card, so this will be quick", "card"

		case p.MemoryUnread():
			return true, false, unreadVerdict, "unread"

		case needsGB <= room:
			return true, false, "too big for your graphics card, so it runs on the processor, slower", "notCard"

		default:
			return false, false, "larger than this machine's memory", "tooBig"
		}
	}

	switch {
	case p.MemoryUnread():
		return true, needsGB <= 3.5, unreadVerdict, "unread"

	case needsGB > room:
		return false, false, "larger than this machine's memory, so it would swap and crawl", "swap"

	case needsGB <= 3.5:
		return true, true, "quick enough on a processor", "quick"

	case needsGB <= 6:
		return true, true, "usable on a processor: seconds, not instant", "usable"

	default:
		return true, false, "slow without a graphics card: minutes per answer", "slow"
	}
}

// unreadVerdict is what is said of a model where the memory it would have to
// fit into could not be read.
const unreadVerdict = "whether it fits is not known: this machine's memory could not be read"
