//go:build linux

package docindex

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * What the index costs, measured by hand (never in a normal run):
 *
 *	PN_INDEX_LOAD_CHECK=1 [PN_BG_CHECK_OLLAMA=<address of Ollama>] \
 *	  go test ./internal/brain/docindex/ -run IndexLoad -v -timeout 30m
 *
 * With Ollama (and bge-m3 in it): the second Bulgarian set read and embedded
 * bite by bite into a sealed store, each bite's time and this program's own
 * processor time (the embedding itself is spent in Ollama), then a search
 * warm. Always: a sealed store of some 5 000 passages (the set copied) with
 * made-up 1 024 number vectors, to see what loading it and searching it
 * costs at the size of a few hundred documents.
 */
func TestIndexLoad(t *testing.T) {
	if os.Getenv("PN_INDEX_LOAD_CHECK") != "1" {
		t.Skip("set PN_INDEX_LOAD_CHECK=1 to measure the index")
	}

	set, _ := filepath.Abs(filepath.Join("..", "passages", "testdata", "bg2"))
	ctx := learning.InBackground(context.Background())

	sealed := func(t *testing.T) *store.DB {
		key, err := vault.Generate()
		if err != nil {
			t.Fatal(err)
		}

		db, err := store.OpenSealed(filepath.Join(t.TempDir(), "brain.sqlite"), key)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { db.Close() })

		return db
	}

	if address := os.Getenv("PN_BG_CHECK_OLLAMA"); address != "" {
		db := sealed(t)
		e := llm.NewOllama(address, "", Model)
		e.KeepAlive = "1m"

		root := rootOf(t, set)

		for bite := 1; bite < 100; bite++ {
			cpu := ownCPU()
			started := time.Now()

			b, err := Take(ctx, db, []Root{root}, e, Model, EachBite)
			if err != nil {
				t.Fatal(err)
			}

			if !b.Did() {
				break
			}

			t.Logf("bite %d: read %d, embedded %d in %s (%.0f ms a passage), this program %s of processor, %d left",
				bite, b.Read, b.Embedded, time.Since(started).Round(time.Millisecond),
				float64(time.Since(started).Milliseconds())/float64(max(b.Embedded, 1)),
				(ownCPU() - cpu).Round(time.Millisecond), b.LeftToEmbed)
		}

		x := &Index{DB: db, Model: Model}

		for _, q := range []string{"Колко време преди да напусна трябва да кажа на шефа?", "Колко е депозитът?"} {
			started := time.Now()
			hits, way, err := x.Search(context.Background(), q, e, 5)

			t.Logf("search %q: %d hits, meaning %v, %s (%v)", q, len(hits), way.Meaning, time.Since(started).Round(time.Millisecond), err)
		}
	}

	// Some 5 000 passages, sealed, with vectors.
	db := sealed(t)
	root := rootOf(t, set)

	if _, err := Take(context.Background(), db, []Root{root}, nil, Model, Budget{Documents: 100}); err != nil {
		t.Fatal(err)
	}

	list, _ := db.IndexedPassages(Model)

	var raw []store.DocPassage
	for _, p := range list {
		raw = append(raw, p.DocPassage)
	}

	// Copies of the whole set as further documents, to some 5 000 passages
	// (PN_INDEX_LOAD_PASSAGES for another size).
	want := 5000
	if n, err := strconv.Atoi(os.Getenv("PN_INDEX_LOAD_PASSAGES")); err == nil && n > 0 {
		want = n
	}

	for copy := 1; len(raw)*(copy+1) <= want; copy++ {
		if _, err := db.IndexDocument(0, fmt.Sprintf("/copies/%d/all.txt", copy), 1, time.Now(), raw); err != nil {
			t.Fatal(err)
		}
	}

	random := rand.New(rand.NewSource(1))

	todo, _ := db.PassagesToEmbed(Model, 100000)
	for _, p := range todo {
		v := make([]float32, 1024)
		for i := range v {
			v[i] = random.Float32() - 0.5
		}

		_ = db.SetPassageVector(p.ID, Model, v)
	}

	question := make([]float32, 1024)
	for i := range question {
		question[i] = random.Float32() - 0.5
	}

	fixed := fixedVector(question)

	var before runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&before)

	x := &Index{DB: db, Model: Model}

	cpu := ownCPU()
	started := time.Now()
	_, way, err := x.Search(context.Background(), "Колко е депозитът при наем?", fixed, 5)

	t.Logf("%d passages of %d documents: first search (load, unseal, count words) %s, processor %s (%v)",
		way.Passages, way.Documents, time.Since(started).Round(time.Millisecond), (ownCPU() - cpu).Round(time.Millisecond), err)

	var after runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&after)

	t.Logf("held in memory while loaded: %.1f MB", float64(after.HeapAlloc-before.HeapAlloc)/(1<<20))

	started = time.Now()
	for range 10 {
		_, _, _ = x.Search(context.Background(), "Колко е депозитът при наем?", fixed, 5)
	}

	t.Logf("a search with the index loaded: %s", (time.Since(started) / 10).Round(time.Microsecond))

	started = time.Now()
	for range 10 {
		_, _ = db.PassageIndexGeneration()
	}

	t.Logf("asking whether it changed: %s", (time.Since(started) / 10).Round(time.Microsecond))
}

type fixedVector []float32

func (f fixedVector) Embed(context.Context, string) ([]float32, error) { return f, nil }

func ownCPU() time.Duration {
	var u syscall.Rusage

	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)

	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
