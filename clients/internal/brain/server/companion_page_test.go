package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

/*
 * The parts of the phone's script that only reckon, run as the phone
 * runs them: a recording made into the file the computer's recogniser
 * reads, and which notices are shown for what the computer said.
 */
func TestThePhoneScriptReckonsARecordingAndItsNotices(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	script, err := assets.ReadFile("assets/js/companion.js")
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "companion.js"), script, 0o600); err != nil {
		t.Fatal(err)
	}

	const run = `
global.window = { pnT: (key) => key, pnLang: () => 'bg' };
require('./companion.js');
const c = window.pnCompanion;

// One second at 48 kHz in three uneven pieces: a tone at half volume.
const pieces = [];
let n = 0;
for (const size of [4096, 20000, 23904]) {
    const piece = new Float32Array(size);
    for (let i = 0; i < size; i++, n++) piece[i] = 0.5 * Math.sin(2 * Math.PI * 440 * n / 48000);
    pieces.push(piece);
}

const samples = c.resample(pieces, 48000);
const file = Buffer.from(c.wav(samples, c.RATE));

let peak = 0;
for (let i = 44; i < file.length; i += 2) peak = Math.max(peak, Math.abs(file.readInt16LE(i)));

// Too loud is cut at the top, not wrapped round to the bottom.
const loud = Buffer.from(c.wav(new Float32Array([2, -2, 1, -1, 0]), c.RATE));

const told = { started: false, waiting: {}, answer: 0 };
const first = c.notices({ waiting: [{ id: 1, summary: 'Send the mail?', summary_bg: 'Да изпратя ли писмото?' }], answer: 7 }, told, 'bg');
const same = c.notices({ waiting: [{ id: 1, summary: 'Send the mail?' }], answer: 7 }, told, 'bg');
const more = c.notices({ waiting: [{ id: 1, summary: 'x' }, { id: 2, summary: 'Delete the file?', summary_bg: 'Да изтрия ли файла?' }], answer: 9 }, told, 'bg');
const english = c.notices({ waiting: [{ id: 3, summary: 'Write the note?' }], answer: 9 }, told, 'en');
const nothing = c.notices({}, told, 'en');

console.log(JSON.stringify({
    rate: c.RATE, samples: samples.length,
    riff: file.toString('latin1', 0, 4), wave: file.toString('latin1', 8, 12),
    size: file.readUInt32LE(4), fmt: file.readUInt16LE(20), channels: file.readUInt16LE(22),
    hz: file.readUInt32LE(24), bits: file.readUInt16LE(34), data: file.readUInt32LE(40), length: file.length,
    peak,
    loud: [loud.readInt16LE(44), loud.readInt16LE(46), loud.readInt16LE(48), loud.readInt16LE(50), loud.readInt16LE(52)],
    same16k: c.resample([new Float32Array([0.1, 0.2])], 16000).length,
    first, same, more, english, nothing,
}));
`

	if err := os.WriteFile(filepath.Join(dir, "run.js"), []byte(run), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("node", "run.js")
	cmd.Dir = dir

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	type notice struct{ Tag, Title, Body string }

	var got struct {
		Rate, Samples                               int
		Riff, Wave                                  string
		Size, Fmt, Channels, Hz, Bits, Data, Length int
		Peak                                        int
		Loud                                        []int
		Same16k                                     int
		First, Same, More, English, Nothing         []notice
	}

	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	// One second of sound is one second of file, in the shape the
	// recogniser reads: PCM, one channel, 16 kHz, 16 bits.
	if got.Rate != 16000 || got.Samples != 16000 {
		t.Errorf("one second at 48 kHz became %d samples at %d", got.Samples, got.Rate)
	}

	if got.Riff != "RIFF" || got.Wave != "WAVE" || got.Fmt != 1 || got.Channels != 1 || got.Hz != 16000 || got.Bits != 16 {
		t.Errorf("the file's own words: %+v", got)
	}

	if got.Data != 32000 || got.Length != 32044 || got.Size != 32036 {
		t.Errorf("the lengths it states are %d, %d of %d bytes", got.Size, got.Data, got.Length)
	}

	// A tone at half volume is still about half volume: not silence, not cut.
	if got.Peak < 14000 || got.Peak > 16500 {
		t.Errorf("a tone at half volume peaks at %d of 32767", got.Peak)
	}

	if len(got.Loud) != 5 || got.Loud[0] != 32767 || got.Loud[1] != -32768 || got.Loud[2] != 32767 || got.Loud[3] != -32768 || got.Loud[4] != 0 {
		t.Errorf("sound too loud became %v", got.Loud)
	}

	if got.Same16k != 2 {
		t.Errorf("sound already at 16 kHz was changed: %d samples of 2", got.Same16k)
	}

	// The first look is not news: it is what was there when the page was left.
	if len(got.First) != 0 || len(got.Same) != 0 {
		t.Errorf("what was already there was told: %v %v", got.First, got.Same)
	}

	// Then one notice for the card that is new, in the person's language,
	// and one for the newer answer, with none of its words.
	if len(got.More) != 2 || got.More[0].Tag != "waiting-2" || got.More[0].Body != "Да изтрия ли файла?" || got.More[0].Title != "app.n.waitTitle" ||
		got.More[1].Tag != "answer" || got.More[1].Body != "app.n.answerBody" {
		t.Errorf("for a new card and a new answer: %+v", got.More)
	}

	if len(got.English) != 1 || got.English[0].Body != "Write the note?" {
		t.Errorf("in English: %+v", got.English)
	}

	if len(got.Nothing) != 0 {
		t.Errorf("an answer with nothing in it made notices: %+v", got.Nothing)
	}
}

/*
 * A note written on the out-of-reach page (Pro) is kept as typed, short
 * of what a phone keeps; the oldest is never pushed out for a new one,
 * and storage in any state reads as a list.
 */
func TestTheOutOfReachPageKeepsNotesWithinItsLimits(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	script, err := assets.ReadFile("assets/js/offline.js")
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "offline.js"), script, 0o600); err != nil {
		t.Fatal(err)
	}

	const run = `
global.window = {};
require('./offline.js');
const a = window.pnAway;

let list = a.add([], '  Call the plumber  ', 't1', 'n1');
const empty = a.add(list, '   ', 't2', 'n2');
const long = a.add(list, 'я'.repeat(5000), 't3', 'n3');

let full = [];
for (let i = 0; i < 60; i++) full = a.add(full, 'note ' + i, 't', 'f' + i);

const store = (value) => ({ getItem: () => value });

console.log(JSON.stringify({
    first: list,
    emptyAdded: empty.length,
    longLetters: long[1].text.length,
    full: full.length,
    oldest: full[0].text,
    newest: full[full.length - 1].text,
    broken: a.read(store('{not json')),
    notAList: a.read(store('{"a":1}')),
    mixed: a.read(store('[{"id":"x","text":"kept"},{"id":5,"text":"no"},null,"word"]')),
    none: a.read(store(null)),
}));
`

	cmd := exec.Command("node", "-e", run)
	cmd.Dir = dir

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	var got struct {
		First []struct {
			ID, Text, At string
		}
		EmptyAdded, LongLetters, Full int
		Oldest, Newest                string
		Broken, NotAList, None        []any
		Mixed                         []struct{ ID, Text string }
	}

	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if len(got.First) != 1 || got.First[0].Text != "Call the plumber" || got.First[0].ID != "n1" || got.First[0].At != "t1" {
		t.Errorf("a note: %+v", got.First)
	}

	if got.EmptyAdded != 1 || got.LongLetters != 2000 {
		t.Errorf("an empty note made %d, an endless one kept %d letters", got.EmptyAdded, got.LongLetters)
	}

	if got.Full != 50 || got.Oldest != "note 0" || got.Newest != "note 49" {
		t.Errorf("a full phone: %d notes, from %q to %q", got.Full, got.Oldest, got.Newest)
	}

	if len(got.Broken) != 0 || len(got.NotAList) != 0 || len(got.None) != 0 || len(got.Mixed) != 1 || got.Mixed[0].Text != "kept" {
		t.Errorf("storage in a bad state: %v %v %v %+v", got.Broken, got.NotAList, got.None, got.Mixed)
	}
}
