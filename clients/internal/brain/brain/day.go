package brain

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/brain/caldav"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/quiethours"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/routines"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The Day screen (interface 2.0, step 4): today in time order across the
 * assistant's diary, the online calendar, the reminders, the to-do items due
 * and the automatic tasks (goals that come round); the next days; the to-do
 * items; the calendars with how they stand; and the calendar writes waiting
 * for a yes.
 *
 * Only what is there is shown. The online calendar is read through CalDAV
 * at most every few minutes (onlineFresh) and the time of that reading is
 * what "updated N min ago" says; a calendar that could not be read says why.
 * Nothing here writes to a calendar: a calendar write is a tool call that
 * waits for its card like any other.
 */

// onlineFresh is how long one reading of the online calendar is shown
// before it is read again; Refresh reads it at once. onlineRetry is how long
// a reading that failed is kept (said, with nothing shown as current), so
// a server that does not answer is not waited for on every press.
const (
	onlineFresh = 5 * time.Minute
	onlineRetry = time.Minute
)

// dayAhead is how many days after today "the next days" cover.
const dayAhead = 7

// Kinds of a line of the day.
const (
	DayDiary     = "diary"     // the assistant's own diary
	DayOnline    = "online"    // the owner's online calendar
	DayReminder  = "reminder"  // a reminder it says aloud
	DayTodo      = "todo"      // a to-do item due that day
	DayAutomatic = "automatic" // an automatic task (a goal that comes round)
)

// DayItem is one line of the day.
type DayItem struct {
	Kind   string     `json:"kind"`
	At     time.Time  `json:"at"`
	Ends   *time.Time `json:"ends,omitempty"`
	AllDay bool       `json:"all_day,omitempty"`
	What   string     `json:"what"`
	Place  string     `json:"place,omitempty"`

	// ID is the row of a diary event, a reminder, a to-do item or a goal.
	ID int64 `json:"id,omitempty"`

	// List is a to-do item's list.
	List string `json:"list,omitempty"`

	// Calendar is the online calendar's name.
	Calendar string `json:"calendar,omitempty"`

	// Said is when a reminder was said, or marked done; Early is that it
	// was marked done before its time.
	Said  *time.Time `json:"said_at,omitempty"`
	Early bool       `json:"early,omitempty"`

	// Late: a to-do item due before today, a reminder still owed from
	// before today, or an automatic task that was due before today. Due is
	// when it was due.
	Late bool       `json:"late,omitempty"`
	Due  *time.Time `json:"due,omitempty"`

	// StartsItself: an automatic task that starts on its own (in the quiet
	// hours); otherwise it says it is due and its person starts it.
	StartsItself bool `json:"starts_itself,omitempty"`

	// Began: a calendar event that began before today and is still on.
	Began bool `json:"began,omitempty"`

	// Asked is a reminder another program set, by the name it gave.
	AskedBy string `json:"asked_by,omitempty"`
}

// DayCalendar is one calendar and how it stands.
type DayCalendar struct {
	// Kind is DayDiary or DayOnline.
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`

	// Adds: it reads and adds (the online calendar is never changed or
	// emptied, only added to); otherwise it reads and writes (the diary).
	Adds bool `json:"adds,omitempty"`

	// Read is when the online calendar was last read; Problem is why it
	// could not be, in its own words (shown behind Details).
	Read    *time.Time `json:"read_at,omitempty"`
	Problem string     `json:"problem,omitempty"`

	// Writes is whether writing to it asks first (WritesAsk, WritesFree,
	// WritesSome, WritesOff), the agent's own decision for its person.
	Writes string `json:"writes,omitempty"`
}

// Whether writing to a calendar asks first.
const (
	WritesAsk  = "ask"  // every write waits for a yes
	WritesFree = "free" // written without asking (Permissions)
	WritesSome = "some" // some writes without asking, some ask
	WritesOff  = "off"  // refused under Permissions

	// WritesPartOff: the writes that are allowed ask; some are refused.
	WritesPartOff = "partoff"
)

// DayView is the Day screen.
type DayView struct {
	Now       time.Time      `json:"now"`
	Today     []DayItem      `json:"today"`
	Next      []DayItem      `json:"next"`
	Todos     []store.Todo   `json:"todos"`
	Calendars []DayCalendar  `json:"calendars"`
	Waiting   []ApprovalCard `json:"waiting"`

	// OnlineSetUp: an online calendar is set up (its address is behind
	// Details, where it is changed).
	OnlineSetUp bool   `json:"online_set_up"`
	OnlineURL   string `json:"online_url,omitempty"`
	OnlineUser  string `json:"online_user,omitempty"`

	// Missing is what could not be read: which (a kind of line, said in
	// the page's language) and why (the error as it came, behind Details).
	Missing []DayMissing `json:"missing,omitempty"`
}

// DayMissing is one part of the day that could not be read.
type DayMissing struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// onlineDay is the last reading of the online calendar.
type onlineDay struct {
	mu sync.Mutex

	// gen is raised to drop the reading (ForgetOnlineReading) without
	// waiting for a reading in progress; a reading is kept for the gen it
	// began under.
	gen     atomic.Int64
	at      int64
	key     string
	from    time.Time
	read    time.Time
	name    string
	events  []store.Event
	problem string
}

func dayStart(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
}

// Day is the Day screen at now, the online calendar read again when refresh.
func (b *Brain) Day(ctx context.Context, now time.Time, refresh bool) DayView {
	today := dayStart(now)
	tomorrow := today.AddDate(0, 0, 1)
	end := today.AddDate(0, 0, 1+dayAhead)

	v := DayView{Now: now, Today: []DayItem{}, Next: []DayItem{}, Todos: []store.Todo{},
		Calendars: []DayCalendar{{Kind: DayDiary}}, Waiting: []ApprovalCard{}}

	asks := b.calendarAsks()
	v.Calendars[0].Writes = writesOf(asks, "put_in_the_diary", "change_the_diary")

	var items []DayItem

	// The assistant's own diary: what is on between today and the end,
	// an event ending at midnight belonging to the day before.
	if events, err := b.DB.WhatIsOn(today, end); err == nil {
		for _, e := range events {
			if !e.Ends.After(today) || !e.Starts.Before(end) {
				continue
			}

			ends := e.Ends.Local()
			items = append(items, DayItem{Kind: DayDiary, At: e.Starts.Local(), Ends: &ends, AllDay: e.AllDay,
				What: e.Title, Place: e.Place, ID: e.ID, Began: e.Starts.Before(today)})
		}
	} else {
		v.Missing = append(v.Missing, DayMissing{What: DayDiary, Why: err.Error()})
	}

	// The online calendar, as last read.
	cal := b.OnlineCalendar()
	if cal.Configured() {
		v.OnlineSetUp, v.OnlineURL, v.OnlineUser = true, cal.URL, cal.User

		name, events, read, problem := b.readOnline(ctx, cal, today, end, now, refresh)

		c := DayCalendar{Kind: DayOnline, Name: name, Adds: true, Problem: problem, Writes: writesOf(asks, "write_calendar")}
		if !read.IsZero() {
			c.Read = &read
		}

		v.Calendars = append(v.Calendars, c)

		for _, e := range events {
			if !e.Ends.After(today) || !e.Starts.Before(end) {
				continue
			}

			ends := e.Ends.Local()
			items = append(items, DayItem{Kind: DayOnline, At: e.Starts.Local(), Ends: &ends, AllDay: e.AllDay,
				What: e.Title, Place: e.Place, Calendar: name, Began: e.Starts.Before(today)})
		}
	}

	// The reminders: owed ones until the end of the window (owed from before
	// today on today, late), and the ones said or done today.
	if list, err := b.DB.RemindersForDay(today, tomorrow, end); err == nil {
		for _, r := range list {
			at := r.At.Local()
			item := DayItem{Kind: DayReminder, At: at, What: r.What, ID: r.ID, AskedBy: r.AskedBy}

			switch {
			case r.SaidAt != nil:
				said := r.SaidAt.Local()
				if said.Before(today) || at.Before(today) || !at.Before(tomorrow) {
					continue
				}

				item.Said, item.Early = &said, said.Before(at)
			case at.Before(today):
				due := at
				item.At, item.Late, item.Due = today, true, &due
			case !at.Before(end):
				continue
			}

			items = append(items, item)
		}
	} else {
		v.Missing = append(v.Missing, DayMissing{What: DayReminder, Why: err.Error()})
	}

	// The to-do items: all of them for the list, the dated open ones in the day.
	if list, err := b.DB.Todos("", true); err == nil {
		v.Todos = list

		for _, t := range list {
			if t.DoneAt != nil || t.Due == nil {
				continue
			}

			due := t.Due.Local()
			day := time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, now.Location())
			item := DayItem{Kind: DayTodo, At: day, AllDay: true, What: t.Text, ID: t.ID, List: t.List}

			if day.Before(today) {
				item.At, item.Late, item.Due = today, true, &day
			} else if !day.Before(end) {
				continue
			}

			items = append(items, item)
		}
	} else {
		v.Missing = append(v.Missing, DayMissing{What: DayTodo, Why: err.Error()})
	}

	// The automatic tasks that come round: when each is next due.
	if goals, err := b.DB.Goals(); err == nil {
		for _, g := range goals {
			if g.State != store.GoalActive || g.EveryDays <= 0 || g.NextDue.IsZero() {
				continue
			}

			at := g.NextDue.Local()
			item := DayItem{Kind: DayAutomatic, At: at, What: g.Name, ID: g.ID, StartsItself: g.StartsItself}

			if at.Before(today) {
				due := at
				item.At, item.Late, item.Due = today, true, &due
			} else if !at.Before(end) {
				continue
			}

			items = append(items, item)
		}
	} else {
		v.Missing = append(v.Missing, DayMissing{What: DayAutomatic, Why: err.Error()})
	}

	// And the automatic tasks set up on their own screen (routines.go): the
	// next run of each that is on, when it falls in these days.
	if list, err := b.DB.Routines(); err == nil {
		for _, r := range list {
			if !r.On {
				continue
			}

			next := r.Schedule.Next(now)

			// Due and held (for the quiet hours) counts from its own time.
			if due, ok := routines.Due(r.Schedule, r.Made, r.Handled, now); ok {
				next = due
			}

			// Heavy work held for the quiet hours runs when they open, as
			// the Automatic tasks screen says.
			if w, err := quiethours.Parse(b.QuietHours()); err == nil && r.Kind.Heavy() && w.Set() && !next.IsZero() && !w.Contains(next) {
				next = w.Opens(next)

				if next.Before(now) {
					next = w.Opens(now)
				}
			}

			if next.IsZero() || !next.Before(end) {
				continue
			}

			items = append(items, DayItem{Kind: DayAutomatic, At: next, What: r.Title, ID: r.ID, StartsItself: true})
		}
	} else {
		v.Missing = append(v.Missing, DayMissing{What: DayAutomatic, Why: err.Error()})
	}

	// In time order: whole-day things first within a day, then by the hour;
	// what began before today is on today.
	sort.SliceStable(items, func(i, j int) bool {
		x, y := items[i], items[j]
		dx, dy := dayStart(maxTime(x.At, today)), dayStart(maxTime(y.At, today))

		if !dx.Equal(dy) {
			return dx.Before(dy)
		}

		if x.AllDay != y.AllDay {
			return x.AllDay
		}

		return x.At.Before(y.At)
	})

	for _, item := range items {
		if item.At.Before(tomorrow) {
			v.Today = append(v.Today, item)
		} else {
			v.Next = append(v.Next, item)
		}
	}

	v.Waiting = b.calendarCards()

	return v
}

func maxTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}

	return a
}

/*
 * readOnline is the online calendar from today to end: the last reading
 * when it is fresh (same calendar, same first day, younger than onlineFresh
 * and not asked to refresh), otherwise read again. One reading at a time; a
 * failed reading keeps nothing old to show as if it were current, and says
 * why.
 */
func (b *Brain) readOnline(ctx context.Context, cal caldav.Calendar, from, to, now time.Time, refresh bool) (string, []store.Event, time.Time, string) {
	o := &b.dayOnline

	o.mu.Lock()
	defer o.mu.Unlock()

	key := cal.URL + "\x00" + cal.User + "\x00" + cal.Password
	gen := o.gen.Load()
	age := now.Sub(o.read)

	keep := onlineFresh
	if o.problem != "" {
		keep = onlineRetry
	}

	if !refresh && o.at == gen && o.key == key && o.from.Equal(from) && !o.read.IsZero() && age >= 0 && age < keep {
		if o.problem != "" {
			return o.name, nil, time.Time{}, o.problem
		}

		return o.name, o.events, o.read, ""
	}

	ask, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()

	name := o.name
	if o.key != key || name == "" {
		if n, err := cal.Check(ask); err == nil {
			name = n
		} else {
			name = ""
		}
	}

	events, err := cal.Events(ask, from, to)

	// read is when this reading was made, also for one that failed (kept
	// for onlineRetry); the screen is told a time only for one that worked.
	o.at, o.key, o.from, o.name, o.read = gen, key, from, name, now

	if err != nil {
		o.events, o.problem = nil, plainCalendarProblem(err)

		// Its caller gave up (the page closed): not the calendar's fault,
		// so nothing is kept and the next look asks again.
		if ctx.Err() != nil {
			o.read = time.Time{}
		}

		return o.name, nil, time.Time{}, o.problem
	}

	o.events, o.problem = events, ""

	return o.name, o.events, o.read, ""
}

// plainCalendarProblem is why the online calendar could not be read, in
// its own words: the server's refusal and the address are said as they are.
func plainCalendarProblem(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "the calendar server did not answer within 15 seconds"
	case errors.Is(err, caldav.ErrRefused):
		return caldav.ErrRefused.Error()
	}

	return strings.TrimSpace(err.Error())
}

// ForgetOnlineReading drops the last reading of the online calendar (its
// address changed or it was removed).
func (b *Brain) ForgetOnlineReading() {
	b.dayOnline.gen.Add(1)
}

// calendarCards is the waiting cards that write to a calendar.
func (b *Brain) calendarCards() []ApprovalCard {
	writes := map[string]bool{}
	for _, name := range tools.CalendarWrites {
		writes[name] = true
	}

	waiting := []ApprovalCard{}

	if cards, err := b.ApprovalCards(); err == nil {
		for _, c := range cards {
			if writes[c.Tool] {
				waiting = append(waiting, c)
			}
		}
	}

	return waiting
}

/*
 * calendarAsks is, for each calendar write that is there, the decision the
 * agent makes for its person (MayI; the level does not change it below
 * critical).
 */
func (b *Brain) calendarAsks() map[string]permits.Answer {
	out := map[string]permits.Answer{}

	for _, name := range tools.CalendarWrites {
		if b.Agent != nil && b.Agent.Registry != nil {
			if _, there := b.Agent.Registry.Get(name); !there {
				continue
			}
		}

		answer := permits.Ask
		if b.Agent != nil && b.Agent.MayI != nil {
			answer = b.Agent.MayI("", name, true, risk.Low)
		}

		out[name] = answer
	}

	return out
}

// writesOf is whether writing to one calendar asks, from its tools' answers.
func writesOf(asks map[string]permits.Answer, names ...string) string {
	seen := map[permits.Answer]bool{}

	for _, n := range names {
		if a, ok := asks[n]; ok {
			seen[a] = true
		}
	}

	switch {
	case len(seen) == 0:
		return ""
	case len(seen) > 1 && seen[permits.Allow]:
		return WritesSome
	case seen[permits.Allow]:
		return WritesFree
	case seen[permits.Ask] && seen[permits.Refuse]:
		return WritesPartOff
	case seen[permits.Ask]:
		return WritesAsk
	}

	return WritesOff
}

// DayReminderDone marks a reminder done (not said any more).
func (b *Brain) DayReminderDone(id int64, now time.Time) (store.Reminder, error) {
	return b.DB.ReminderDone(id, now)
}

/*
 * DaySnooze moves a reminder by the given time: from its own time when that
 * is still to come, otherwise from now, so "an hour later" is never in the
 * past. It is owed again, said or not.
 */
func (b *Brain) DaySnooze(id int64, by time.Duration, now time.Time) (store.Reminder, error) {
	r, err := b.DB.Reminder(id)
	if err != nil {
		return r, err
	}

	from := now
	if r.SaidAt == nil && r.At.After(now) {
		from = r.At
	}

	return b.DB.SnoozeReminder(id, from.Add(by))
}
