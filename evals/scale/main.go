//go:build postgres

// Set aside by F2 (decision 0012): this benchmark measures the PostgreSQL deployment and is built only with
// -tags postgres. F2's gate re-measures the 100,000-note scale run on SQLite with a new harness.

// Command scale measures Mindmax search, indexing and the Phase 3 upgrade on a synthetic multi-account corpus
// (plan: 25 accounts, 100,000 notes, 2 CPU / 4 GB). It runs the application's own code (migrations, keyword search,
// the semantic indexer and retriever) against a disposable, empty PostgreSQL database. Embeddings come from a
// deterministic stand-in, so the results describe database cost, never retrieval quality.
//
// Use evals/scale/run.sh, which creates and removes the resource-limited container.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/grejojoby/mindmax/db"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/search"
	"github.com/grejojoby/mindmax/internal/semantic"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Vocabulary. Words are drawn with a Zipf-like skew so that queries cover common and rare terms.
var (
	english  = strings.Fields("meeting budget review quarter marketing sales forecast vendor contract invoice hiring roadmap launch design customer support release testing migration database server latency storage backup security audit policy training onboarding feedback retrospective sprint planning estimate deadline priority owner decision risk issue dependency deployment monitoring alert incident report summary analysis metric target revenue cost pricing partner proposal agenda minutes action follow schedule travel office laptop license renewal compliance privacy research experiment prototype interview candidate offer salary bonus holiday team project milestone delivery quality bug feature request approval document template workflow automation integration dashboard calendar reminder note draft final")
	hindi    = strings.Fields("बैठक बजट समीक्षा तिमाही बिक्री पूर्वानुमान विक्रेता अनुबंध चालान भर्ती योजना ग्राहक सहायता रिलीज़ परीक्षण सर्वर भंडारण सुरक्षा नीति प्रशिक्षण प्रतिक्रिया प्राथमिकता निर्णय जोखिम समस्या रिपोर्ट सारांश विश्लेषण लक्ष्य राजस्व लागत मूल्य साझेदार प्रस्ताव कार्यसूची कार्रवाई कार्यक्रम यात्रा कार्यालय नवीनीकरण अनुपालन गोपनीयता शोध प्रयोग साक्षात्कार उम्मीदवार वेतन छुट्टी टीम परियोजना गुणवत्ता अनुरोध स्वीकृति दस्तावेज़ चर्चा हुई में की और के लिए है था")
	hinglish = strings.Fields("kal aaj meeting mein budget discuss kiya sab log the review karna hai vendor se baat hui contract sign hoga invoice bhejna hai hiring ke liye interview rakha roadmap final karo launch agle hafte design dekh lo customer ka feedback aaya support ticket band karo release test karna server slow hai backup lena zaroori security check karo report bana do summary bhejo target poora hua revenue badha cost kam karo pricing tay karo proposal bhejna agenda ready hai action items likho schedule update karo")
	langs    = [][]string{english, hindi, hinglish}
)

type report struct {
	Started        time.Time         `json:"started"`
	Finished       time.Time         `json:"finished"`
	Config         map[string]any    `json:"config"`
	Postgres       map[string]string `json:"postgres"`
	Corpus         map[string]any    `json:"corpus"`
	Upgrade        map[string]any    `json:"upgrade"`
	Sizes          map[string]int64  `json:"sizesBytes"`
	Keyword        latency           `json:"keyword"`
	KeywordBurst   latency           `json:"keywordBurst5"`
	Indexing       map[string]any    `json:"indexing"`
	Meaning        latency           `json:"meaning"`
	MeaningSkipped []string          `json:"meaningSkippedAccounts"`
	Hybrid         latency           `json:"hybridSequential"`
	Client         map[string]int64  `json:"benchmarkProcess"`
	Notes          []string          `json:"notes"`
}

type latency struct {
	Count  int     `json:"count"`
	P50ms  float64 `json:"p50ms"`
	P95ms  float64 `json:"p95ms"`
	MaxMs  float64 `json:"maxMs"`
	MeanMs float64 `json:"meanMs"`
	Errors int     `json:"errors"`
	raw    []time.Duration
}

func (l *latency) add(d time.Duration) { l.raw = append(l.raw, d) }
func (l *latency) done() {
	l.Count = len(l.raw)
	if l.Count == 0 {
		return
	}
	s := append([]time.Duration(nil), l.raw...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	ms := func(d time.Duration) float64 { return math.Round(float64(d)/1e4) / 100 }
	var sum time.Duration
	for _, d := range s {
		sum += d
	}
	l.P50ms, l.P95ms, l.MaxMs = ms(s[(len(s)-1)/2]), ms(s[int(math.Ceil(0.95*float64(len(s))))-1]), ms(s[len(s)-1])
	l.MeanMs = ms(sum / time.Duration(len(s)))
}

func main() {
	url := flag.String("database-url", os.Getenv("MINDMAX_SCALE_DATABASE_URL"), "disposable, empty database")
	notesN := flag.Int("notes", 100000, "total notes")
	accounts := flag.Int("accounts", 25, "accounts")
	heavy := flag.Float64("heavy-share", 0.12, "share of all notes owned by the first account")
	dims := flag.Int("dims", 1536, "stand-in embedding dimensions")
	perAccount := flag.Int("queries", 8, "queries per account and kind")
	out := flag.String("out", "", "report path (must not exist)")
	seed := flag.Int64("seed", 1, "random seed")
	flag.Parse()
	if *url == "" || *out == "" {
		fail(errors.New("set -database-url (or MINDMAX_SCALE_DATABASE_URL) and -out"))
	}
	if _, err := os.Stat(*out); err == nil {
		fail(fmt.Errorf("%s exists; reports are never overwritten", *out))
	}
	ctx := context.Background()
	rep := &report{Started: time.Now().UTC(), Config: map[string]any{"notes": *notesN, "accounts": *accounts, "heavyShare": *heavy, "dims": *dims, "queriesPerAccount": *perAccount, "seed": *seed}}
	store, err := database.Open(ctx, *url)
	check(err)
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	check(pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count))
	if count != 0 {
		fail(errors.New("refusing a database whose public schema is not empty"))
	}
	rep.Postgres = settings(ctx, pool)

	// 1. The schema before Phase 3 (migrations 1–17), then the corpus.
	all := embedded()
	check(apply(ctx, pool, all[:17], true))
	rng := rand.New(rand.NewSource(*seed))
	step("loading corpus")
	rep.Corpus = load(ctx, pool, rng, *notesN, *accounts, *heavy)
	_, err = pool.Exec(ctx, `ANALYZE`)
	check(err)

	// 2. The Phase 3 upgrade exactly as `mindmax migrate` runs it (one transaction, the runner's own timeout).
	step("upgrading")
	t0 := time.Now()
	err = store.Migrate(ctx)
	rep.Upgrade = map[string]any{"from": 17, "to": len(all), "runnerSeconds": time.Since(t0).Seconds(), "runnerOK": err == nil}
	if err != nil {
		rep.Upgrade["runnerError"] = err.Error()
		step("runner failed (" + err.Error() + "); applying without the runner's timeout to continue")
		t1 := time.Now()
		check(apply(ctx, pool, all[17:], false))
		rep.Upgrade["withoutTimeoutSeconds"] = time.Since(t1).Seconds()
	}
	check(store.Ready(ctx))
	_, err = pool.Exec(ctx, `ANALYZE`)
	check(err)

	// 3. Keyword search, sequential and in bursts of five.
	principals := make([]identity.Principal, *accounts)
	for i := range principals {
		principals[i] = identity.Principal{UserID: fmt.Sprintf("user%02d", i), WorkspaceID: fmt.Sprintf("workspace%02d", i)}
	}
	queries := makeQueries(rng, *perAccount)
	h := &search.Handler{Pool: pool}
	step("keyword search")
	for _, p := range principals { // warm-up pass, not measured
		_, _ = h.Search(ctx, p, queries[0], 20)
	}
	for _, p := range principals {
		for _, q := range queries {
			t := time.Now()
			if _, err := h.Search(ctx, p, q, 20); err != nil {
				rep.Keyword.Errors++
			}
			rep.Keyword.add(time.Since(t))
		}
	}
	rep.Keyword.done()
	var mu sync.Mutex
	for round := 0; round < 40; round++ {
		var wg sync.WaitGroup
		for k := 0; k < 5; k++ {
			wg.Add(1)
			go func(k int) {
				defer wg.Done()
				p, q := principals[(round*5+k)%len(principals)], queries[(round+k)%len(queries)]
				t := time.Now()
				_, err := h.Search(ctx, p, q, 20)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					rep.KeywordBurst.Errors++
				}
				rep.KeywordBurst.add(time.Since(t))
			}(k)
		}
		wg.Wait()
	}
	rep.KeywordBurst.done()

	// 4. Index every live note with one worker, as the server does, using the stand-in embedder.
	model := fmt.Sprintf("stand-in-%d", *dims)
	cfg := func(context.Context, string) (meetings.ProviderConfig, error) {
		return meetings.ProviderConfig{Model: model}, nil
	}
	embed := func(_ context.Context, _ meetings.ProviderConfig, in []string) ([][]float32, error) {
		out := make([][]float32, len(in))
		for i, s := range in {
			out[i] = vector(s, *dims)
		}
		return out, nil
	}
	step("indexing")
	ix := &semantic.Indexer{Pool: pool, Config: cfg, Embed: embed}
	t0 = time.Now()
	indexed := 0
	for {
		found, err := ix.RunOnce(ctx)
		check(err)
		if !found {
			break
		}
		indexed++
		if indexed%5000 == 0 {
			step(fmt.Sprintf("indexed %d notes in %.0fs", indexed, time.Since(t0).Seconds()))
		}
	}
	elapsed := time.Since(t0).Seconds()
	var chunks, failed int64
	check(pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_note_chunks`).Scan(&chunks))
	check(pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_embedding_queue`).Scan(&failed))
	rep.Indexing = map[string]any{"notes": indexed, "chunks": chunks, "seconds": elapsed, "notesPerSecond": float64(indexed) / elapsed, "chunksPerSecond": float64(chunks) / elapsed, "leftInQueue": failed, "workers": 1, "embedder": "deterministic stand-in (no provider time)"}
	per := map[string]int64{}
	rows, err := pool.Query(ctx, `SELECT owner_id, count(*) FROM public.mindmax_note_chunks GROUP BY 1`)
	check(err)
	for rows.Next() {
		var u string
		var n int64
		check(rows.Scan(&u, &n))
		per[u] = n
	}
	rows.Close()
	rep.Indexing["chunksPerAccount"] = per
	_, err = pool.Exec(ctx, `ANALYZE`)
	check(err)

	// 5. Meaning retrieval (exact cosine over the account's current chunks) and keyword+meaning in sequence.
	step("meaning search")
	r := &semantic.Retriever{Pool: pool, Config: cfg, Embed: embed}
	for _, p := range principals {
		skipped := false
		for _, q := range queries {
			t := time.Now()
			_, err := r.Search(ctx, p, q, 60)
			d := time.Since(t)
			if errors.Is(err, semantic.ErrTooMany) {
				skipped = true
				continue
			}
			if err != nil {
				rep.Meaning.Errors++
			}
			rep.Meaning.add(d)
			t = time.Now()
			_, err1 := h.Search(ctx, p, q, 20)
			_, err2 := r.Search(ctx, p, q, 60) // the query vector is cached now, as on a repeated search
			if err1 != nil || err2 != nil {
				rep.Hybrid.Errors++
			}
			rep.Hybrid.add(time.Since(t))
		}
		if skipped {
			rep.MeaningSkipped = append(rep.MeaningSkipped, fmt.Sprintf("%s (%d chunks > 20,000)", p.UserID, per[p.UserID]))
		}
	}
	rep.Meaning.done()
	rep.Hybrid.done()

	rep.Sizes = sizes(ctx, pool)
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	rep.Client = map[string]int64{"maxRSS": ru.Maxrss, "goSys": int64(ms.Sys)}
	rep.Notes = []string{
		"Synthetic templated text and stand-in vectors: latency and size only, never search quality.",
		"Times are measured in the benchmark process and include the pgx round trip, not HTTP or JSON.",
		"hybridSequential is keyword search followed by meaning retrieval with a cached query vector; the title lookup for meaning-only notes and RRF merge are excluded.",
		"maxRSS is bytes on macOS and kilobytes on Linux (getrusage).",
	}
	rep.Finished = time.Now().UTC()
	b, _ := json.MarshalIndent(rep, "", "  ")
	check(os.WriteFile(*out, append(b, '\n'), 0o644))
	step("wrote " + *out)
}

type migration struct {
	version  int
	sql, sum string
}

// embedded reads the shipped migrations the way the runner does (same order and checksums).
func embedded() []migration {
	entries, err := db.Migrations.ReadDir("migrations")
	check(err)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var out []migration
	for _, e := range entries {
		b, err := db.Migrations.ReadFile("migrations/" + e.Name())
		check(err)
		v, err := strconv.Atoi(strings.SplitN(e.Name(), "_", 2)[0])
		check(err)
		sum := sha256.Sum256(b)
		out = append(out, migration{v, string(b), hex.EncodeToString(sum[:])})
	}
	return out
}

func apply(ctx context.Context, pool *pgxpool.Pool, ms []migration, ledger bool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if ledger {
		if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.mindmax_schema_migrations (version integer PRIMARY KEY, checksum text NOT NULL)`); err != nil {
			return err
		}
	}
	for _, m := range ms {
		if _, err = tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("migration %d: %w", m.version, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_schema_migrations VALUES($1,$2)`, m.version, m.sum); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// load creates the accounts and notes. Lengths are log-normal (median about 700 characters); 2% of notes are in the
// trash. Each note is mostly one language, with some mixed notes.
func load(ctx context.Context, pool *pgxpool.Pool, rng *rand.Rand, total, accounts int, heavy float64) map[string]any {
	for i := 0; i < accounts; i++ {
		u, ws := fmt.Sprintf("user%02d", i), fmt.Sprintf("workspace%02d", i)
		_, err := pool.Exec(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$1||'@example.invalid','x','x')`, u)
		check(err)
		_, err = pool.Exec(ctx, `INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$1)`, ws)
		check(err)
		_, err = pool.Exec(ctx, `INSERT INTO public.mindmax_memberships VALUES($1,$2,'owner')`, u, ws)
		check(err)
	}
	owner := func(i int) int {
		if float64(i) < heavy*float64(total) {
			return 0
		}
		return 1 + i%(accounts-1)
	}
	var chars, maxChars int64
	trashed := 0
	perOwner := map[string]int{}
	const batch = 2000
	for start := 0; start < total; start += batch {
		var rows [][]any
		for i := start; i < start+batch && i < total; i++ {
			o := owner(i)
			lang := rng.Intn(3)
			n := int(math.Min(30000, math.Max(40, math.Exp(rng.NormFloat64()*1.0+math.Log(700)))))
			var paras []any
			written := 0
			for written < n {
				l := lang
				if rng.Float64() < 0.15 {
					l = rng.Intn(3)
				}
				s := sentence(rng, langs[l], 6+rng.Intn(14))
				written += len([]rune(s))
				paras = append(paras, map[string]any{"type": "paragraph", "attrs": map[string]any{"id": uuid(rng)}, "content": []any{map[string]any{"type": "text", "text": s}}})
			}
			chars += int64(written)
			if int64(written) > maxChars {
				maxChars = int64(written)
			}
			content, _ := json.Marshal(map[string]any{"type": "doc", "content": paras})
			var deleted any
			if rng.Float64() < 0.02 {
				deleted = time.Now().UTC()
				trashed++
			}
			u := fmt.Sprintf("user%02d", o)
			perOwner[u]++
			title := sentence(rng, langs[lang], 2+rng.Intn(4))
			hash := sha256.Sum256(content)
			rows = append(rows, []any{uuid(rng), u, fmt.Sprintf("workspace%02d", o), title, 1, content, int64(1), uuid(rng), hash[:], deleted})
		}
		_, err := pool.CopyFrom(ctx, pgx.Identifier{"public", "mindmax_notes"}, []string{"id", "owner_id", "workspace_id", "title", "schema_version", "content", "revision", "latest_mutation_id", "latest_payload_hash", "deleted_at"}, pgx.CopyFromRows(rows))
		check(err)
	}
	return map[string]any{"notes": total, "trashed": trashed, "textChars": chars, "meanChars": chars / int64(total), "maxChars": maxChars, "notesPerAccount": perOwner}
}

func sentence(rng *rand.Rand, vocab []string, words int) string {
	w := make([]string, words)
	for i := range w {
		// Zipf-like: low indexes are common.
		w[i] = vocab[int(math.Min(float64(len(vocab)-1), math.Floor(math.Pow(rng.Float64(), 2.2)*float64(len(vocab)))))]
	}
	s := strings.Join(w, " ")
	if len(vocab) == len(hindi) && &vocab[0] == &hindi[0] {
		return s + "।"
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// makeQueries mixes common and rare single words, two-word queries and typing prefixes in all three languages.
func makeQueries(rng *rand.Rand, n int) []string {
	var qs []string
	for len(qs) < n {
		v := langs[len(qs)%3]
		switch rng.Intn(4) {
		case 0:
			qs = append(qs, v[rng.Intn(10)]) // common
		case 1:
			qs = append(qs, v[len(v)/2+rng.Intn(len(v)/2)]) // rare
		case 2:
			qs = append(qs, v[rng.Intn(len(v))]+" "+v[rng.Intn(len(v))])
		default:
			r := []rune(v[rng.Intn(len(v))])
			qs = append(qs, string(r[:min(len(r), 3)]))
		}
	}
	return qs
}

func vector(s string, dims int) []float32 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	r := rand.New(rand.NewSource(int64(h.Sum64())))
	v := make([]float32, dims)
	for i := range v {
		v[i] = float32(r.NormFloat64())
	}
	return v
}

func uuid(rng *rand.Rand) string {
	b := make([]byte, 16)
	rng.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func settings(ctx context.Context, pool *pgxpool.Pool) map[string]string {
	out := map[string]string{}
	rows, err := pool.Query(ctx, `SELECT name, setting||coalesce(unit,'') FROM pg_settings WHERE name IN ('server_version','shared_buffers','work_mem','maintenance_work_mem','effective_cache_size','max_parallel_workers_per_gather','max_connections')`)
	check(err)
	defer rows.Close()
	for rows.Next() {
		var k, v string
		check(rows.Scan(&k, &v))
		out[k] = v
	}
	return out
}

func sizes(ctx context.Context, pool *pgxpool.Pool) map[string]int64 {
	out := map[string]int64{}
	for name, q := range map[string]string{
		"database":         `SELECT pg_database_size(current_database())`,
		"notesTotal":       `SELECT pg_total_relation_size('public.mindmax_notes')`,
		"notesSearchIndex": `SELECT pg_relation_size('public.mindmax_notes_search')`,
		"chunksTotal":      `SELECT pg_total_relation_size('public.mindmax_note_chunks')`,
		"syncChangesTotal": `SELECT pg_total_relation_size('public.mindmax_sync_changes')`,
	} {
		var n int64
		check(pool.QueryRow(ctx, q).Scan(&n))
		out[name] = n
	}
	return out
}

func step(s string) { fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format("15:04:05"), s) }
func check(err error) {
	if err != nil {
		fail(err)
	}
}
func fail(err error) {
	fmt.Fprintln(os.Stderr, "scale:", err)
	os.Exit(1)
}
