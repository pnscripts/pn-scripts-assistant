package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/business/approve"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * PN Scripts Assistant Business (2.0.0; brain/office.go, packages
 * internal/business/...): the office this computer is a seat of. An office
 * is a folder its people share; nothing here contacts anybody.
 *
 * One route is read by whoever may read Settings, a paired device among
 * them: GET /api/business, a few lines (is this computer in an office,
 * which, the rules its assistant follows, how many of its calls wait).
 * Everything else is under /api/business/ and is the window's and this
 * computer's alone: every post takes the window's key (fromTheWindowOnly)
 * and nothing away from this computer reaches the prefix at all
 * (madeAtThisComputerOnly), and every read takes the key too
 * (readInTheWindowOnly), because the reads carry names, the folder, the
 * log of what people's assistants did and what they asked approval for.
 *
 * No tool changes an office and none reads it: what an office allows is
 * decided by people in the window, never by a sentence in a conversation.
 */

// businessFailed says why a step was not done: the words, the fixed
// reason the page says in its own language, and the office as it is now.
func (s *Server) businessFailed(w http.ResponseWriter, err error) {
	why := seat.Why(err)

	status := http.StatusConflict

	switch why {
	case seat.BadRequest:
		status = http.StatusBadRequest
	case seat.Failed:
		status = http.StatusInternalServerError
	case seat.FolderAway, seat.FolderMoved:
		status = http.StatusServiceUnavailable
	}

	body := map[string]any{"error": err.Error(), "why": why, "office": s.brain.OfficeStatus()}

	if held := seat.HeldWhy(err); held != "" {
		body["held"] = held
	}

	if lic := seat.LicenceWhy(err); lic != "" {
		body["licence_why"] = lic
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) businessDone(w http.ResponseWriter, st seat.Status, err error) {
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	ok(w, map[string]any{"office": st})
}

// businessBody reads a small post, or says it could not be read.
func (s *Server) businessBody(w http.ResponseWriter, r *http.Request, into any, most int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, most))
	dec.DisallowUnknownFields()

	if err := dec.Decode(into); err != nil {
		s.businessFailed(w, seat.Refused(seat.BadRequest, "that request could not be read"))

		return false
	}

	return true
}

// handleBusiness is the few lines anybody who reads Settings may read.
func (s *Server) handleBusiness(w http.ResponseWriter, r *http.Request) {
	st := s.brain.OfficeStatus()

	out := map[string]any{
		"state": st.State, "applies": st.Applies, "office": st.Office, "held": st.Held, "reach": st.Reach,
		"rules": []string{}, "groups_off": []string{}, "private_only": false, "audit": false,
		"waiting_for_others": st.WaitingForOthers, "waiting_for_me": st.WaitingForMe,
	}

	if st.Applies {
		texts := []string{}
		for _, t := range st.Rules.Text {
			texts = append(texts, t.Text)
		}

		out["rules"], out["private_only"], out["audit"] = texts, st.Rules.PrivateOnly, st.Rules.Audit

		if st.Rules.GroupsOff != nil {
			out["groups_off"] = st.Rules.GroupsOff
		}
	}

	ok(w, out)
}

/*
 * withPrivacyInForce adds, to an answer that shows the person's own
 * privacy setting, the mode this computer works under now and whether
 * the office is why (2.0.0): while an office keeps its conversations on
 * its computers the two differ, and a page that showed only the setting
 * would say a hosted model may be used when none is.
 */
func (s *Server) withPrivacyInForce(out map[string]any) map[string]any {
	mode, byOffice := s.brain.PrivacyInForce()

	out["privacy_in_force"], out["privacy_by_office"] = mode, byOffice

	return out
}

// businessOptions is everything a page chooses from, and every fixed
// reason it must be able to say.
func businessOptions() map[string]any {
	groups := []string{}
	for _, e := range tools.Extras() {
		groups = append(groups, e.ID)
	}

	kinds := []string{}
	for _, k := range library.Kinds() {
		kinds = append(kinds, string(k))
	}

	return map[string]any{
		"actions": rules.Actions(),
		"roles":   []string{string(office.Admin), string(office.Approver), string(office.Member)},
		"who":     []string{office.WhoAdmin, office.WhoApprovers},
		"groups":  groups,
		"kinds":   kinds,
		"limits": map[string]any{
			"name": office.MaxName, "rule_text": office.MaxRuleText, "rule_texts": office.MaxRuleTexts,
			"approvals": office.MaxApprovals, "note": office.MaxNote, "decision_note": approve.MaxNote,
			"document_bytes": library.MaxDocument, "skill_bytes": library.MaxSkill,
			"expiry_hours": int(approve.Expiry / time.Hour),
		},
		"reasons": BusinessReasons(),
	}
}

/*
 * BusinessReasons is every fixed word a route here can give, by the field
 * it comes in: "why" (and a refused file's, a held office's "held", an
 * audit result's "why"), "licence_why", and the states of an office and
 * of its licence. The page says each in its own language, and a test
 * holds its strings to this list.
 */
func BusinessReasons() map[string][]string {
	var why []string

	for _, set := range [][]string{
		seat.ReasonKeys(), office.ReasonKeys(), library.ReasonKeys(), approve.ReasonKeys(), audit.ReasonKeys(),
	} {
		why = append(why, set...)
	}

	states := []string{}
	for _, st := range licence.States() {
		states = append(states, string(st))
	}

	return map[string][]string{
		"why":            why,
		"licence_why":    licence.ReasonKeys(),
		"licence_states": states,
		"states":         {seat.StateNone, seat.StateWaiting, seat.StateMember, seat.StateAdmin, seat.StateRemoved, seat.StateDamaged},
		"reach":          {"reachable", "away"},
		"request_states": {string(approve.Waiting), string(approve.Approved), string(approve.Refused), string(approve.Expired),
			string(seat.Released), "needed"},
	}
}

// handleBusinessOffice is the office as its page shows it.
func (s *Server) handleBusinessOffice(w http.ResponseWriter, r *http.Request) {
	s.brain.OfficeTouched()

	ok(w, map[string]any{"office": s.brain.OfficeStatus(), "options": businessOptions()})
}

// handleBusinessRefresh looks at the office folder now.
func (s *Server) handleBusinessRefresh(w http.ResponseWriter, r *http.Request) {
	s.brain.OfficeTouched()
	s.brain.OfficeRound(r.Context())

	ok(w, map[string]any{"office": s.brain.OfficeStatus()})
}

func (s *Server) handleBusinessLook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder string `json:"folder"`
	}

	if !s.businessBody(w, r, &body, 8<<10) {
		return
	}

	seen, err := s.brain.LookAtOffice(body.Folder)
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	ok(w, map[string]any{"seen": seen})
}

func (s *Server) handleBusinessStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder string `json:"folder"`
		Name   string `json:"name"`
		Key    string `json:"key"`
		MyName string `json:"my_name"`
	}

	if !s.businessBody(w, r, &body, 32<<10) {
		return
	}

	st, err := s.brain.StartOffice(body.Folder, body.Name, body.Key, body.MyName)
	s.businessDone(w, st, err)
}

func (s *Server) handleBusinessJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder      string `json:"folder"`
		MyName      string `json:"my_name"`
		Fingerprint string `json:"fingerprint"`
	}

	if !s.businessBody(w, r, &body, 8<<10) {
		return
	}

	st, err := s.brain.JoinOffice(body.Folder, body.MyName, body.Fingerprint)
	s.businessDone(w, st, err)
}

func (s *Server) handleBusinessLeave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// Closing is said by the computer that holds the office's key:
		// its leaving ends the office for everybody.
		Closing bool `json:"closing"`
	}

	if !s.businessBody(w, r, &body, 1<<10) {
		return
	}

	err := s.brain.LeaveOffice(body.Closing)
	s.businessDone(w, s.brain.OfficeStatus(), err)
}

func (s *Server) handleBusinessJoiners(w http.ResponseWriter, r *http.Request) {
	s.brain.OfficeTouched()

	joiners, refused, err := s.brain.OfficeJoiners()
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	if joiners == nil {
		joiners = []seat.Joiner{}
	}

	if refused == nil {
		refused = []office.RefusedFile{}
	}

	ok(w, map[string]any{"joiners": joiners, "refused": refused})
}

func (s *Server) handleBusinessAccept(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seat string `json:"seat"`

		// Key is the key the page showed for this request, as it was
		// listed: what the administrator compared, and the only request
		// that is accepted.
		Key       string `json:"key"`
		Role      string `json:"role"`
		Publishes bool   `json:"publishes"`
	}

	if !s.businessBody(w, r, &body, 1<<10) {
		return
	}

	if body.Role == "" {
		body.Role = string(office.Member)
	}

	st, err := s.brain.AcceptIntoOffice(body.Seat, body.Key, office.Role(body.Role), body.Publishes)
	s.businessDone(w, st, err)
}

func (s *Server) handleBusinessDecline(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seat string `json:"seat"`
	}

	if !s.businessBody(w, r, &body, 1<<10) {
		return
	}

	err := s.brain.DeclineFromOffice(body.Seat)
	s.businessDone(w, s.brain.OfficeStatus(), err)
}

func (s *Server) handleBusinessSeat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seat      string `json:"seat"`
		Role      string `json:"role"`
		Publishes *bool  `json:"publishes"`
	}

	if !s.businessBody(w, r, &body, 1<<10) {
		return
	}

	var (
		st  seat.Status
		err error
	)

	switch r.PathValue("what") {
	case "remove":
		st, err = s.brain.RemoveFromOffice(body.Seat)
	case "role":
		st, err = s.brain.SetOfficeRole(body.Seat, office.Role(body.Role))
	case "publishes":
		if body.Publishes == nil {
			err = seat.Refused(seat.BadRequest, "say whether the seat may publish")

			break
		}

		st, err = s.brain.SetOfficePublishes(body.Seat, *body.Publishes)
	default:
		err = seat.Refused(seat.BadRequest, "there is no such step for a seat")
	}

	s.businessDone(w, st, err)
}

func (s *Server) handleBusinessRename(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	if !s.businessBody(w, r, &body, 4<<10) {
		return
	}

	st, err := s.brain.RenameOffice(body.Name)
	s.businessDone(w, st, err)
}

func (s *Server) handleBusinessLicence(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}

	if !s.businessBody(w, r, &body, 32<<10) {
		return
	}

	st, err := s.brain.SetOfficeLicence(body.Key)
	s.businessDone(w, st, err)
}

/*
 * handleBusinessLicenceCheck says what a key is for, before it is used:
 * the company, the seats, the days and where it stands today. Nothing is
 * kept and nothing changes; the page shows it and asks before a renewal.
 */
func (s *Server) handleBusinessLicenceCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}

	if !s.businessBody(w, r, &body, 32<<10) {
		return
	}

	view, err := s.brain.ReadOfficeLicence(body.Key)
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	ok(w, map[string]any{"licence": view})
}

func (s *Server) handleBusinessRules(w http.ResponseWriter, r *http.Request) {
	var body office.Rules

	if !s.businessBody(w, r, &body, 512<<10) {
		return
	}

	if body.Text == nil {
		body.Text = []office.RuleText{}
	}

	if body.GroupsOff == nil {
		body.GroupsOff = []string{}
	}

	// Only groups this program has: a page out of step switches off
	// nothing nobody meant.
	for _, id := range body.GroupsOff {
		if !tools.IsExtra(id) {
			s.businessFailed(w, seat.Refused(seat.BadRequest, "there is no group of tools called %q", id))

			return
		}
	}

	st, err := s.brain.SetOfficeRules(body)
	s.businessDone(w, st, err)
}

func (s *Server) handleBusinessApprovals(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approvals []office.Approval `json:"approvals"`
	}

	if !s.businessBody(w, r, &body, 256<<10) {
		return
	}

	if body.Approvals == nil {
		body.Approvals = []office.Approval{}
	}

	st, err := s.brain.SetOfficeApprovals(body.Approvals)
	s.businessDone(w, st, err)
}

func (s *Server) handleBusinessLibrary(w http.ResponseWriter, r *http.Request) {
	s.brain.OfficeTouched()

	items, refused, err := s.brain.OfficeLibrary()
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	if items == nil {
		items = []seat.Item{}
	}

	if refused == nil {
		refused = []library.Refused{}
	}

	ok(w, map[string]any{"items": items, "refused": refused, "may_publish": s.brain.Office.MayPublish()})
}

/*
 * handleBusinessPublish adds one thing to the shared library: a document
 * or a skill by the full path of one file the person chose, or a skill by
 * its name and text. Never a folder, and never what a model named: the
 * route is the window's.
 */
func (s *Server) handleBusinessPublish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
		Path string `json:"path"`
		Name string `json:"name"`
		Text string `json:"text"`
	}

	if !s.businessBody(w, r, &body, 6<<20) {
		return
	}

	var (
		entry library.Entry
		err   error
	)

	switch {
	case body.Kind == string(library.Skill) && body.Path == "" && body.Text != "":
		entry, err = s.brain.PublishSkillToOffice(body.Name, body.Text)
	case (body.Kind == string(library.Skill) || body.Kind == string(library.Document)) && body.Path != "" && body.Text == "":
		entry, err = s.brain.PublishToOffice(library.Kind(body.Kind), body.Path)
	default:
		err = seat.Refused(seat.BadRequest, "publish a document by its path, or a skill by its path or by its name and text")
	}

	if err != nil {
		s.businessFailed(w, err)

		return
	}

	ok(w, map[string]any{"entry": entry})
}

func (s *Server) handleBusinessUnpublish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}

	if !s.businessBody(w, r, &body, 1<<10) {
		return
	}

	if err := s.brain.RemoveFromOfficeLibrary(body.ID); err != nil {
		s.businessFailed(w, err)

		return
	}

	ok(w, map[string]any{"removed": body.ID})
}

// businessMine is one call of this computer that waits for the office.
type businessMine struct {
	Invocation int64     `json:"invocation"`
	Request    string    `json:"request"`
	Tool       string    `json:"tool"`
	Summary    string    `json:"summary"`
	WaitsFor   string    `json:"waits_for"`
	Waits      any       `json:"waits"`
	Asked      time.Time `json:"asked"`
	Until      time.Time `json:"until"`
	Written    bool      `json:"written"`

	// Cut is how many characters of the line are not shown; Lead and
	// LeadBG the program's fixed sentence the line begins with, in English
	// (as written) and in Bulgarian, for the page to say in its language.
	Cut    int    `json:"cut,omitempty"`
	Mark   string `json:"mark,omitempty"`
	Lead   string `json:"lead,omitempty"`
	LeadBG string `json:"lead_bg,omitempty"`
}

// cutMarkOf is the mark a cut line ends in, as it was written: the page
// takes exactly that off the end and says it in its own language.
func cutMarkOf(n int) string {
	if n <= 0 {
		return ""
	}

	return approve.CutMark(n)
}

// businessAsked is a request of somebody else, with the same fixed
// sentence in both languages.
type businessAsked struct {
	seat.Asked

	Mark   string `json:"mark,omitempty"`
	Lead   string `json:"lead,omitempty"`
	LeadBG string `json:"lead_bg,omitempty"`
}

// handleBusinessRequests is what waits: the requests of others this seat
// may decide, and this computer's own calls that wait for somebody.
func (s *Server) handleBusinessRequests(w http.ResponseWriter, r *http.Request) {
	s.brain.OfficeTouched()

	mine := []businessMine{}

	for _, h := range s.brain.Office.HeldAll() {
		lead, leadBG := s.brain.OfficeAskLead(h.Request.Tool, h.Request.Summary)

		mine = append(mine, businessMine{
			Invocation: h.Invocation, Request: h.Request.ID, Tool: h.Request.Tool, Summary: h.Request.Summary,
			WaitsFor: seat.WaitsFor(h.Waits), Waits: h.Waits, Asked: h.Request.Asked,
			Until: h.Request.Asked.Add(approve.Expiry), Written: h.Written,
			Cut: h.Request.Cut, Mark: cutMarkOf(h.Request.Cut), Lead: lead, LeadBG: leadBG,
		})
	}

	out := map[string]any{"for_me": []businessAsked{}, "mine": mine, "ended": s.brain.OfficeEndedRequests(20)}

	forMe, err := s.brain.OfficeWaitingForMe()

	switch {
	case err == nil && forMe != nil:
		asked := make([]businessAsked, 0, len(forMe))

		for _, r := range forMe {
			lead, leadBG := s.brain.OfficeAskLead(r.Tool, r.Summary)

			asked = append(asked, businessAsked{Asked: r, Mark: cutMarkOf(r.Cut), Lead: lead, LeadBG: leadBG})
		}

		out["for_me"] = asked
	case err != nil:
		// The page still shows this computer's own, and why the rest is
		// not there (the folder is away, the office is held).
		out["why"] = seat.Why(err)

		if held := seat.HeldWhy(err); held != "" {
			out["held"] = held
		}
	}

	ok(w, out)
}

func (s *Server) handleBusinessDecide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   string `json:"id"`
		Yes  *bool  `json:"yes"`
		Note string `json:"note"`
	}

	if !s.businessBody(w, r, &body, 8<<10) {
		return
	}

	if body.Yes == nil {
		s.businessFailed(w, seat.Refused(seat.BadRequest, "say yes or no"))

		return
	}

	decision, err := s.brain.DecideOfficeRequest(body.ID, *body.Yes, body.Note)
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	ok(w, map[string]any{"decision": decision})
}

// businessLogFilter reads which seat and which days a log is asked for.
func businessLogFilter(r *http.Request) seat.LogFilter {
	q := r.URL.Query()

	return seat.LogFilter{
		Seat: strings.TrimSpace(q.Get("seat")), First: strings.TrimSpace(q.Get("from")),
		Last: strings.TrimSpace(q.Get("to")), Place: time.Local,
	}
}

func (s *Server) handleBusinessAudit(w http.ResponseWriter, r *http.Request) {
	s.brain.OfficeTouched()

	logs, err := s.brain.OfficeLogs(businessLogFilter(r))
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	if logs == nil {
		logs = []seat.SeatLog{}
	}

	// A tool's line is the program's own sentence, written in English: the
	// same sentence in Bulgarian goes beside the logs, by its English.
	said := map[string]string{}

	for i := range logs {
		if logs[i].Lines == nil {
			logs[i].Lines = []audit.Line{}
		}

		for _, l := range logs[i].Lines {
			if l.Kind != audit.Tool {
				continue
			}

			if bg := brain.OfficeLogLineBG(l.What, l.Summary); bg != "" {
				said[l.Summary] = bg
			}
		}
	}

	ok(w, map[string]any{"logs": logs, "said_bg": said})
}

// handleBusinessAuditExport sends the same as a file: a table in English
// or Bulgarian that a spreadsheet opens.
func (s *Server) handleBusinessAuditExport(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang != "bg" {
		lang = "en"
	}

	// Read first, so a refusal is an answer and not half a file.
	filter := businessLogFilter(r)

	if _, err := s.brain.OfficeLogs(filter); err != nil {
		s.businessFailed(w, err)

		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="office-log-`+time.Now().Format("2006-01-02")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")

	_ = s.brain.OfficeLogsCSV(w, filter, lang)
}

/*
 * handleBusinessAuditSave writes the same table into the person's
 * documents folder and answers where it is: what "Export CSV" presses in
 * the assistant's own window, which cannot save a file a page hands it.
 */
func (s *Server) handleBusinessAuditSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seat string `json:"seat"`
		From string `json:"from"`
		To   string `json:"to"`
		Lang string `json:"lang"`
	}

	if !s.businessBody(w, r, &body, 1<<10) {
		return
	}

	if body.Lang != "bg" {
		body.Lang = "en"
	}

	saved, err := s.brain.SaveOfficeLog(seat.LogFilter{
		Seat: strings.TrimSpace(body.Seat), First: strings.TrimSpace(body.From),
		Last: strings.TrimSpace(body.To), Place: time.Local,
	}, body.Lang, time.Now())
	if err != nil {
		s.businessFailed(w, err)

		return
	}

	ok(w, map[string]any{"saved": saved})
}
