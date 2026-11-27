// Command soak drives a running Mindmax server with a steady mix of everyday requests for a set time and records,
// minute by minute, latency percentiles, errors, the server's memory and the database container's memory (P6.4).
// It signs up a fresh account on an empty installation (or signs in with MINDMAX_SOAK_EMAIL/PASSWORD), seeds notes,
// then runs workers that save, read, list, search and record views. Output: a JSON report and a Markdown summary.
//
//	go run ./scripts/soak -url http://127.0.0.1:9767 -duration 8h -workers 6 -notes 2000 \
//	  -server-pid PID -db-container NAME -out soak-report
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	mrand "math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type sample struct {
	op      string
	latency time.Duration
	ok      bool
}

// Minute is one window of the report.
type Minute struct {
	At          time.Time                  `json:"at"`
	Ops         map[string]OpStats         `json:"ops"`
	ServerRSSMB float64                    `json:"serverRssMb"`
	DBMemMB     float64                    `json:"dbMemMb"`
	DBCPU       float64                    `json:"dbCpuPercent"`
	Errors      int                        `json:"errors"`
	extra       map[string][]time.Duration // latencies, kept until the window closes
}

// OpStats summarises one operation in one window.
type OpStats struct {
	Count int     `json:"count"`
	Fail  int     `json:"fail"`
	P50ms float64 `json:"p50ms"`
	P95ms float64 `json:"p95ms"`
	P99ms float64 `json:"p99ms"`
}

type client struct {
	base string
	http *http.Client
}

func (c *client) do(method, path string, body any, out any) (int, error) {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, r)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Mindmax-Request", "1")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if out != nil && len(data) > 0 {
		_ = json.Unmarshal(data, out)
	}
	return resp.StatusCode, nil
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

var words = strings.Fields("budget launch meeting plan hiring review roadmap बजट बैठक योजना kal meeting mein design notes customer interview release quarterly metrics")

func doc(n int) map[string]any {
	var blocks []any
	for i := 0; i < n; i++ {
		var sb strings.Builder
		for j := 0; j < 12; j++ {
			sb.WriteString(words[mrand.IntN(len(words))] + " ")
		}
		blocks = append(blocks, map[string]any{"type": "paragraph", "attrs": map[string]any{"id": uuid()}, "content": []any{map[string]any{"type": "text", "text": sb.String()}}})
	}
	return map[string]any{"type": "doc", "content": blocks}
}

type note struct {
	mu       sync.Mutex
	id       string
	revision int64
}

func main() {
	base := flag.String("url", "http://127.0.0.1:9767", "server address")
	duration := flag.Duration("duration", 10*time.Minute, "how long to run")
	workers := flag.Int("workers", 6, "concurrent workers")
	seed := flag.Int("notes", 500, "notes to create first")
	pace := flag.Duration("pace", 250*time.Millisecond, "pause between one worker's requests")
	pid := flag.Int("server-pid", 0, "the server's process id, for its memory")
	dbContainer := flag.String("db-container", "", "the database container, for its memory")
	out := flag.String("out", "soak-report", "output file prefix")
	flag.Parse()

	jar, _ := cookiejar.New(nil)
	c := &client{base: strings.TrimRight(*base, "/"), http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	if err := signIn(c); err != nil {
		fmt.Fprintln(os.Stderr, "soak:", err)
		os.Exit(1)
	}
	notes := make([]*note, 0, *seed)
	for i := 0; i < *seed; i++ {
		id := uuid()
		code, err := c.do("PUT", "/api/v1/notes/"+id, map[string]any{"mutationId": uuid(), "expectedRevision": 0, "title": fmt.Sprintf("Soak note %d %s", i, words[i%len(words)]), "schemaVersion": 1, "content": doc(8)}, nil)
		if err != nil || code != 200 {
			fmt.Fprintf(os.Stderr, "soak: seeding note %d: %d %v\n", i, code, err)
			os.Exit(1)
		}
		notes = append(notes, &note{id: id, revision: 1})
	}
	fmt.Fprintf(os.Stderr, "seeded %d notes; running %v with %d workers\n", len(notes), *duration, *workers)

	samples := make(chan sample, 4096)
	stop := time.Now().Add(*duration)
	var wg sync.WaitGroup
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(stop) {
				op(c, notes, samples)
				time.Sleep(*pace)
			}
		}()
	}
	go func() { wg.Wait(); close(samples) }()

	var minutes []Minute
	cur := Minute{At: time.Now().UTC().Truncate(time.Second), Ops: map[string]OpStats{}, extra: map[string][]time.Duration{}}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	flushMinute := func() {
		for name, lat := range cur.extra {
			s := cur.Ops[name]
			sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
			s.P50ms, s.P95ms, s.P99ms = pct(lat, 0.50), pct(lat, 0.95), pct(lat, 0.99)
			cur.Ops[name] = s
		}
		cur.ServerRSSMB = rss(*pid)
		cur.DBMemMB, cur.DBCPU = dockerStats(*dbContainer)
		minutes = append(minutes, cur)
		writeReport(*out, minutes, *workers, len(notes), *duration)
		cur = Minute{At: time.Now().UTC().Truncate(time.Second), Ops: map[string]OpStats{}, extra: map[string][]time.Duration{}}
	}
	for {
		select {
		case s, ok := <-samples:
			if !ok {
				flushMinute()
				return
			}
			st := cur.Ops[s.op]
			st.Count++
			if !s.ok {
				st.Fail++
				cur.Errors++
			}
			cur.Ops[s.op] = st
			cur.extra[s.op] = append(cur.extra[s.op], s.latency)
		case <-tick.C:
			flushMinute()
		}
	}
}

func signIn(c *client) error {
	email, password := os.Getenv("MINDMAX_SOAK_EMAIL"), os.Getenv("MINDMAX_SOAK_PASSWORD")
	if email == "" {
		email, password = "soak-"+uuid()[:8]+"@example.invalid", uuid()
		code, err := c.do("POST", "/api/v1/setup", map[string]string{"name": "Soak", "email": email, "password": password, "workspaceName": "Soak"}, nil)
		if err != nil || (code != 200 && code != 201) {
			return fmt.Errorf("setup needs an empty installation (or set MINDMAX_SOAK_EMAIL/PASSWORD): %d %v", code, err)
		}
		return nil
	}
	code, err := c.do("POST", "/api/v1/login", map[string]string{"email": email, "password": password}, nil)
	if err != nil || code != 200 {
		return fmt.Errorf("sign-in: %d %v", code, err)
	}
	return nil
}

// op runs one request of the mix: 30% save, 30% read, 15% navigation, 15% search, 10% recent view.
func op(c *client, notes []*note, out chan<- sample) {
	n := notes[mrand.IntN(len(notes))]
	start := time.Now()
	var name string
	ok := false
	switch r := mrand.IntN(100); {
	case r < 30:
		name = "save"
		n.mu.Lock()
		var resp struct {
			Note struct {
				Revision int64 `json:"revision"`
			} `json:"note"`
		}
		code, err := c.do("PUT", "/api/v1/notes/"+n.id, map[string]any{"mutationId": uuid(), "expectedRevision": n.revision, "title": "Soak note " + strconv.Itoa(mrand.IntN(1e6)), "schemaVersion": 1, "content": doc(8)}, &resp)
		ok = err == nil && code == 200
		if ok {
			n.revision = resp.Note.Revision
		}
		n.mu.Unlock()
	case r < 60:
		name = "read"
		code, err := c.do("GET", "/api/v1/notes/"+n.id, nil, nil)
		ok = err == nil && code == 200
	case r < 75:
		name = "navigation"
		code, err := c.do("GET", "/api/v1/navigation?parentId=root", nil, nil)
		ok = err == nil && code == 200
	case r < 90:
		name = "search"
		code, err := c.do("GET", "/api/v1/search?q="+words[mrand.IntN(len(words))], nil, nil)
		ok = err == nil && code == 200
	default:
		name = "view"
		code, err := c.do("POST", "/api/v1/navigation/"+n.id+"/view", map[string]any{}, nil)
		ok = err == nil && code == 200
	}
	out <- sample{op: name, latency: time.Since(start), ok: ok}
}

func pct(sorted []time.Duration, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(math.Ceil(p*float64(len(sorted)))) - 1
	if i < 0 {
		i = 0
	}
	return float64(sorted[i].Microseconds()) / 1000
}

func rss(pid int) float64 {
	if pid == 0 {
		return 0
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	kb, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return kb / 1024
}

func dockerStats(container string) (memMB, cpu float64) {
	if container == "" {
		return 0, 0
	}
	out, err := exec.Command("docker", "stats", "--no-stream", "--format", "{{.MemUsage}}|{{.CPUPerc}}", container).Output()
	if err != nil {
		return 0, 0
	}
	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	if len(parts) != 2 {
		return 0, 0
	}
	used := strings.TrimSpace(strings.Split(parts[0], "/")[0])
	mult := 1.0
	switch {
	case strings.HasSuffix(used, "GiB"):
		mult, used = 1024, strings.TrimSuffix(used, "GiB")
	case strings.HasSuffix(used, "MiB"):
		used = strings.TrimSuffix(used, "MiB")
	case strings.HasSuffix(used, "KiB"):
		mult, used = 1.0/1024, strings.TrimSuffix(used, "KiB")
	}
	v, _ := strconv.ParseFloat(used, 64)
	c, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(parts[1]), "%"), 64)
	return v * mult, c
}

func writeReport(prefix string, minutes []Minute, workers, notes int, planned time.Duration) {
	data, _ := json.MarshalIndent(map[string]any{"workers": workers, "notes": notes, "planned": planned.String(), "minutes": minutes}, "", " ")
	_ = os.WriteFile(prefix+".json", data, 0o644)
	_ = os.WriteFile(prefix+".md", []byte(summary(minutes, workers, notes, planned)), 0o644)
}

func summary(minutes []Minute, workers, notes int, planned time.Duration) string {
	if len(minutes) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Soak run\n\n%s to %s (%d minutes of %s planned), %d workers, %d seeded notes.\n\n",
		minutes[0].At.Format(time.RFC3339), minutes[len(minutes)-1].At.Format(time.RFC3339), len(minutes), planned, workers, notes)
	total, fails := map[string]int{}, map[string]int{}
	var worstP95 = map[string]float64{}
	for _, m := range minutes {
		for k, s := range m.Ops {
			total[k] += s.Count
			fails[k] += s.Fail
			worstP95[k] = math.Max(worstP95[k], s.P95ms)
		}
	}
	var ops []string
	for k := range total {
		ops = append(ops, k)
	}
	sort.Strings(ops)
	b.WriteString("| Operation | Requests | Failed | First-minute p95 (ms) | Last-minute p95 (ms) | Worst-minute p95 (ms) |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, k := range ops {
		fmt.Fprintf(&b, "| %s | %d | %d | %.1f | %.1f | %.1f |\n", k, total[k], fails[k], minutes[0].Ops[k].P95ms, fullLast(minutes).Ops[k].P95ms, worstP95[k])
	}
	first, last := minutes[0], minutes[len(minutes)-1]
	// The final window is usually partial; compare with the last one that ran a full minute.
	if len(minutes) > 1 && opsIn(last) < opsIn(minutes[len(minutes)-2])/2 {
		last = minutes[len(minutes)-2]
	}
	maxRSS, maxDB := 0.0, 0.0
	for _, m := range minutes {
		maxRSS, maxDB = math.Max(maxRSS, m.ServerRSSMB), math.Max(maxDB, m.DBMemMB)
	}
	fmt.Fprintf(&b, "\nServer memory (RSS): first %.0f MB, last %.0f MB, peak %.0f MB. Database container memory: first %.0f MB, last %.0f MB, peak %.0f MB.\n",
		first.ServerRSSMB, last.ServerRSSMB, maxRSS, first.DBMemMB, last.DBMemMB, maxDB)
	return b.String()
}

func opsIn(m Minute) int {
	n := 0
	for _, s := range m.Ops {
		n += s.Count
	}
	return n
}

// fullLast is the last window that ran a full minute.
func fullLast(minutes []Minute) Minute {
	last := minutes[len(minutes)-1]
	if len(minutes) > 1 && opsIn(last) < opsIn(minutes[len(minutes)-2])/2 {
		return minutes[len(minutes)-2]
	}
	return last
}
