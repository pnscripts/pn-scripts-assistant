// Package learning is how the brain gets better over time.
//
// Three stages, kept deliberately separate, carried over from the .ai/
// knowledge-promotion system in the owner's own Laravel project:
//
//	Extractor  reads an exchange and proposes at most one durable fact
//	Validator  decides whether that proposal can be trusted
//	Curator    turns trusted proposals into permanent knowledge, once each
//
// The separation is the point. A single "learn from this" step would let a
// small local model write its own guesses straight into long-term memory, and
// nothing downstream could tell an observation apart from an invention.
// Quarantine makes that distinction structural rather than hoped for.
package learning

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"pn-scripts-assistant/internal/account"
	"regexp"
	"slices"
	"strings"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
)

// Status values a lesson moves through.
const (
	StatusProposed  = "proposed"  // needs a human; nothing here can verify it
	StatusValidated = "validated" // checked against reality, awaiting promotion
	StatusPromoted  = "promoted"  // now durable knowledge
	StatusRejected  = "rejected"  // false, or already known
)

// Confidence levels the extractor may report.
var validConfidence = map[string]bool{
	"low": true, "medium": true, "high": true, "very-high": true,
}

// Extractor proposes at most one durable fact from an exchange.
type Extractor struct {
	Provider llm.Provider
	Owner    string
	Name     string
}

// Prompt is the instruction given to the model.
//
// It asks for nothing more than once sentence, and explicitly says that finding
// nothing is the common case — without that, a model asked to extract a fact
// will always produce one.
func (e Extractor) Prompt(transcript string) string {
	owner := e.Owner
	if owner == "" {
		owner = "the owner"
	}

	return fmt.Sprintf(`You are the Extractor stage of a personal knowledge-capture pipeline.
Read the exchange below and look for a durable, reusable fact about
%s — their projects, tools, preferences, or a correction they made.

Record nothing about the assistant. Not its name, not what it can do,
not how it should behave, not its instructions. Those come from its
configuration and are already known; storing them back as discoveries
fills memory with a description of itself and crowds out the user.

Record nothing that is merely restating this conversation. A durable
fact is still true next week, in a different conversation.

Respond with strict JSON:
{"lesson": "<one sentence about %s>", "confidence": "low"|"medium"|"high"}
If there is nothing worth remembering — which is the common case —
respond with exactly: {"lesson": null}
Respond with JSON only, no other text.

Exchange:
%s`, owner, owner, transcript)
}

// Proposal is what the extractor found, if anything.
type Proposal struct {
	Lesson     string `json:"lesson"`
	Confidence string `json:"confidence"`
}

// Extract asks the model for a fact worth keeping.
//
// Returns nil when there is nothing — which is the common and correct answer.
func (e Extractor) Extract(ctx context.Context, transcript string) (*Proposal, error) {
	resp, err := e.Provider.Chat(ctx, llm.Request{
		Messages: []llm.Message{{Role: llm.RoleUser, Content: e.Prompt(transcript)}},
	})
	if err != nil {
		return nil, fmt.Errorf("extractor call failed: %w", err)
	}

	var p Proposal

	if err := json.Unmarshal([]byte(stripCodeFence(resp.Content)), &p); err != nil {
		// A model that did not answer in JSON has not found anything usable.
		// This is common with small models and is not worth an error.
		return nil, nil
	}

	p.Lesson = strings.TrimSpace(p.Lesson)

	if p.Lesson == "" || strings.EqualFold(p.Lesson, "null") {
		return nil, nil
	}

	// The prompt asks the model not to describe itself; this makes sure of it.
	if IsAboutTheAssistant(p.Lesson, e.Name, e.Owner) {
		return nil, nil
	}

	// And not to restate the conversation. A bare path is what that looks like
	// in practice: the model handing back the answer it just gave.
	if IsNotAFact(p.Lesson) {
		return nil, nil
	}

	if !validConfidence[p.Confidence] {
		p.Confidence = "low"
	}

	return &p, nil
}

// Validator decides whether a quarantined lesson is trustworthy.
//
// The distinction that matters is how the claim was obtained. A filesystem
// observation ("this project exists at this path") can be re-checked against
// reality, so this genuinely validates it — if the directory has since been
// deleted or moved, the lesson is rejected rather than promoted into permanent
// knowledge. A chat-derived lesson is an inference a language model made about
// what the owner meant, and nothing here can verify that, so it stays
// quarantined until a person approves it.
type Validator struct{}

// StatusFor returns the status a lesson should take.
func (v Validator) StatusFor(source string) string {
	// A browser observation has no path of its own — the evidence is the
	// history database it was read from. It is still an observation rather than
	// an inference, so it does not belong in a queue asking a person to confirm
	// what a file plainly said. Staleness is handled the same way it is for
	// projects: by scanning again.
	if strings.HasPrefix(source, "browser:") {
		if len(BrowserProfiles(homeDir())) == 0 {
			return StatusRejected
		}

		return StatusValidated
	}

	path, ok := observedPath(source)
	if !ok {
		return StatusProposed
	}

	if _, err := os.Stat(path); err != nil {
		return StatusRejected
	}

	return StatusValidated
}

// IsMachineVerifiable reports whether a claim can be checked without a person.
func (Validator) IsMachineVerifiable(source string) bool {
	if strings.HasPrefix(source, "browser:") {
		return true
	}

	_, ok := observedPath(source)

	return ok
}

// homeDir is separated so the Validator stays testable without a real home.
func homeDir() string {
	home, err := account.Home()
	if err != nil {
		return ""
	}

	return home
}

// observedPath extracts the path a scanner recorded, if this lesson came from
// one. The prefix is how a filesystem observation is distinguished from a model
// inference, so it is the whole basis for trusting the claim.
func observedPath(source string) (string, bool) {
	for _, prefix := range []string{"project:", "document:"} {
		if strings.HasPrefix(source, prefix) {
			return Resolve(strings.TrimPrefix(source, prefix)), true
		}
	}

	// What a document in the brain's own knowledge folder says. See
	// OwnKnowledge.
	if rest, ok := strings.CutPrefix(source, "reading:"); ok && ownKnowledge(rest) {
		return Resolve(rest), true
	}

	return "", false
}

/*
 * NotOwnKnowledge are the folders inside the knowledge folder that hold other
 * people's writing: the built-in skill pack (places.PackSkillsFolder) and the
 * copies of imported agent skills (skills.KnowledgeSkills), which may come
 * from anywhere on the disk or from a download. They are skills, not
 * memories, and what they say is not trusted as the brain's own.
 */
var NotOwnKnowledge = []string{"pack-skills/", "skills/"}

// ownKnowledge reports whether a remembered path is the brain's own knowledge:
// inside the knowledge folder once cleaned (so "../" cannot climb out of it),
// and not in one of the folders of other people's writing.
func ownKnowledge(remembered string) bool {
	rest, ok := strings.CutPrefix(remembered, BrainPrefix)
	if !ok {
		return false
	}

	clean := path.Clean("/" + strings.ReplaceAll(rest, "\\", "/"))

	inside, ok := strings.CutPrefix(clean, "/"+strings.TrimPrefix(OwnKnowledge, BrainPrefix))
	if !ok || inside == "" {
		return false
	}

	for _, theirs := range NotOwnKnowledge {
		if strings.HasPrefix(inside, theirs) {
			return false
		}
	}

	return true
}

/*
 * OwnKnowledge is the brain's knowledge folder as its sources are written
 * (places.KnowledgeFolder, relative to the brain).
 *
 * What a document says waits for a person, because a document on a disk may be
 * anybody's writing and "the file says so" is not "this is true about you".
 * The knowledge folder is the exception: it holds the guides the program
 * carries and what its owner put there on purpose for it to know. Sending
 * that to the review queue filled the queue with the program's own guides on
 * the first day, and a full queue stops all reading, of every drive.
 */
const OwnKnowledge = BrainPrefix + "knowledge/"

// DuplicateThreshold is the cosine similarity above which two facts are treated
// as the same thing.
//
// Only near enough to be compared word by word (sameWords): one sentence with
// two prices is far above it.
//
// Deliberately strict. Wrongly merging two distinct facts loses knowledge
// permanently, while a near-duplicate slipping through is merely noise a person
// can tidy up later.
const DuplicateThreshold = 0.95

// Curator turns validated lessons into durable knowledge, and refuses to store
// the same fact twice.
//
// Deduplication is semantic rather than exact-match, because the same fact
// genuinely arrives in different words: several projects are mirrored between
// the external drive and the home directory, and a chat lesson can restate
// something already known.
type Curator struct {
	DB       *store.DB
	Embedder llm.Embedder

	// Hold, when set, is taken for as long as a vector is asked for and
	// stored; the function it returns lets go (see Brain.holdTheMemory).
	Hold func() func()

	// Lent, when set, is whether what a place says is here only for as long
	// as somebody else shares it (the documents of an office).
	Lent func(source string) bool
}

// Promote stores a lesson as a fact, unless the brain already knows it.
//
// Returns the new fact's id, or 0 when it was not kept: see PromoteFor.
func (c Curator) Promote(ctx context.Context, lesson store.Lesson) (int64, error) {
	p, err := c.PromoteFor(ctx, lesson)

	return p.ID, err
}

// Why a lesson was not kept, when it was not.
const (
	// NotKeptKnown: memory already holds it.
	NotKeptKnown = "duplicate"

	// NotKeptNoLongerSaid: a line of an older reading of a document that
	// the newest reading no longer says.
	NotKeptNoLongerSaid = "no_longer_said"

	// NotKeptCorrected: wording its person corrected or forgot there.
	NotKeptCorrected = "corrected"
)

// Promotion is what became of a lesson: the fact it made, or why none.
type Promotion struct {
	ID      int64
	NotKept string
}

// PromoteFor is Promote, saying why a lesson was not kept.
func (c Curator) PromoteFor(ctx context.Context, lesson store.Lesson) (Promotion, error) {
	// From the question to the stored vector in one hold, so the memory
	// does not change its model in between.
	if c.Hold != nil {
		defer c.Hold()()
	}

	vec, err := c.Embedder.Embed(ctx, lesson.Content)
	if err != nil {
		return Promotion{}, fmt.Errorf("embedding lesson %d: %w", lesson.ID, err)
	}

	/*
	 * What this place used to say, before this reading of it.
	 *
	 * A document read in March and rewritten in June left both readings in
	 * memory, equally confident, and the answer depended on which happened to
	 * be worded more like the question, so what the June reading no longer
	 * says is retired the moment it arrives. What it still says stays, with
	 * its history; the other lines of the same reading stay too (they used to
	 * retire each other, so a document was remembered as its last line), and
	 * so does a correction of a line the document still says.
	 *
	 * Only for a place: a file, a project, a website. A lesson from a
	 * conversation has no source, and two things somebody said in different
	 * weeks are two things they said rather than a correction — deciding
	 * otherwise would need a model, and would be it deciding which of their
	 * own statements they no longer mean.
	 */
	var again *reading

	if lesson.Source != "" {
		again, err = c.readingOf(lesson)
		if err != nil {
			return Promotion{}, err
		}

		// A line of an older reading, said yes to after a newer one: kept
		// only if the newer reading still says it.
		if again.stale {
			return Promotion{NotKept: NotKeptNoLongerSaid}, c.DB.SetLessonStatus(lesson.ID, StatusRejected)
		}

		/*
		 * Not the words its person corrected or forgot. A reading that says
		 * again what its person said was wrong, or asked to forget, is that
		 * wording coming back, and is not kept, whether or not the
		 * correction is still believed. Memory screen, 06.12.2026.
		 */
		for _, was := range again.refused {
			if sameLine(lesson.Source, was, lesson.Content) {
				if err := again.apply(c.DB, 0); err != nil {
					return Promotion{}, err
				}

				return Promotion{NotKept: NotKeptCorrected}, c.DB.SetLessonStatus(lesson.ID, StatusRejected)
			}
		}
	}

	/*
	 * Everything that near, because some of it does not count: what this
	 * reading retires is not what it duplicates, and what is lent does not
	 * stand in for what is one's own, nor the other way round: either can go
	 * without the other. The own copy of a document of the office was turned
	 * away as known, and with the office both were gone (fifth review,
	 * 27.12.2026); the office's line was, and with the own copy both were
	 * (sixth, 28.12.2026).
	 */
	nearest, err := c.DB.Search(vec, 0, DuplicateThreshold)
	if err != nil {
		return Promotion{}, err
	}

	for _, n := range nearest {
		// Alike is not yet the same: see sameWords.
		if !itsOwnSentence(lesson.Content) && !sameWords(n.Content, lesson.Content) {
			continue
		}

		if again.retires(n.ID) || c.Lent != nil && c.Lent(n.Source) != c.Lent(lesson.Source) {
			continue
		}

		if err := again.apply(c.DB, 0); err != nil {
			return Promotion{}, err
		}

		return Promotion{NotKept: NotKeptKnown}, c.DB.TurnAway(lesson.ID, n.ID)
	}

	id, err := c.DB.PromoteLesson(lesson.ID, categoryFor(lesson.Source), lesson.Content, vec)
	if err != nil {
		return Promotion{}, err
	}

	if err := again.apply(c.DB, id); err != nil {
		return Promotion{ID: id}, err
	}

	return Promotion{ID: id}, c.DB.SetLessonStatus(lesson.ID, StatusPromoted)
}

// reading is what one lesson's reading of its place changes in memory.
type reading struct {
	source string
	number int64
	stale  bool

	// keep is what earlier readings said that this one still says, retire
	// what it no longer says.
	keep, retire []store.ReadingFact

	// refused is the place's wordings its person corrected or forgot.
	refused []string
}

// NoLongerSaid is whether a line is one of an older reading of a document
// that its newest reading does not say.
func (c Curator) NoLongerSaid(lesson store.Lesson) bool {
	if !strings.HasPrefix(lesson.Source, "reading:") {
		return false
	}

	r, err := c.readingOf(lesson)

	return err == nil && r.stale
}

func (c Curator) readingOf(lesson store.Lesson) (*reading, error) {
	r := &reading{source: lesson.Source}

	var err error

	if r.number, err = c.DB.ReadingOf(lesson.ID); err != nil {
		return nil, err
	}

	newest, err := c.DB.NewestReading(lesson.Source)
	if err != nil {
		return nil, err
	}

	/*
	 * Only a document's reading is compared word for word with a newer
	 * one: it says the same line in the same words each time. A web page's
	 * lines are worded by a model and never come out the same twice.
	 */
	if newest > r.number && strings.HasPrefix(lesson.Source, "reading:") {
		said, err := c.DB.SaidInReading(lesson.Source, newest)
		if err != nil {
			return nil, err
		}

		r.stale = !saidIn(said, lesson.Content)

		if r.stale {
			return r, nil
		}

		// Still said: what the newest reading says is what memory follows.
		r.number = newest
	}

	corrected, err := c.DB.CorrectedWordings(lesson.Source)
	if err != nil {
		return nil, err
	}

	forgotten, err := c.DB.ForgottenWordings(lesson.Source)
	if err != nil {
		return nil, err
	}

	r.refused = append(corrected, forgotten...)

	said, err := c.DB.SaidInReading(lesson.Source, r.number)
	if err != nil {
		return nil, err
	}

	before, err := c.DB.FactsBeforeReading(lesson.Source, r.number)
	if err != nil {
		return nil, err
	}

	for _, f := range before {
		if f.Said != "" && (saidIn(said, f.Said) || f.Source != lesson.Source && saidOn(lesson.Source, said, f.Said)) {
			r.keep = append(r.keep, f)
		} else {
			r.retire = append(r.retire, f)
		}
	}

	return r, nil
}

func saidIn(said []string, line string) bool {
	for _, s := range said {
		if sameSaid(s, line) {
			return true
		}
	}

	return false
}

// lastModified ends the line about a file or a project.
var lastModified = regexp.MustCompile(`, last modified \d{4}-\d{2}-\d{2}\.$`)

/*
 * sameLine compares two lines of one place. The line about a file ends with
 * the day it was last written, and is the same line on another day: what its
 * person corrected or forgot of it was not the day. Without that, a file
 * saved again, or a copy the office sent again, undid the correction.
 */
func sameLine(source, a, b string) bool {
	if strings.HasPrefix(source, "document:") {
		a, b = lastModified.ReplaceAllString(a, "."), lastModified.ReplaceAllString(b, ".")
	}

	return sameSaid(a, b)
}

func saidOn(source string, said []string, line string) bool {
	return slices.ContainsFunc(said, func(s string) bool { return sameLine(source, s, line) })
}

func (r *reading) retires(id int64) bool {
	if r == nil {
		return false
	}

	for _, f := range r.retire {
		if f.ID == id {
			return true
		}
	}

	return false
}

// apply carries what this reading still says and retires the rest: behind
// the fact it made (by), or on its own when it made none.
func (r *reading) apply(db *store.DB, by int64) error {
	if r == nil {
		return nil
	}

	for _, f := range r.keep {
		if err := db.CarryToReading(f.ID, r.number); err != nil {
			return err
		}
	}

	why := store.ReadAgainWhy + plainSource(r.source)

	for _, f := range r.retire {
		var err error

		if by != 0 {
			err = db.Supersede(f.ID, by, why)
		} else {
			err = db.Retire(f.ID, why)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

// plainSource is where something came from, without the prefix the scanner
// uses to tell one kind of place from another.
func plainSource(source string) string {
	for _, prefix := range []string{"project:", "document:", "reading:", "browser:"} {
		if rest, found := strings.CutPrefix(source, prefix); found {
			return Resolve(rest)
		}
	}

	return source
}

func categoryFor(source string) string {
	switch {
	case strings.HasPrefix(source, "project:"):
		return "project"
	// What a document says is as much a document as its listing. Before the
	// knowledge folder's readings were trusted, they only became memories
	// through a person, and were filed as conversation.
	case strings.HasPrefix(source, "document:"), strings.HasPrefix(source, "reading:"):
		return "document"
	case strings.HasPrefix(source, "browser:"):
		return "website"
	default:
		return "conversation"
	}
}
