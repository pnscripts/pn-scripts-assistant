/*
 * Package passages answers a question from one document with the few pieces of
 * it that say so, each with the page and the lines it is on.
 *
 * Reading a whole document to the model is slow where it matters most: on a
 * processor with no graphics card the answer takes as long as the prompt is
 * long, and a forty page contract is a long prompt. It also cites badly: "the
 * contract says" sends somebody through forty pages to check it. So a document
 * is cut into passages of about a thousand characters (the size Open WebUI and
 * AnythingLLM cut to as well), the question is matched against every one, and
 * the best few go to the model with where they are.
 *
 * Matching is by words, weighed by how rare they are (BM25), with the forms of
 * a Bulgarian word brought together first: "предизвестие", "предизвестието"
 * and "предизвестия" are one word to somebody asking. Matching by meaning
 * needs every passage embedded first, about three seconds each on such a
 * machine, which belongs in a stored index built while nobody is waiting, not
 * in a question somebody is waiting on.
 *
 * Everything here is pure: text in, passages and scores out.
 */
package passages

// Size is the most characters (not bytes) a passage holds.
const Size = 1000

// Passage is one piece of a document, with the place it came from.
type Passage struct {
	// N is its number in the document, from 1.
	N int

	Text string

	// Page is the page it is on, from 1, for a document that has pages (a
	// PDF read by pdftotext ends each page with a form feed); 0 otherwise.
	Page int

	// FirstLine and LastLine are where it is, counted from 1 at the top of
	// its page, or of the document when it has no pages.
	FirstLine int
	LastLine  int
}

// Hit is a passage and how well it answers a question.
type Hit struct {
	Passage

	Score float64
}
