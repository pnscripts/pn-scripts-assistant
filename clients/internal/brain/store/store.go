// Package store is the brain's memory on disk.
//
// It is SQLite, opened through a pure-Go driver so the finished binary needs no
// C toolchain, no system libraries and no database server. That last point is
// the whole reason this package exists: everything the brain knows lives in one
// SQLite file inside its own folder, opened directly by the program. There is
// no database server, no container, and nothing to start first — a personal
// assistant that cannot begin without another stack running is not one.
//
// Vectors are kept as raw float32 blobs rather than a vector extension.
// Similarity is then computed in Go over the rows. That is a linear scan, and
// it is the right trade at this size: 79 facts is 240KB of vectors and the scan
// costs well under a millisecond, while an index would add a dependency, a
// build step and a failure mode. See Search for where that stops being true.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	_ "modernc.org/sqlite"

	"pn-scripts-assistant/internal/brain/vault"

	"pn-scripts-assistant/internal/account"
)

/*
 * DB wraps the connection with the brain's own queries.
 *
 * The pool is held behind a pointer that can be swapped rather than as a plain
 * field, so the database can be pointed at the file that is there now without
 * restarting the program. That is not a nicety: this brain lives on a drive
 * that gets unplugged, and an open SQLite connection keeps writing to the
 * inode it opened, not to the path. When the drive comes back the file at the
 * path is a different object from the one the connection is holding, and
 * carrying on means half the writes go to a file nobody will ever read again
 * while the other half go to the real one. See Reopen.
 */
type DB struct {
	pool atomic.Pointer[sql.DB]

	// Where it was opened from, so it can be opened again.
	path string

	// opened is the file at path when it was opened (a placed): a drive
	// that left and came back before anyone noticed puts another file at
	// path, and the open one is then on nothing (Settle).
	opened atomic.Value

	// held is the newest line of the journal the brain's file was seen to
	// hold after a flush (a heldLine, set by Settle): a file at the place
	// without it is not the brain as it was left (Reopen).
	held atomic.Value

	// confirmed is the newest generation seen flushed onto the drive in
	// this run (identity.go).
	confirmed atomic.Int64

	// key seals what is personal in it (sealed.go), or nil.
	key *vault.Key

	// actions holds the list of actions still while one is added or taken
	// away (actions.go): their names are sealed, so "no two under one
	// name" is looked at here and not by the database.
	actions sync.Mutex

	// scratch is the private folder of a brain opened to look at a copy of
	// it (OpenToLook), removed on Close; empty otherwise.
	scratch string

	// looking is true for a brain opened by OpenToLook.
	looking bool

	// The journal (journal.go): what is said goes there first.
	jmu             sync.Mutex
	journal         *Journal
	journalErr      error
	provisional     map[int64]*provisional
	nextProvisional int64
	notWritten      atomic.Int64
}

// sql hands over the pool in use at this moment.
func (d *DB) sql() *sql.DB { return d.pool.Load() }

// Open prepares the database at path, creating it and its schema if absent.
//
// The pragmas are not decoration. WAL lets the learning worker write while a
// conversation reads, which with the default journal would block. busy_timeout
// turns the remaining contention into a short wait instead of an immediate
// "database is locked" error, which is the single most common way a
// multi-goroutine SQLite program fails in production.
func Open(path string) (*DB, error) { return OpenSealed(path, nil) }

// OpenSealed is Open for a brain whose personal columns are sealed with key.
// A nil key reads sealed values as an error and writes plainly.
func OpenSealed(path string, key *vault.Key) (*DB, error) {
	account.Guard(path)

	if dir := filepath.Dir(path); dir != "" {
		// 0700: the folder holds the database, and the database is the whole
		// of what this program knows about somebody.
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("creating %s: %w", dir, err)
		}
	}

	handle := openPool(path, key)

	if err := handle.Ping(); err != nil {
		handle.Close()
		return nil, fmt.Errorf("reaching %s: %w", path, err)
	}

	db := &DB{path: path, key: key}
	db.pool.Store(handle)

	if err := db.migrate(); err != nil {
		handle.Close()
		return nil, err
	}

	ours(path)
	db.noteTheFile()

	return db, nil
}

// noteTheFile notes which file is at the brain's place now.
func (d *DB) noteTheFile() {
	if at, err := placeOf(d.path); err == nil {
		d.opened.Store(at)
	}
}

/*
 * placed is a file and the mount it was reached through.
 *
 * The device and inode alone cannot tell a drive from its clone: a spare
 * stick written from the brain's drive byte for byte has the same inodes,
 * and once the first drive is out the second may be given the same device
 * number. Every mounting is a new mount, so the mount tells them apart (and
 * tells the same drive plugged in again apart from the one that left, which
 * is what is wanted: the open connection is on the drive that left).
 * Where the system says nothing about mounts (Windows, other systems, Linux
 * before 5.8) the comparison is the file alone; README, known limits.
 */
type placed struct {
	info  os.FileInfo
	mount mountID
}

func placeOf(path string) (placed, error) {
	info, err := os.Stat(path)
	if err != nil {
		return placed{}, err
	}

	return placed{info: info, mount: mountOf(path)}, nil
}

// same reports whether two looks found the same file through the same mount.
func (p placed) same(q placed) bool {
	return os.SameFile(p.info, q.info) && p.mount.same(q.mount)
}

// Replaced reports whether another file is at the brain's place than the
// one open: a drive that left and came back between two looks.
func (d *DB) Replaced() bool {
	same, err := d.stillTheFileOpened()

	return err == nil && !same
}

// stillTheFileOpened reports whether the file at the brain's place is the
// one opened. Not known (no note) counts as yes.
func (d *DB) stillTheFileOpened() (bool, error) {
	now, err := placeOf(d.path)
	if err != nil {
		return false, err
	}

	was, ok := d.opened.Load().(placed)

	return !ok || was.same(now), nil
}

/*
 * ours makes the database readable by its owner and nobody else.
 *
 * SQLite creates it with whatever the umask allows, which on Ubuntu is 0644 —
 * so on a shared machine every other account could read every conversation,
 * every memory and every piece of evidence. The settings beside it have been
 * 0600 since the first week, and the settings are the less revealing file of
 * the two.
 *
 * The journal and shared-memory files as well: in WAL mode the most recent
 * writes are in the -wal file and nowhere else, so leaving that one open
 * would leave the newest conversation open.
 *
 * Quietly, and not as an error: a database on a drive that cannot hold
 * permissions — a FAT stick, somebody's NAS — still works, and refusing to
 * start over it would be the wrong trade.
 */
func ours(path string) {
	for _, at := range []string{path, path + "-wal", path + "-shm"} {
		if info, err := os.Stat(at); err == nil && info.Mode().Perm()&0o077 != 0 {
			os.Chmod(at, 0o600)
		}
	}
}

/*
 * Reopen points the database at whatever is at the path now.
 *
 * For one situation: the drive was unplugged and plugged back in. Until this
 * existed the program said the drive was back and carried on with the
 * connection it already had — which refers to the file on the disk that left,
 * by inode. Every write on it went to an object with no name, and any
 * connection the pool opened afterwards went to the real file, so the brain
 * held two databases at once and disagreed with itself about what it knew.
 *
 * The old pool is closed rather than abandoned; queries in flight on it finish
 * against the file they started with, which is the best available answer for
 * work that began before the disk moved.
 */
func (d *DB) Reopen() error { return d.reopen(true) }

/*
 * ReopenSettled is Reopen for a place seen unchanged across two looks: the
 * write-ahead file's shape is not held against it (review 22.1). A drive
 * pulled out mid-write leaves a torn tail there for good, which SQLite
 * drops by design; waiting for a whole one would wait for ever.
 */
func (d *DB) ReopenSettled() error { return d.reopen(false) }

func (d *DB) reopen(walShape bool) error {
	if d.looking {
		return ErrOnlyLooking
	}

	// Only a file that is all there: never one still being copied back
	// (soak 12h-1, disk I/O error 522).
	if err := whole(d.path, walShape); err != nil {
		return err
	}

	/*
	 * Only a file that holds what the brain was left with (review 5.1). A
	 * spare stick cloned from the brain's drive has the same id at the
	 * same place, and lacks what was said after it was made: opened, it
	 * would be taken for the brain and given the journal. Looked at
	 * before it is opened, so nothing is written into it.
	 */
	if h, ok := d.held.Load().(heldLine); ok && h.key != "" {
		if !fileHolds(d.path, h) {
			return ErrNotAsLeft
		}
	}

	fresh, err := OpenSealed(d.path, d.key)
	if err != nil {
		return err
	}

	old := d.pool.Swap(fresh.pool.Load())
	if at, ok := fresh.opened.Load().(placed); ok {
		d.opened.Store(at)
	}

	if old != nil {
		old.Close()
	}

	return nil
}

func (d *DB) Close() error {
	err := d.sql().Close()
	removeScratch(d.scratch)

	return err
}

// OnlyLooking reports whether this brain was opened by OpenToLook.
func (d *DB) OnlyLooking() bool { return d.looking }

// SQL exposes the handle for the few places that genuinely need it, such as
// tests that want to assert on raw rows.
func (d *DB) SQL() *sql.DB { return d.sql() }

// migrate brings the schema up to date.
//
// Migrations are a numbered list applied in order, with the high-water mark
// recorded in the database itself. Laravel's migration table did the same job;
// this keeps the idea and drops the framework. Each entry must be safe to run
// against a database that has already had every earlier entry applied, because
// that is the only order it will ever see.
func (d *DB) migrate() error {
	if _, err := d.sql().Exec(`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("creating schema_version: %w", err)
	}

	var current int
	err := d.sql().QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&current)
	if err != nil {
		return fmt.Errorf("reading schema version: %w", err)
	}

	for i, stmt := range migrations {
		version := i + 1

		if version <= current {
			continue
		}

		tx, err := d.sql().Begin()
		if err != nil {
			return fmt.Errorf("starting migration %d: %w", version, err)
		}

		if _, err := tx.Exec(stmt); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", version, err)
		}

		if _, err := tx.Exec(`INSERT INTO schema_version (version) VALUES (?)`, version); err != nil {
			tx.Rollback()
			return fmt.Errorf("recording migration %d: %w", version, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing migration %d: %w", version, err)
		}
	}

	return nil
}

// migrations is append-only. Editing an existing entry changes nothing on a
// database that has already applied it, so a correction has to arrive as a new
// entry rather than an edit to an old one.
var migrations = []string{
	// 1: the tables everything else is built on.
	//
	// Timestamps are TEXT in RFC3339 rather than SQLite's numeric time, because
	// they are read by humans in exports and compared as strings in queries,
	// and RFC3339 sorts correctly as text.
	//
	// embedding is BLOB: little-endian float32, one after another. Dimension is
	// stored alongside so a change of embedding model is detectable rather than
	// silently producing nonsense similarity scores.
	`
	CREATE TABLE conversations (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		title      TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE TABLE messages (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		conversation_id INTEGER NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
		role            TEXT NOT NULL,
		provider        TEXT,
		model           TEXT,
		content         TEXT NOT NULL,
		created_at      TEXT NOT NULL,
		updated_at      TEXT NOT NULL
	);
	CREATE INDEX idx_messages_conversation ON messages(conversation_id, id);

	CREATE TABLE lessons (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		conversation_id INTEGER REFERENCES conversations(id) ON DELETE SET NULL,
		content         TEXT NOT NULL,
		status          TEXT NOT NULL DEFAULT 'proposed',
		confidence      TEXT,
		source          TEXT,
		embedding       BLOB,
		dimensions      INTEGER,
		created_at      TEXT NOT NULL,
		updated_at      TEXT NOT NULL
	);
	CREATE INDEX idx_lessons_status ON lessons(status, id);

	CREATE TABLE knowledge_facts (
		id                      INTEGER PRIMARY KEY AUTOINCREMENT,
		promoted_from_lesson_id INTEGER,
		category                TEXT,
		content                 TEXT NOT NULL,
		embedding               BLOB,
		dimensions              INTEGER,
		created_at              TEXT NOT NULL,
		updated_at              TEXT NOT NULL
	);
	CREATE INDEX idx_facts_category ON knowledge_facts(category);

	CREATE TABLE tool_invocations (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		tool         TEXT NOT NULL,
		arguments    TEXT NOT NULL,
		summary      TEXT,
		risk         TEXT NOT NULL,
		status       TEXT NOT NULL DEFAULT 'pending',
		result       TEXT,
		decided_at   TEXT,
		created_at   TEXT NOT NULL,
		updated_at   TEXT NOT NULL
	);
	CREATE INDEX idx_invocations_status ON tool_invocations(status, id);
	`,

	// 2: things the brain has to be somewhere for.
	//
	// Kept here rather than in a calendar service because the promise is that
	// nothing leaves this machine, and an appointment is exactly the kind of
	// thing that quietly would. at is RFC3339 like every other timestamp, so it
	// sorts as text and reads correctly in an export.
	//
	// said_at, not a boolean: knowing when somebody was told is the difference
	// between a reminder that fires once and one that repeats itself forever
	// after a restart.
	`
	CREATE TABLE reminders (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		what       TEXT NOT NULL,
		at         TEXT NOT NULL,
		said_at    TEXT,
		created_at TEXT NOT NULL
	);
	CREATE INDEX idx_reminders_at ON reminders(said_at, at);
	`,

	// 3: what each model was measured doing on this machine.
	//
	// Kept because the measurements are about this processor and nowhere else:
	// they are minutes of work to produce, they are the only honest basis for
	// choosing a model, and they were previously held in the page's memory —
	// so every reload threw them away and the list said "not tested here yet"
	// about models that had been tested at length.
	`
	CREATE TABLE model_tests (
		name       TEXT PRIMARY KEY,
		seconds    REAL NOT NULL,
		tool_call  TEXT NOT NULL,
		note       TEXT,
		tested_at  TEXT NOT NULL
	);
	`,

	/*
	 * 4: work that outlives the sentence that asked for it.
	 *
	 * A conversation records what was said. A task records what is being done,
	 * and the difference that matters is that a task has to survive the
	 * program being closed halfway through it. So everything a task needs to
	 * pick itself up — which step it is on, how much budget is left, what it
	 * is waiting on — is a column here rather than a field in memory. A budget
	 * held in memory refills itself on restart, and a task that resumes with a
	 * full purse has no budget at all.
	 *
	 * work_conversation_id is the task's own thread. The agent writes tool
	 * output into whichever conversation it is handed, and a task with ten
	 * steps would otherwise put ten steps of it in front of the owner's next
	 * question — where it is read again on every round, on a machine where
	 * that reading is most of the wait.
	 *
	 * None of the added columns is NOT NULL because ALTER TABLE ADD COLUMN is
	 * the only form SQLite will do without rewriting the table, and it will not
	 * do that one with a NULL default.
	 */
	`
	CREATE TABLE tasks (
		id                   INTEGER PRIMARY KEY AUTOINCREMENT,
		name                 TEXT NOT NULL,
		goal                 TEXT NOT NULL,
		done_when            TEXT NOT NULL DEFAULT '',
		state                TEXT NOT NULL DEFAULT 'planning',
		conversation_id      INTEGER REFERENCES conversations(id) ON DELETE SET NULL,
		work_conversation_id INTEGER REFERENCES conversations(id) ON DELETE SET NULL,
		provider             TEXT NOT NULL DEFAULT '',
		job_id               INTEGER,
		steps_left           INTEGER NOT NULL DEFAULT 0,
		calls_left           INTEGER NOT NULL DEFAULT 0,
		replans_left         INTEGER NOT NULL DEFAULT 0,
		deadline             TEXT,
		report               TEXT,
		blocked_because      TEXT,
		created_at           TEXT NOT NULL,
		updated_at           TEXT NOT NULL,
		finished_at          TEXT
	);
	CREATE INDEX idx_tasks_state ON tasks(state, id);

	CREATE TABLE task_steps (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		task_id       INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
		position      INTEGER NOT NULL,
		instruction   TEXT NOT NULL,
		done_when     TEXT NOT NULL DEFAULT '',
		kind          TEXT NOT NULL DEFAULT 'do',
		changes       INTEGER NOT NULL DEFAULT 0,
		assignee      TEXT NOT NULL DEFAULT '',
		provider      TEXT NOT NULL DEFAULT '',
		model         TEXT NOT NULL DEFAULT '',
		state         TEXT NOT NULL DEFAULT 'waiting',
		attempts      INTEGER NOT NULL DEFAULT 0,
		answer        TEXT,
		evidence      TEXT,
		checked_by    TEXT,
		verdict       TEXT,
		why           TEXT,
		started_at    TEXT,
		ended_at      TEXT,
		created_at    TEXT NOT NULL,
		updated_at    TEXT NOT NULL
	);
	CREATE INDEX idx_task_steps_task ON task_steps(task_id, position);

	ALTER TABLE tool_invocations ADD COLUMN task_id INTEGER;
	ALTER TABLE tool_invocations ADD COLUMN step_id INTEGER;
	ALTER TABLE tool_invocations ADD COLUMN conversation_id INTEGER;
	CREATE INDEX idx_invocations_task ON tool_invocations(task_id, status);

	ALTER TABLE conversations ADD COLUMN kind TEXT;
	`,

	/*
	 * 5: what the work is for.
	 *
	 * A task is finite and a goal is not, and the difference is the whole
	 * reason this is a second table rather than a flag on the first. "Go
	 * through my projects and tell me what is broken" finishes. "Keep my
	 * projects building" does not — it comes round again, and the useful
	 * question about it is not whether it is done but when it was last looked
	 * at and what happened that time.
	 *
	 * every_days is how often it is worth coming back to, and zero means never
	 * on its own. starts_itself is off by default and deliberately separate:
	 * a goal that quietly begins work while nobody is at the machine is a
	 * different thing from one that says it is due, and the second should not
	 * become the first by accident.
	 */
	`
	CREATE TABLE goals (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		name          TEXT NOT NULL,
		why           TEXT NOT NULL DEFAULT '',
		state         TEXT NOT NULL DEFAULT 'active',
		every_days    INTEGER NOT NULL DEFAULT 0,
		starts_itself INTEGER NOT NULL DEFAULT 0,
		last_worked   TEXT,
		next_due      TEXT,
		created_at    TEXT NOT NULL,
		updated_at    TEXT NOT NULL
	);
	CREATE INDEX idx_goals_state ON goals(state, id);

	ALTER TABLE tasks ADD COLUMN goal_id INTEGER;
	CREATE INDEX idx_tasks_goal ON tasks(goal_id, id);
	`,

	/*
	 * 6: a diary, kept here.
	 *
	 * A calendar was a deliberate non-goal for a long time, and the reason
	 * stands: it is the kind of thing that quietly ends up on somebody else's
	 * server, and then every appointment somebody has is a row in a company's
	 * database. This one cannot do that. It is a table in the same file as
	 * everything else the brain knows, it travels on the same drive, and the
	 * only way anything leaves is somebody exporting it on purpose.
	 *
	 * Separate from reminders, which are a different thing wearing a similar
	 * hat: a reminder speaks at a moment and is then done with. An event
	 * occupies time, has an end, and is the answer to "am I free on Thursday".
	 *
	 * uid is the iCalendar identity, so a file imported twice updates its
	 * events rather than doubling them.
	 */
	`
	CREATE TABLE events (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		uid        TEXT NOT NULL DEFAULT '',
		title      TEXT NOT NULL,
		starts_at  TEXT NOT NULL,
		ends_at    TEXT NOT NULL,
		all_day    INTEGER NOT NULL DEFAULT 0,
		place      TEXT NOT NULL DEFAULT '',
		notes      TEXT NOT NULL DEFAULT '',
		came_from  TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	CREATE INDEX idx_events_when ON events(starts_at, id);
	CREATE UNIQUE INDEX idx_events_uid ON events(uid) WHERE uid <> '';
	`,

	/*
	 * 7: memory that can be wrong, and stop being wrong.
	 *
	 * Until now a fact, once promoted, was permanent and equal. Nothing ever
	 * replaced one, nothing retired one, and recall ranked purely on how
	 * similar the words were — so a document read in March and rewritten in
	 * June left both versions in memory, equally confident, and the brain
	 * would quote whichever happened to be worded more like the question.
	 * "Gets sharper the more you use it" cannot be true of a store that only
	 * ever grows.
	 *
	 * source is copied here at promotion rather than reached through the
	 * lesson it came from. A fact outlives its lesson — deleting a
	 * conversation nulls the link on purpose — and a fact that cannot say
	 * where it came from cannot be retired when that place is gone.
	 *
	 * superseded_by points at what replaced it. Kept rather than deleted,
	 * because "what did it used to think" is a real question, and because a
	 * replacement made on a bad reading should be undoable.
	 *
	 * used_count and last_used are what makes recall able to learn. A fact
	 * that keeps proving relevant is more likely to be relevant again, and
	 * that is the only feedback available without asking somebody to rate
	 * their own assistant.
	 */
	`
	ALTER TABLE knowledge_facts ADD COLUMN source TEXT;
	ALTER TABLE knowledge_facts ADD COLUMN superseded_by INTEGER;
	ALTER TABLE knowledge_facts ADD COLUMN retired_at TEXT;
	ALTER TABLE knowledge_facts ADD COLUMN why_retired TEXT;
	ALTER TABLE knowledge_facts ADD COLUMN used_count INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE knowledge_facts ADD COLUMN last_used TEXT;

	UPDATE knowledge_facts SET source = (
		SELECT source FROM lessons WHERE lessons.id = knowledge_facts.promoted_from_lesson_id
	) WHERE promoted_from_lesson_id IS NOT NULL;

	CREATE INDEX idx_facts_living ON knowledge_facts(retired_at, superseded_by);
	CREATE INDEX idx_facts_source ON knowledge_facts(source);
	`,

	/*
	 * 8: what jobs there are, as against who does them.
	 *
	 * The roster has always been six people in a Go slice, and every one of
	 * them *was* its job: the developer is the thing that writes code, and
	 * there is no separate idea of what writing code involves. That holds
	 * until somebody wants two backend engineers who are not the same person,
	 * or a specialist this program has never heard of, or an answer to "who
	 * here knows PostgreSQL" that is a query rather than a guess.
	 *
	 * So a job is a definition and an agent is somebody who holds one. The
	 * definitions live in rows rather than in files because there are
	 * thousands of them and nobody edits them by hand — which is the split
	 * this program already makes everywhere else, where what happened is a row
	 * and what somebody maintains is a file in the brain's own folder.
	 *
	 * Capabilities are kept apart from jobs on purpose. "API design" belongs
	 * to a backend engineer and to a technical product manager both, and
	 * copying it into each job is how a list of skills becomes a list of
	 * spellings of skills. They are kept apart from tools for a different
	 * reason: a tool is something this program can do, a capability is
	 * something somebody is good at, and most capabilities map to no tool at
	 * all.
	 *
	 * The ids are text and hierarchical — engineering.backend.api_engineer —
	 * because they are written into agent files that people read and edit, and
	 * an integer there would make every one of those files meaningless on its
	 * own. Titles change; ids do not.
	 *
	 * came_from says where a row arrived from, so an import can be run twice,
	 * or a second source imported over the first, without either of them
	 * quietly overwriting something hand-written.
	 *
	 * The last line has nothing to do with jobs and everything to do with them
	 * being asked about. task_steps.assignee has been written on every step
	 * since migration 4 and never indexed, because until now it had six
	 * possible values and the one query that read it read all of them anyway.
	 */
	`
	CREATE TABLE occupations (
		id          TEXT PRIMARY KEY,
		title       TEXT NOT NULL,
		aliases     TEXT NOT NULL DEFAULT '',
		category    TEXT NOT NULL DEFAULT '',
		isco        TEXT NOT NULL DEFAULT '',
		description TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'established',
		risk        TEXT NOT NULL DEFAULT 'low',
		oversight   INTEGER NOT NULL DEFAULT 0,
		came_from   TEXT NOT NULL DEFAULT 'seed',
		created_at  TEXT NOT NULL,
		updated_at  TEXT NOT NULL
	);
	CREATE INDEX idx_occupations_category ON occupations(category, id);

	CREATE TABLE capabilities (
		id          TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		aliases     TEXT NOT NULL DEFAULT '',
		kind        TEXT NOT NULL DEFAULT 'skill',
		description TEXT NOT NULL DEFAULT '',
		came_from   TEXT NOT NULL DEFAULT 'seed',
		created_at  TEXT NOT NULL,
		updated_at  TEXT NOT NULL
	);

	CREATE TABLE job_capabilities (
		job_id        TEXT NOT NULL,
		capability_id TEXT NOT NULL,
		essential     INTEGER NOT NULL DEFAULT 1,
		PRIMARY KEY (job_id, capability_id)
	);
	CREATE INDEX idx_job_capabilities_capability ON job_capabilities(capability_id);

	CREATE INDEX idx_task_steps_assignee ON task_steps(assignee, id);
	`,

	/*
	 * 9: what a job actually involves, as against what it is called.
	 *
	 * Eight of these went in as one migration because they are one idea: a job
	 * definition that is a title and a sentence is a label, and a label is not
	 * enough to brief somebody with. What separates a backend engineer from a
	 * frontend one, told to a model, is the responsibilities and the outputs —
	 * not the name, which it already knew.
	 *
	 * ladder is here rather than in one shared list because career ladders are
	 * not shared. "Intern, junior, mid, senior, staff, principal" is a software
	 * ladder and nothing else's: a surgeon is a resident and then a consultant,
	 * an accountant is qualified or is not. A single ladder applied to every
	 * occupation would be wrong for most of them and would look authoritative
	 * while being so.
	 *
	 * near is other jobs worth considering instead of this one, which is what
	 * makes "we have nobody for that" answerable with something better than no.
	 *
	 * sources records which classification a row came out of — an ISCO unit
	 * group, an O*NET-SOC code — so an imported row can say where it got its
	 * authority from and a hand-written one can honestly say it has none.
	 *
	 * All nullable, because ALTER TABLE ADD COLUMN is the only form SQLite will
	 * do without rewriting the table, and it will not do that one with a NULL
	 * default.
	 */
	`
	ALTER TABLE occupations ADD COLUMN responsibilities TEXT;
	ALTER TABLE occupations ADD COLUMN knows TEXT;
	ALTER TABLE occupations ADD COLUMN makes TEXT;
	ALTER TABLE occupations ADD COLUMN measured_by TEXT;
	ALTER TABLE occupations ADD COLUMN ladder TEXT;
	ALTER TABLE occupations ADD COLUMN near TEXT;
	ALTER TABLE occupations ADD COLUMN sources TEXT;
	`,

	/*
	 * 10: how serious each piece of work is.
	 *
	 * On the task and on every step, because they are different claims: a
	 * task is as serious as its most serious step, and the view should be
	 * able to say which step that was rather than only that there is one.
	 *
	 * acted is what ran at high or critical without anybody being asked — one
	 * summary a line. Only ever written on never stop, never refuse, where
	 * nothing asks by its owner's choice, and it is the half of that choice
	 * that makes it reviewable: the task's account names each one.
	 *
	 * Nullable, like every added column. A row from before this reads as low,
	 * which is what it was treated as when it ran.
	 */
	`
	ALTER TABLE tasks ADD COLUMN risk TEXT;
	ALTER TABLE task_steps ADD COLUMN risk TEXT;
	ALTER TABLE task_steps ADD COLUMN acted TEXT;
	`,

	/*
	 * 11: work handed from one agent to another, and back.
	 *
	 * A task can be a child of another task's step: the specialist's work,
	 * drawn from the parent's budget and never able to do more than the agent
	 * that handed it on. depth is how far down a chain of handings-on this
	 * is, so a chain can be capped in a query rather than by walking it.
	 *
	 * within is the tools the child may use at most, as a list — NULL for no
	 * limit and an empty string for none at all, which are different answers
	 * and must not collapse into one. never is added to whatever else a step
	 * may not do.
	 *
	 * On a step: handed_to is the child task doing it; escalated_from is the
	 * step whose failure this one is the manager's answer to; review_of is
	 * the step this one reviews. Each is how the view draws the chain, and
	 * how the conductor refuses to escalate an escalation or review a review.
	 */
	`
	ALTER TABLE tasks ADD COLUMN parent_task_id INTEGER;
	ALTER TABLE tasks ADD COLUMN parent_step_id INTEGER;
	ALTER TABLE tasks ADD COLUMN depth INTEGER;
	ALTER TABLE tasks ADD COLUMN within TEXT;
	ALTER TABLE tasks ADD COLUMN never TEXT;
	ALTER TABLE task_steps ADD COLUMN handed_to INTEGER;
	ALTER TABLE task_steps ADD COLUMN escalated_from INTEGER;
	ALTER TABLE task_steps ADD COLUMN review_of INTEGER;
	CREATE INDEX idx_tasks_parent ON tasks(parent_task_id);
	`,

	/*
	 * 12: steps that can be done at the same time as the one before.
	 *
	 * Said by the planner, and only ever a permission: the conductor still
	 * runs them one model call at a time on this machine's lane, and side by
	 * side only where the lanes have room. A step that needs what the step
	 * before it found is never marked, so marking one wrongly costs a step
	 * that could not see something it would have been told — which is why
	 * the planner is asked to mark only what plainly stands alone.
	 */
	`
	ALTER TABLE task_steps ADD COLUMN together INTEGER;
	`,

	/*
	 * 13: who was hired for a task.
	 *
	 * One line each, on the root task, written when the hire happens — not
	 * worked out at the end from the roster, because by the end a temporary
	 * hire has been let go and the roster no longer knows they existed. The
	 * account a task gives of itself names every one.
	 */
	`
	ALTER TABLE tasks ADD COLUMN hired TEXT;
	`,

	/*
	 * 14: importing a job classification.
	 *
	 * A row per run, because an import of three thousand jobs is minutes and
	 * the program may be closed in the middle: what was running, how far it
	 * got and why it stopped all have to be readable afterwards, and "it was
	 * importing" is not something memory can answer after a restart.
	 *
	 * notes is what it could not settle on its own — a label that matched two
	 * different jobs already here — listed rather than silently decided.
	 */
	`
	CREATE TABLE imports (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source TEXT NOT NULL,
		from_path TEXT NOT NULL,
		state TEXT NOT NULL,
		stage TEXT NOT NULL DEFAULT '',
		done INTEGER NOT NULL DEFAULT 0,
		of INTEGER NOT NULL DEFAULT 0,
		jobs INTEGER NOT NULL DEFAULT 0,
		capabilities INTEGER NOT NULL DEFAULT 0,
		links INTEGER NOT NULL DEFAULT 0,
		filled INTEGER NOT NULL DEFAULT 0,
		notes TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		started_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		finished_at TEXT
	);
	CREATE INDEX idx_imports_started ON imports(id DESC);
	`,

	/*
	 * 15: what each agent remembers, and who handed a step on.
	 *
	 * Memory apart from knowledge, which is the distinction the organisation
	 * rests on: what a backend engineer knows is the job's, shared by everyone
	 * who holds it, and lives in the taxonomy. What this backend engineer did
	 * last Tuesday, and what a review said was wrong with it, is this one's —
	 * two agents in the same job remember different things.
	 *
	 * Not the owner's facts table. Those are what the assistant knows about
	 * the person it works for, counted and said aloud as that, and a step's
	 * finding about a slow query is not a thing it knows about anybody.
	 *
	 * handed_by keeps who handed a step on, because finishing the step records
	 * the specialist who did it — and a delegation rate needs the other name.
	 */
	`
	CREATE TABLE agent_memories (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		agent TEXT NOT NULL,
		kind TEXT NOT NULL,
		content TEXT NOT NULL,
		task_id INTEGER,
		step_id INTEGER,
		created_at TEXT NOT NULL
	);
	CREATE INDEX idx_agent_memories_agent ON agent_memories(agent, id DESC);
	ALTER TABLE task_steps ADD COLUMN handed_by TEXT;
	`,

	/*
	 * 16: proposals, evidence, what integrations did, and a task's project.
	 *
	 * A proposal is what somebody is asked to agree to before anything
	 * material happens — a hire, a project — kept whole, so what was approved
	 * is exactly what was shown and can be read back afterwards. Decided once:
	 * its state moves from open, and never back.
	 *
	 * Evidence is what a task can prove it did, a row per thing: a command and
	 * its exit status, a file and whether it was new, a build and where it
	 * went. Kept apart from the steps' prose, because "the tests passed" in a
	 * sentence and a row saying which command exited zero are different kinds
	 * of claim, and only one of them decides whether a job is finished.
	 *
	 * integration_events is every time an outside server was switched on, read
	 * from or called, and by whom. What went in is kept as its size and a
	 * digest rather than its text, so the record of a call cannot become a
	 * second copy of whatever was private in it.
	 *
	 * project is the folder a task works in, and packages what it works
	 * under; both empty for everything before.
	 */
	`
	CREATE TABLE proposals (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		kind TEXT NOT NULL,
		conversation_id INTEGER,
		request TEXT NOT NULL,
		body TEXT NOT NULL,
		state TEXT NOT NULL,
		outcome TEXT,
		created_at TEXT NOT NULL,
		decided_at TEXT
	);
	CREATE INDEX idx_proposals_conversation ON proposals(conversation_id, id DESC);

	CREATE TABLE evidence (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		task_id INTEGER NOT NULL,
		step_id INTEGER,
		kind TEXT NOT NULL,
		subject TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT '',
		ok INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL
	);
	CREATE INDEX idx_evidence_task ON evidence(task_id, id);

	CREATE TABLE integration_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		server TEXT NOT NULL,
		event TEXT NOT NULL,
		tool TEXT,
		agent TEXT,
		task_id INTEGER,
		detail TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	);
	CREATE INDEX idx_integration_events_server ON integration_events(server, id DESC);

	ALTER TABLE tasks ADD COLUMN project TEXT;
	ALTER TABLE tasks ADD COLUMN packages TEXT;
	`,

	/*
	 * 17: choosing how work is done, and remembering how it went.
	 *
	 * resource_runs is every time a resource — a coding agent, a model, an
	 * engine — was given work, and what came of it: the history the
	 * orchestrator breaks ties with and the record of every switch.
	 * resource_usage is the last reading of how much of a subscription is
	 * left, when its service says; a row with no remaining is a service that
	 * would not say, and nothing is invented in its place.
	 *
	 * A step's action is work done by this program rather than asked of a
	 * model — checking, running and building a project — and a task's
	 * resources is what it was told about how it may be done.
	 */
	`
	CREATE TABLE resource_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		resource TEXT NOT NULL,
		kind TEXT NOT NULL,
		work TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '',
		task_id INTEGER,
		step_id INTEGER,
		result TEXT NOT NULL,
		failure TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '',
		millis INTEGER NOT NULL DEFAULT 0,
		verified INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL
	);
	CREATE INDEX idx_resource_runs_resource ON resource_runs(resource, id DESC);

	CREATE TABLE resource_usage (
		resource TEXT PRIMARY KEY,
		state TEXT NOT NULL,
		remaining REAL,
		window TEXT NOT NULL DEFAULT '',
		resets_at TEXT,
		plan TEXT NOT NULL DEFAULT '',
		source TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '',
		observed_at TEXT NOT NULL
	);

	ALTER TABLE task_steps ADD COLUMN action TEXT;
	ALTER TABLE tasks ADD COLUMN resources TEXT;
	`,

	/*
	 * 18: activity, which is everything that happened, in the order it
	 * happened.
	 *
	 * Not the diary — that is `events`, and it is about the owner's day. This
	 * is the program's own account of itself: a task started, a tool ran, an
	 * approval was asked for. It exists because a phone that was asleep for an
	 * hour has to be able to ask "what happened after number 1042" and be told
	 * exactly, and because a task nobody watched should still be answerable
	 * afterwards.
	 *
	 * seq is the primary key and nothing else orders it. Timestamps are for
	 * reading; two events can share a second, and a clock can go backwards.
	 */
	`
	CREATE TABLE activity (
		seq        INTEGER PRIMARY KEY AUTOINCREMENT,
		id         TEXT NOT NULL,
		type       TEXT NOT NULL,
		task_id    INTEGER,
		step_id    INTEGER,
		device     TEXT NOT NULL DEFAULT '',
		said       TEXT NOT NULL DEFAULT '',
		data       TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	);
	CREATE INDEX idx_activity_task ON activity(task_id, seq);
	`,

	// 19: why a step was given the model it ran with, as the router said it,
	// so the Tasks view can show it beside the model.
	`ALTER TABLE task_steps ADD COLUMN model_why TEXT;`,

	/*
	 * 20: where an answer came from, and what was done and why.
	 *
	 * message_sources is the numbered list an answer was built from — kept
	 * with the message, so a conversation opened next week still says where
	 * each claim came from. deeds is every call the assistant made, put to
	 * its owner or refused, with who acted, the request that led to it, the
	 * model and why that model, and whether anything left the machine: the
	 * record behind the "What I did and why" page. Both sealed like the
	 * conversation they belong to.
	 */
	`
	CREATE TABLE message_sources (
		message_id INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
		sources    TEXT NOT NULL
	);

	CREATE TABLE deeds (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		conversation_id INTEGER,
		task_id         INTEGER,
		tool            TEXT NOT NULL,
		summary         TEXT NOT NULL DEFAULT '',
		asked           TEXT NOT NULL DEFAULT '',
		request         TEXT NOT NULL DEFAULT '',
		result          TEXT NOT NULL DEFAULT '',
		specialist      TEXT NOT NULL DEFAULT '',
		model           TEXT NOT NULL DEFAULT '',
		model_why       TEXT NOT NULL DEFAULT '',
		outcome         TEXT NOT NULL,
		level           TEXT NOT NULL DEFAULT '',
		changes         INTEGER NOT NULL DEFAULT 0,
		leaves          TEXT NOT NULL DEFAULT '',
		millis          INTEGER NOT NULL DEFAULT 0,
		created_at      TEXT NOT NULL
	);
	CREATE INDEX idx_deeds_created ON deeds(created_at, id);
	CREATE INDEX idx_deeds_conversation ON deeds(conversation_id, id);
	`,

	/*
	 * 21: replies waiting for their owner's yes.
	 *
	 * A draft is written by the assistant and sent only when its owner says
	 * so, one message at a time. Kept here rather than in the mail server's
	 * drafts folder because not every mailbox has one the program may write
	 * to, and because a reply drafted for a message read in Thunderbird has
	 * no server at all. Sealed like the mail it answers.
	 */
	`
	CREATE TABLE mail_drafts (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		to_addr     TEXT NOT NULL,
		subject     TEXT NOT NULL DEFAULT '',
		body        TEXT NOT NULL DEFAULT '',
		answers     TEXT NOT NULL DEFAULT '',
		warning     TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'waiting',
		note        TEXT NOT NULL DEFAULT '',
		created_at  TEXT NOT NULL,
		updated_at  TEXT NOT NULL,
		sent_at     TEXT
	);
	CREATE INDEX idx_mail_drafts_status ON mail_drafts(status, id);
	`,

	/*
	 * 22: to-do lists.
	 *
	 * Things to do that have no hour of their own — which is most of them,
	 * and why the diary and the reminders were not enough. Named lists
	 * ("home", "work", "shopping"), an optional day they are due, and the
	 * moment each was ticked off. Sealed like the diary.
	 */
	`
	CREATE TABLE todos (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		list        TEXT NOT NULL DEFAULT '',
		text        TEXT NOT NULL,
		due         TEXT,
		done_at     TEXT,
		created_at  TEXT NOT NULL
	);
	CREATE INDEX idx_todos_open ON todos(done_at, due, id);
	`,

	/*
	 * 23: learning with the assistant as a tutor.
	 *
	 * A topic is what somebody is learning, at a level, with the last lesson
	 * written for it. Its cards are practice questions with their answers and
	 * where each stands in the schedule (the study package): the box it is in,
	 * when it is next due, and how often it was answered right and wrong.
	 * What is learnt is personal — a child's homework, an exam somebody is
	 * afraid of — so the words are sealed; the counts and dates are not.
	 */
	`
	CREATE TABLE study_topics (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		topic       TEXT NOT NULL,
		level       TEXT NOT NULL DEFAULT 'beginner',
		lang        TEXT NOT NULL DEFAULT 'en',
		lesson      TEXT NOT NULL DEFAULT '',
		created_at  TEXT NOT NULL,
		updated_at  TEXT NOT NULL
	);
	CREATE TABLE study_cards (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		topic_id    INTEGER NOT NULL REFERENCES study_topics(id) ON DELETE CASCADE,
		kind        TEXT NOT NULL,
		question    TEXT NOT NULL,
		options     TEXT NOT NULL DEFAULT '',
		answer      TEXT NOT NULL,
		explain     TEXT NOT NULL DEFAULT '',
		box         INTEGER NOT NULL DEFAULT 1,
		due         TEXT NOT NULL,
		right_count INTEGER NOT NULL DEFAULT 0,
		wrong_count INTEGER NOT NULL DEFAULT 0,
		last_at     TEXT,
		created_at  TEXT NOT NULL
	);
	CREATE INDEX idx_study_cards_due ON study_cards(topic_id, due);
	`,

	/*
	 * 24: research reports.
	 *
	 * The question, the finished report, the sources it was written from
	 * (with what was read of them, so the check can be run again) and what
	 * the check found. What somebody looks into — an illness, a debt, a
	 * lawsuit — is as personal as anything they say, so all of it is
	 * sealed; only the counts and the date are not.
	 */
	`
	CREATE TABLE research_reports (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		question   TEXT NOT NULL,
		lang       TEXT NOT NULL DEFAULT 'en',
		depth      TEXT NOT NULL DEFAULT 'quick',
		report     TEXT NOT NULL DEFAULT '',
		sources    TEXT NOT NULL DEFAULT '[]',
		claims     TEXT NOT NULL DEFAULT '[]',
		model      TEXT NOT NULL DEFAULT '',
		n_sources  INTEGER NOT NULL DEFAULT 0,
		n_claims   INTEGER NOT NULL DEFAULT 0,
		n_flagged  INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL
	);
	`,

	/*
	 * 25: answering a business's customers.
	 *
	 * The answer book is questions the business has answered, as it wants
	 * them answered; the profile is its name, signature, tone, documents
	 * folder and what it always wants to decide itself. Sealed: a business's
	 * answers are its own, and its customers' questions often name them.
	 */
	`
	CREATE TABLE care_answers (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		question   TEXT NOT NULL,
		answer     TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	CREATE TABLE care_profile (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL DEFAULT ''
	);
	`,

	/*
	 * 26: an invoice register and the settings of the VAT helper.
	 *
	 * The kind, the date and the rate are left readable so a period can be
	 * found; who the invoice is with, its number and every amount are
	 * somebody's business, and sealed.
	 */
	`
	CREATE TABLE invoices (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		kind       TEXT NOT NULL,
		number     TEXT NOT NULL DEFAULT '',
		date       TEXT NOT NULL,
		party      TEXT NOT NULL DEFAULT '',
		party_vat  TEXT NOT NULL DEFAULT '',
		net        TEXT NOT NULL DEFAULT '',
		rate       TEXT NOT NULL DEFAULT '',
		vat        TEXT NOT NULL DEFAULT '',
		gross      TEXT NOT NULL DEFAULT '',
		currency   TEXT NOT NULL DEFAULT '',
		reverse    INTEGER NOT NULL DEFAULT 0,
		note       TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	);
	CREATE INDEX idx_invoices_date ON invoices(date);
	CREATE TABLE books_settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL DEFAULT ''
	);
	`,

	// 27: the rules its user has told it always or never to follow (see
	// package rules). Text, words and the message a rule came from are the
	// user's own and sealed; kind, actions, days and status are what the
	// checks read and say nothing about anybody.
	`
	CREATE TABLE rules (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		text            TEXT NOT NULL,
		kind            TEXT NOT NULL,
		actions         TEXT NOT NULL DEFAULT '',
		words           TEXT NOT NULL DEFAULT '',
		days            TEXT NOT NULL DEFAULT '',
		is_on           INTEGER NOT NULL DEFAULT 0,
		status          TEXT NOT NULL,
		source          TEXT NOT NULL DEFAULT '',
		conversation_id INTEGER,
		created_at      TEXT NOT NULL,
		updated_at      TEXT NOT NULL
	);
	CREATE INDEX idx_rules_status ON rules(status);
	`,

	// 28: one-time tidies of what an older version left behind, by name, so
	// each runs once per brain (see TidyLessonsOnce).
	`
	CREATE TABLE chores (
		name    TEXT PRIMARY KEY,
		done_at TEXT NOT NULL
	);
	`,

	// 29: a question held for the quiet hours and for nothing else answers
	// itself when they open (answers_itself), and one that did says so
	// (answered_itself), so it is never counted as its user's yes. Flags
	// only: nothing personal.
	`
	ALTER TABLE tool_invocations ADD COLUMN answers_itself INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tool_invocations ADD COLUMN answered_itself INTEGER NOT NULL DEFAULT 0;
	`,

	/*
	 * 30: the programs on this computer, present and removed (see package
	 * programs). What somebody has installed says things about them, so
	 * every word is sealed, the source's own id too; kind, presence and the
	 * times say nothing about anybody. A program that goes keeps its row,
	 * so "when was it removed" has an answer and a reinstall is the same
	 * program coming back. program_sources is when each source was first
	 * read: what that look found was already there (initial).
	 */
	`
	CREATE TABLE programs (
		id               INTEGER PRIMARY KEY AUTOINCREMENT,
		kind             TEXT NOT NULL,
		ident            TEXT NOT NULL,
		name             TEXT NOT NULL DEFAULT '',
		version          TEXT NOT NULL DEFAULT '',
		path             TEXT NOT NULL DEFAULT '',
		exec             TEXT NOT NULL DEFAULT '',
		present          INTEGER NOT NULL DEFAULT 1,
		first_seen       TEXT NOT NULL,
		changed_at       TEXT NOT NULL,
		removed_at       TEXT,
		previous_version TEXT NOT NULL DEFAULT '',
		initial          INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX idx_programs_kind ON programs(kind);
	CREATE TABLE program_sources (
		kind       TEXT PRIMARY KEY,
		first_look TEXT NOT NULL
	);
	`,

	/*
	 * 31: what last happened to each program (added, removed, returned,
	 * updated; empty for one that was there at the first look), so the
	 * Programs page says "came back" without guessing from the versions.
	 * A word of the program's own life, not of anybody's: not sealed.
	 */
	`
	ALTER TABLE programs ADD COLUMN last_change TEXT NOT NULL DEFAULT '';
	`,

	/*
	 * 32: what the assistant may do with each program (package programs,
	 * permits): one row per program and kind of use, only for a standing
	 * decision ("always" or "never"; asking each time is no row). Kept when
	 * the program is removed, dormant until it comes back. The version an
	 * "always" was given to is sealed like the program's own; the row id,
	 * the verb and the answer say nothing without the programs table.
	 */
	`
	CREATE TABLE program_permits (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		program_id INTEGER NOT NULL REFERENCES programs(id),
		verb       TEXT NOT NULL,
		answer     TEXT NOT NULL,
		version    TEXT NOT NULL DEFAULT '',
		decided_at TEXT NOT NULL,
		UNIQUE (program_id, verb)
	);
	`,

	/*
	 * 33: a question about another program keeps which program (its row),
	 * which use, the version it was asked about (sealed, like the
	 * program's own) and whether that program's own "always" would answer
	 * it, so the approval card can offer "Always for <program>" for that
	 * program alone. programs_stopped is "Stop using other programs": one
	 * row while it is on, with the time it was pressed; nothing personal.
	 */
	`
	ALTER TABLE tool_invocations ADD COLUMN program_id INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tool_invocations ADD COLUMN program_verb TEXT NOT NULL DEFAULT '';
	ALTER TABLE tool_invocations ADD COLUMN program_version TEXT NOT NULL DEFAULT '';
	ALTER TABLE tool_invocations ADD COLUMN program_always INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE programs_stopped (
		id    INTEGER PRIMARY KEY CHECK (id = 1),
		since TEXT NOT NULL
	);
	`,

	/*
	 * 34: the question's card in Bulgarian, beside the English summary,
	 * for a page in Bulgarian (sealed like the summary). Empty for a
	 * question asked before, which the page then shows as it was.
	 */
	`
	ALTER TABLE tool_invocations ADD COLUMN summary_bg TEXT NOT NULL DEFAULT '';
	`,

	/*
	 * 35: the record of what was done says its line in Bulgarian too,
	 * beside the English summary (sealed like it): the card the question
	 * showed, or the tool's own words for a call that simply ran. Empty
	 * for a record written before, which the page then shows as it was.
	 */
	`
	ALTER TABLE deeds ADD COLUMN summary_bg TEXT NOT NULL DEFAULT '';
	`,

	/*
	 * 36: a question held for the quiet hours remembers which of the team
	 * asked it (an agent's id, not personal), so that when they open it is
	 * judged again as theirs: a "never" given to that one is then seen.
	 * Empty for the assistant itself and for a question held before.
	 */
	`
	ALTER TABLE tool_invocations ADD COLUMN asked_as TEXT NOT NULL DEFAULT '';
	`,

	/*
	 * 37: which program asked, for a question another program put through
	 * the MCP server: on the record of what was done and on a question
	 * waiting for its person (the name the program gave itself, sealed
	 * like the words around it; empty for everything asked at the desk).
	 * outside_may is what other programs may ask about: one row for each
	 * thing its person allowed, with the time. No row is not allowed, so
	 * an upgraded brain starts with everything off.
	 */
	`
	ALTER TABLE deeds ADD COLUMN asked_by TEXT NOT NULL DEFAULT '';
	ALTER TABLE tool_invocations ADD COLUMN asked_by TEXT NOT NULL DEFAULT '';
	CREATE TABLE outside_may (
		subject TEXT PRIMARY KEY,
		since   TEXT NOT NULL
	);
	`,

	/*
	 * 38: the actions its person wrote for other programs to run (the
	 * "actions" switch of package otherprograms): a name and the command
	 * under it, both its person's own words and sealed like them. A program
	 * runs one by its name and can neither write nor change one.
	 */
	`
	CREATE TABLE outside_actions (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		name       TEXT NOT NULL,
		command    TEXT NOT NULL,
		created_at TEXT NOT NULL
	);
	`,

	/*
	 * 39: which program set a reminder (the name it gave itself, sealed
	 * like the words; empty for the assistant's own and its person's).
	 * Their reminders were told apart by how their words begin, so a
	 * reminder of the person's own that began the same way went with the
	 * programs' switch (review of 1.3.0). The reminders 1.3.0 set for
	 * programs are named once from the record (brain.nameTheReminders1_3_0Set).
	 */
	`
	ALTER TABLE reminders ADD COLUMN asked_by TEXT NOT NULL DEFAULT '';
	`,

	/*
	 * 40: how many times each built-in tool was called, by day (1.5.0).
	 * A name from the program's own list and a number, nothing else: no
	 * arguments, no result, no conversation. Never sent anywhere. See
	 * tooluse.go.
	 */
	`
	CREATE TABLE IF NOT EXISTS tool_use (
		name    TEXT NOT NULL,
		through TEXT NOT NULL DEFAULT '',
		day     TEXT NOT NULL,
		times   INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (name, through, day)
	);
	`,

	/*
	 * 41: the passage index of the documents it learns from (1.6). Each
	 * document by its path (sealed) with the size and modification time it
	 * was read at, so a changed one is read again and an unchanged one never;
	 * its passages with their place, their words and, once embedded while
	 * nobody was waiting, their vector (sealed) and the name of the model
	 * that made it (not sealed: it is compared in SQL, and it is a model's
	 * name). doc_index_state holds two numbers raised by triggers: one when
	 * a document or a passage comes or goes, one when a passage changes
	 * (embedded, set aside), so a copy in memory knows when it is stale
	 * without counting rows. See passages.go.
	 */
	`
	CREATE TABLE IF NOT EXISTS doc_index (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		path       TEXT NOT NULL,
		size       INTEGER NOT NULL,
		modified   TEXT NOT NULL,
		indexed_at TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS doc_passages (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		doc_id     INTEGER NOT NULL REFERENCES doc_index(id) ON DELETE CASCADE,
		n          INTEGER NOT NULL,
		page       INTEGER NOT NULL DEFAULT 0,
		first_line INTEGER NOT NULL DEFAULT 0,
		last_line  INTEGER NOT NULL DEFAULT 0,
		text       TEXT NOT NULL,
		model      TEXT NOT NULL DEFAULT '',
		embedding  BLOB
	);
	CREATE INDEX IF NOT EXISTS doc_passages_doc ON doc_passages(doc_id);
	CREATE TABLE IF NOT EXISTS doc_index_state (
		id         INTEGER PRIMARY KEY CHECK (id = 1),
		generation INTEGER NOT NULL,
		vectors    INTEGER NOT NULL
	);
	INSERT OR IGNORE INTO doc_index_state (id, generation, vectors) VALUES (1, 0, 0);
	CREATE TRIGGER IF NOT EXISTS doc_index_changed_insert AFTER INSERT ON doc_index
		BEGIN UPDATE doc_index_state SET generation = generation + 1 WHERE id = 1; END;
	CREATE TRIGGER IF NOT EXISTS doc_index_changed_update AFTER UPDATE ON doc_index
		BEGIN UPDATE doc_index_state SET generation = generation + 1 WHERE id = 1; END;
	CREATE TRIGGER IF NOT EXISTS doc_index_changed_delete AFTER DELETE ON doc_index
		BEGIN UPDATE doc_index_state SET generation = generation + 1 WHERE id = 1; END;
	CREATE TRIGGER IF NOT EXISTS doc_passages_changed_insert AFTER INSERT ON doc_passages
		BEGIN UPDATE doc_index_state SET generation = generation + 1 WHERE id = 1; END;
	CREATE TRIGGER IF NOT EXISTS doc_passages_changed_update AFTER UPDATE ON doc_passages
		BEGIN UPDATE doc_index_state SET vectors = vectors + 1 WHERE id = 1; END;
	CREATE TRIGGER IF NOT EXISTS doc_passages_changed_delete AFTER DELETE ON doc_passages
		BEGIN UPDATE doc_index_state SET generation = generation + 1 WHERE id = 1; END;
	`,

	/*
	 * 42: why a document in the passage index holds nothing (1.6, the
	 * Documents screen): no text in it (a scan), a password, or a file that
	 * would not open; empty for one read fine, and "recognised" for a scan
	 * whose text was recognised on request. A fixed word, not sealed: it
	 * says nothing of what the document is. See passages.go.
	 */
	`
	ALTER TABLE doc_index ADD COLUMN reason TEXT NOT NULL DEFAULT '';
	`,

	/*
	 * 43: two things the Memory screen says of what was done (1.6, interface
	 * 2.0 step 3). decided_on: where a question was answered when that was
	 * not at this computer ("device", a paired device), a fixed word written
	 * with the row. touched: the file a call changed after the program kept
	 * its previous version (package undo), sealed, so the row can offer to
	 * put it back. See deeds.go.
	 */
	`
	ALTER TABLE deeds ADD COLUMN decided_on TEXT NOT NULL DEFAULT '';
	ALTER TABLE deeds ADD COLUMN touched TEXT NOT NULL DEFAULT '';
	`,

	/*
	 * 44: which lessons were one reading of a place (1.6, review of interface
	 * 2.0 step 3). Every fact of a reading used to retire the others of that
	 * same reading, so a document was remembered as its last line. See
	 * readings.go.
	 *
	 * lessons.reading: the first lesson of the reading, NULL for that first
	 * one. knowledge_facts.reading: the reading that last said the fact, NULL
	 * (older than any) for every fact from before.
	 *
	 * Every lesson of a document from before is numbered the same way,
	 * whatever became of it, a new reading starting after a minute without a
	 * line of it (a reading records its lines within moments, two readings
	 * are passes apart). declined: its person said no; from before, every
	 * rejected line of a document counts as that (the others were already
	 * known, which a reading finds again anyway).
	 *
	 * read_again: every document that had a fact replaced by another of the
	 * same place, which is how the lost ones look. Each is read once more on
	 * the next pass and its lines come back (SourcesSeenAt, ReadAgainDone).
	 */
	`
	ALTER TABLE lessons ADD COLUMN reading INTEGER;
	ALTER TABLE lessons ADD COLUMN declined INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE knowledge_facts ADD COLUMN reading INTEGER;
	CREATE INDEX IF NOT EXISTS idx_lessons_source ON lessons(source);
	CREATE INDEX IF NOT EXISTS idx_facts_superseded_by ON knowledge_facts(superseded_by);
	WITH ordered AS (
		SELECT id, source, created_at,
		       LAG(created_at) OVER (PARTITION BY source ORDER BY id) AS prev_at
		FROM lessons WHERE source LIKE 'reading:%'
	), starts AS (
		SELECT id, source FROM ordered
		WHERE prev_at IS NULL OR (julianday(created_at) - julianday(prev_at)) * 86400 > 60
	)
	UPDATE lessons SET reading = (
		SELECT MAX(s.id) FROM starts s WHERE s.source = lessons.source AND s.id <= lessons.id)
	WHERE source LIKE 'reading:%';
	UPDATE lessons SET declined = 1 WHERE status = 'rejected' AND source LIKE 'reading:%';
	CREATE TABLE IF NOT EXISTS read_again (source TEXT PRIMARY KEY);
	INSERT OR IGNORE INTO read_again (source)
		SELECT DISTINCT o.source FROM knowledge_facts o
		JOIN knowledge_facts n ON n.id = o.superseded_by
		WHERE o.why_retired LIKE 'read again from %' AND n.source = o.source
		  AND o.source LIKE 'reading:%';
	`,

	/*
	 * 45: the Mail screen (interface 2.0 step 5). answers_key names the
	 * message a draft answers (maildesk.Key: a hash, nothing readable), so
	 * the list can say which messages have a reply waiting. mail_draft_files
	 * are the files attached to a draft, kept sealed in the database (name
	 * and bytes) until the draft is sent or let go; nothing is written to a
	 * folder.
	 */
	`
	ALTER TABLE mail_drafts ADD COLUMN answers_key TEXT NOT NULL DEFAULT '';
	CREATE INDEX IF NOT EXISTS idx_mail_drafts_answers ON mail_drafts(answers_key);
	CREATE TABLE IF NOT EXISTS mail_draft_files (
		id       INTEGER PRIMARY KEY AUTOINCREMENT,
		draft_id INTEGER NOT NULL,
		name     TEXT NOT NULL,
		kind     TEXT NOT NULL DEFAULT '',
		size     INTEGER NOT NULL,
		data     BLOB NOT NULL,
		added_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_mail_draft_files ON mail_draft_files(draft_id, id);
	`,

	/*
	 * 46: automatic tasks (interface 2.0 step 7, package routines). A
	 * routine's name and its person's words are sealed; its schedule is
	 * when, not what. handled is the run it last took care of, so a run
	 * is never taken twice and one run catches up after the computer was
	 * off. A run is claimed by its routine and its time together (UNIQUE),
	 * so two looks at the same moment start it once.
	 */
	`
	CREATE TABLE IF NOT EXISTS routines (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		kind        TEXT NOT NULL,
		template    TEXT NOT NULL DEFAULT '',
		title       TEXT NOT NULL,
		instruction TEXT NOT NULL DEFAULT '',
		schedule    TEXT NOT NULL,
		enabled     INTEGER NOT NULL DEFAULT 1,
		made_at     TEXT NOT NULL,
		handled     TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE IF NOT EXISTS routine_runs (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		routine_id INTEGER NOT NULL,
		due_at     TEXT NOT NULL,
		started_at TEXT NOT NULL,
		ended_at   TEXT NOT NULL DEFAULT '',
		state      TEXT NOT NULL,
		late       TEXT NOT NULL DEFAULT '',
		result     TEXT NOT NULL DEFAULT '',
		result_bg  TEXT NOT NULL DEFAULT '',
		task_id    INTEGER NOT NULL DEFAULT 0,
		UNIQUE (routine_id, due_at)
	);
	CREATE INDEX IF NOT EXISTS idx_routine_runs_started ON routine_runs(started_at);
	`,

	/*
	 * 47: the model this brain's memory was embedded by, in one row. The
	 * vectors of knowledge_facts carry no model of their own, only their
	 * length, and vectors of two models must never be compared: the store
	 * says which model made them, and only a change of every vector moves
	 * the name (see memoryembedder.go). A model's name: nothing personal.
	 */
	`
	CREATE TABLE IF NOT EXISTS memory_embedder (
		id    INTEGER PRIMARY KEY CHECK (id = 1),
		model TEXT NOT NULL
	);
	`,

	/*
	 * 48: the journal's mark on a conversation and a message (journal.go).
	 *
	 * Every conversation and message is written to a journal on this
	 * computer before it is written to the brain, under a random key that
	 * the row carries too. When the brain's drive comes back after it was
	 * pulled out, or the program was killed between the two, whatever the
	 * journal has and the brain does not is written again, once: the key
	 * says whether it is already there. A random key: nothing personal.
	 */
	`
	ALTER TABLE conversations ADD COLUMN journal_key TEXT;
	ALTER TABLE messages ADD COLUMN journal_key TEXT;
	CREATE UNIQUE INDEX IF NOT EXISTS idx_conversations_journal ON conversations(journal_key) WHERE journal_key IS NOT NULL;
	CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_journal ON messages(journal_key) WHERE journal_key IS NOT NULL;
	`,

	/*
	 * 49: the brain's own numbers (identity.go): the number of this copy
	 * of it, and how far it has been written (its generation). Owner
	 * 14.12.2026: everything has its own number, so a copy made earlier,
	 * or a clone of its drive, is never taken for the brain.
	 */
	`
	CREATE TABLE IF NOT EXISTS brain_identity (
		name  TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	`,

	/*
	 * 50: that this brain is a seat of an office (office.go; 2.0.0, after
	 * its review). The office's state is one file in the brain's folder,
	 * and deleting that file must not shed the office's rules: the store
	 * says a second time whose seat this brain is. One row, sealed.
	 */
	`
	CREATE TABLE IF NOT EXISTS office_seat (
		id     INTEGER PRIMARY KEY CHECK (id = 1),
		marker TEXT NOT NULL
	);
	`,

	/*
	 * 51: which question a deed is of (tool_invocations.id; 0 for a call
	 * nobody was asked about, and for everything from before). A question is
	 * written down when it is asked and once more when it is decided, and the
	 * first went on saying it waits. See Deeds.
	 */
	`
	ALTER TABLE deeds ADD COLUMN invocation_id INTEGER NOT NULL DEFAULT 0;
	CREATE INDEX IF NOT EXISTS idx_deeds_invocation ON deeds(invocation_id) WHERE invocation_id > 0;
	`,

	/*
	 * 52: what the program wrote above an answer, from its records
	 * (package notdone). Kept beside the answer as well as in it: the model
	 * gets it back as a note of the program's, not as words of its own, and
	 * nothing is learned from it.
	 */
	`CREATE TABLE IF NOT EXISTS message_accounts (
		message_id INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
		account    TEXT NOT NULL
	);`,

	/*
	 * 53: how a document was on the disk when it was last read (read_marks:
	 * its size and when it was last written), so that one that changed is
	 * read again; and the memory a card asks about (lessons.about_fact), for
	 * a line its person agreed to and the document no longer says
	 * (changed.go).
	 */
	`
	CREATE TABLE IF NOT EXISTS read_marks (
		source   TEXT PRIMARY KEY,
		size     INTEGER NOT NULL,
		modified TEXT NOT NULL
	);
	ALTER TABLE lessons ADD COLUMN about_fact INTEGER NOT NULL DEFAULT 0;
	`,

	/*
	 * 54: 44 marked every rejected line of a document as its person's no. In
	 * the knowledge folder nothing is asked, so there it was one that memory
	 * held already, and it stood for a no nobody gave: a line two documents
	 * said was lost when the first dropped it (ninth review, 31.12.2026).
	 * Such a mark is taken off. In any other folder it may be a no, and
	 * stays. Only the lines 44 numbered: it gave the first of a reading its
	 * own number, which no later version does, so a no given since is not
	 * touched. Skills are not the knowledge folder's own (NotOwnKnowledge).
	 */
	`
	UPDATE lessons SET declined = 0
	WHERE declined = 1 AND status = 'rejected'
	  AND source LIKE 'reading:@brain/knowledge/%'
	  AND source NOT LIKE 'reading:@brain/knowledge/skills/%'
	  AND source NOT LIKE 'reading:@brain/knowledge/pack-skills/%'
	  AND COALESCE(reading, id) <= (SELECT MAX(id) FROM lessons WHERE reading = id);
	`,

	/*
	 * 55: no version until now put on record that the fourth document to say
	 * a line says it: it was taken for a form. These are the documents of the
	 * knowledge folder they read, each to be looked at once for such a line
	 * (learning/whosays.go), or it is forgotten when the first three drop it.
	 */
	`
	CREATE TABLE IF NOT EXISTS says_unknown (source TEXT PRIMARY KEY);
	INSERT OR IGNORE INTO says_unknown (source)
	SELECT DISTINCT source FROM lessons
	WHERE source LIKE 'reading:@brain/knowledge/%'
	  AND source NOT LIKE 'reading:@brain/knowledge/skills/%'
	  AND source NOT LIKE 'reading:@brain/knowledge/pack-skills/%';
	`,
}

/*
 * Snapshot writes a complete copy of the database to path.
 *
 * VACUUM INTO rather than copying the file: the brain is running while this
 * happens — the learning worker writes, conversations are saved — and copying
 * bytes out from under an open SQLite database produces a file that is
 * plausible, opens without complaint, and is corrupt in the middle where the
 * two halves came from different moments. VACUUM INTO takes a consistent
 * snapshot of one transaction's view, and compacts it on the way out.
 *
 * The destination must not exist; SQLite refuses rather than overwriting,
 * which is the behaviour worth having when the thing at risk is a backup.
 */
func (d *DB) Snapshot(ctx context.Context, path string) error {
	if _, err := d.sql().ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("copying the database to %s: %w", path, err)
	}

	return nil
}

// ErrNotAsLeft is a file at the brain's place without what the brain was
// last seen to hold on its drive: a spare or an older copy, not opened.
var ErrNotAsLeft = errors.New("the file at the brain's place does not hold what the brain was left with")

// heldLine is one line of the journal by its table and key.
type heldLine struct{ table, key string }

// fileHolds reports whether the database file at path holds the line,
// read in place without a change (the line was flushed into the file
// itself before it was noted, so the write-ahead file is not needed).
func fileHolds(path string, h heldLine) bool {
	look, err := sql.Open("sqlite", lookDSN(path, false))
	if err != nil {
		return false
	}
	defer look.Close()

	var n int

	// The table is one of two names written here, never from outside.
	err = look.QueryRow(`SELECT COUNT(*) FROM `+h.table+` WHERE journal_key = ?`, h.key).Scan(&n)

	return err == nil && n > 0
}
