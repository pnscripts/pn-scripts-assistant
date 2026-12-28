package notdone

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

/*
 * A command that ended with a code.
 *
 * The code may be the answer itself ("no, it is not running"), and which
 * programs answer so is not known here: there is no list of them. So a code
 * is told as one plain fact, and only under an answer that says a thing was
 * done which no record of the turn accounts for. Each claim is held against
 * its own record: a file that was copied does not make a site deployed.
 */

// ended names the commands that ended with a code, and says no more of it.
func ended(deeds []Deed, bg bool) string {
	var out []string

	for _, d := range deeds {
		if d.Code == "" {
			continue
		}

		line := d.Line
		if line == "" {
			line = d.What
		}

		one := "`" + strings.ReplaceAll(short(line), "`", "'") + "`" + pick([2]string{" ended with code ", " приключи с код "}, bg) + d.Code + "."
		if !slices.Contains(out, one) {
			out = append(out, one)
		}
	}

	return strings.Join(out[:min(len(out), 3)], " ")
}

// Contradicted is what to tell of the commands that ended badly and may only
// have asked, under an answer that says something was done.
func Contradicted(t Turn) string {
	var bad []Deed

	for _, d := range t.Deeds {
		if d.Code != "" || d.Kind == Ran && d.Quiet && d.Outcome == Failed {
			bad = append(bad, d)
		}
	}

	if len(bad) == 0 || wantsWords(t.Asked) {
		return ""
	}

	tell := make([]bool, len(bad))

	for _, c := range claimsIn(ownVoice(t.Reply, writing(t.Asked), true), looksUp(t.Asked)) {
		c.unaccounted(t.Deeds, bad, tell)
	}

	var (
		bg     = Bulgarian(t.Asked, t.Reply)
		coded  []Deed
		failed []string
	)

	for i, d := range bad {
		switch {
		case !tell[i]:
		case d.Code != "":
			coded = append(coded, d)
		default:
			failed = append(failed, d.item(bad, bg))
		}
	}

	out := ended(coded, bg)
	if len(failed) > 0 {
		out += " " + pick(said[Ran][1], bg) + ": " + strings.Join(failed[:min(len(failed), 3)], "; ") + "."
	}

	return strings.TrimSpace(out)
}

// claim is one thing an answer says was done: of a kind, or a work.
type claim struct {
	kind Kind
	work *work
}

// unaccounted marks the commands a claim may be about, when nothing that was
// done, or that the account tells already, accounts for it.
func (c claim) unaccounted(deeds, bad []Deed, tell []bool) {
	broad := false

	for _, d := range deeds {
		if d.Code != "" || d.Kind == Ran && d.Quiet && (d.Outcome == Failed || !d.Opaque && !d.Unseen && len(d.May) == 0) {
			continue
		}

		if c.by(d) {
			return
		}

		// A script that ended well, or another tool, may have done it; and
		// "changed" can be any of them.
		broad = broad || d.Outcome == Done && (d.Kind != Ran || d.Opaque || d.Unseen || c.work != nil && c.work.any)
	}

	own := slices.ContainsFunc(bad, c.by)
	if !own && broad {
		return
	}

	for i, d := range bad {
		tell[i] = tell[i] || !own || c.by(d)
	}
}

// by reports a deed that is by its words of the sort a claim names.
func (c claim) by(d Deed) bool {
	if c.work == nil {
		return d.may(c.kind) || d.Kind != Ran && slices.Contains(settles[c.kind], d.Kind)
	}

	for _, w := range strings.FieldsFunc(strings.ToLower(d.Line+" "+d.What), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		for _, by := range c.work.by {
			if w == by || len(by) > 4 && strings.Contains(w, by) {
				return true
			}
		}
	}

	return false
}

// work is what a command does that is no kind of deed here: the words an
// answer has for it, and the words commands that do it are known by.
type work struct {
	said *regexp.Regexp
	by   []string
	any  bool // may be the work of any command
}

func aWork(said, by string) *work {
	return &work{said: re(` (?:` + said + `) `), by: strings.Fields(by)}
}

var works = []*work{
	aWork(`copied|копирах|копиран[аои]?`, `cp copy scp xcopy robocopy rsync`),
	aWork(`moved|renamed|преместих|преименувах`, `mv move ren rename`),
	aWork(`(?:re|un)?installed|инсталирах|преинсталирах|деинсталирах|инсталиран[аои]?`, `install setup add remove apt dnf yum brew dpkg pacman pip winget choco snap`),
	aWork(`(?:re)?built|(?:re)?compiled|компилирах|компилиран[аои]?`, `build compile make cmake gcc cargo gradle mvn`),
	aWork(`(?:re)?deployed|published|uploaded|публикувах|публикуван[аои]?|качих|качен[аои]?`, `deploy publish push release upload rsync scp ship`),
	aWork(`pushed`, `push`), aWork(`pulled`, `pull`), aWork(`committed`, `commit`), aWork(`merged`, `merge`),
	aWork(`(?:re)?started|stopped|enabled|disabled|стартирах|рестартирах|рестартиран[аои]?|спрях|пуснах`,
		`start restart stop enable disable reload kill pkill killall taskkill up down serve run`),
	aWork(`converted|конвертирах|конвертиран[аои]?`, `convert ffmpeg magick pandoc soffice libreoffice`),
	aWork(`downloaded|изтеглих`, `download wget curl clone fetch pull`),
	aWork(`extracted|разархивирах`, `extract unzip tar 7z gunzip unrar`),
	{said: re(` (?:updated|upgraded|configured|changed|fixed|обнових|обновен[аои]?|поправих|настроих|промених|done|успешно|successfully|готово|свърших|свършено) `),
		by: []string{"update", "upgrade", "config", "configure", "fix"}, any: true},
}

const workVerbs = `(?:re)?(?:installed|uninstalled|updated|upgraded|built|compiled|deployed|published|pushed|pulled|started|stopped|` +
	`enabled|disabled|copied|moved|renamed|converted|downloaded|uploaded|configured|committed|merged|extracted|changed|fixed)`

var (
	workedMine = []*regexp.Regexp{
		re(from + `(?:` + have + `|` + past + `)` + workVerbs + ` (?:it|them|this|that|the|your|an?|all|both|[^ ]+\.[a-z0-9]{2,4}) `),
		re(bgNo + `(?:инсталирах|преинсталирах|деинсталирах|обнових|компилирах|стартирах|рестартирах|спрях|пуснах|копирах|преместих|преименувах|изтеглих|качих|` +
			`публикувах|конвертирах|поправих|настроих|разархивирах|промених) `),
	}
	workedItself = []*regexp.Regexp{
		re(from + `(?:the |your |it |[^ ]+ ){1,4}?(?:has been|have been|was|were|is|are) (?:now |just )*(?:successfully |(?:re)?(?:installed|updated|upgraded|built|compiled|deployed|published|restarted|copied|converted|uploaded) )`),
		re(` (?:е|са|беше|бяха) (?:вече )*(?:успешно |(?:инсталиран|обновен|компилиран|рестартиран|копиран|конвертиран|публикуван|качен)[аои]? )`),
	}

	// "I've copied the file and deployed the site": the second has no "I".
	workedToo = re(`(?: and| ,) (?:then |also )*` + workVerbs + ` (?:it|them|the|your|an?) `)

	// An answer that is this and nothing else.
	onlyDone = re(`^ (?:done|all done|it's done|готово|готово е|свършено) (?:[.!] )*$`)
)

// claimsIn is every deed an answer says was done; see claims for lookup.
func claimsIn(voice string, lookup bool) []claim {
	var out []claim

	for _, k := range claimable {
		if claims(k, voice, lookup) {
			out = append(out, claim{kind: k})
		}
	}

	said := foundIn(Ran, voice, workedMine, false)

	if !lookup {
		said = append(said, foundIn(Ran, voice, workedItself, false)...)

		if p := plain(voice); onlyDone.MatchString(p) {
			said = append(said, p)
		}
	}

	if len(said) > 0 {
		for _, s := range sentences(voice) {
			said = append(said, workedToo.FindAllString(plain(s), -1)...)
		}
	}

	for _, s := range said {
		for _, w := range works {
			if w.said.MatchString(s) {
				out = append(out, claim{work: w})

				break
			}
		}
	}

	return out
}
