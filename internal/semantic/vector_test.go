package semantic

import (
	"math/rand"
	"sort"
	"testing"
)

func TestVectorPackRoundTrip(t *testing.T) {
	in := []float32{0, 1, -1, 0.5, 3.4e38, -1e-30}
	b := encodeVector(in)
	if len(b) != 4*len(in) || b[4] != 0 || b[7] != 0x3f { // 1.0 = 0x3f800000, little endian
		t.Fatalf("unexpected layout %x", b)
	}
	out, err := decodeVector(b)
	if err != nil || len(out) != len(in) {
		t.Fatal(out, err)
	}
	for i := range in {
		if in[i] != out[i] {
			t.Fatalf("index %d: %v != %v", i, in[i], out[i])
		}
	}
	if _, err := decodeVector([]byte{1, 2, 3}); err == nil {
		t.Fatal("a length that is not a multiple of 4 must fail")
	}
}

func TestDotRanksKnownVectors(t *testing.T) {
	q := Normalize([]float32{1, 0})
	cands := map[string][]float32{"same": {2, 0}, "near": {1, 1}, "orth": {0, 3}, "opp": {-1, 0}}
	var hits []Hit
	for k, v := range cands {
		hits = append(hits, Hit{NoteID: k, Score: dot(q, Normalize(v))})
	}
	sort.Slice(hits, func(i, j int) bool { return better(hits[i], hits[j]) })
	want := []string{"same", "near", "orth", "opp"}
	for i, w := range want {
		if hits[i].NoteID != w {
			t.Fatalf("rank %d: %s want %s", i, hits[i].NoteID, w)
		}
	}
}

func TestHeapTopTenMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const n, dim, limit = 2000, 1536, 10
	q := make([]float32, dim)
	for i := range q {
		q[i] = float32(rng.NormFloat64())
	}
	q = Normalize(q)
	all := make([]Hit, n)
	top := &hitHeap{}
	for i := range all {
		v := make([]float32, dim)
		for j := range v {
			v[j] = float32(rng.NormFloat64())
		}
		raw := encodeVector(Normalize(v))
		dv, _ := decodeVector(raw)
		all[i] = Hit{NoteID: string(rune('a' + i%26)), ChunkIndex: i, Score: dot(q, dv)}
		pushTop(top, all[i], limit)
	}
	got := []Hit(*top)
	sort.Slice(got, func(i, j int) bool { return better(got[i], got[j]) })
	sort.Slice(all, func(i, j int) bool { return better(all[i], all[j]) })
	for i := 0; i < limit; i++ {
		if got[i] != all[i] {
			t.Fatalf("rank %d: %+v != %+v", i, got[i], all[i])
		}
	}
}
