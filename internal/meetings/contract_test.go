package meetings

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func pcmWith(samples int, loud int16, quietAt int) []byte {
	b := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		v := loud
		if i >= quietAt && i < quietAt+quietWindowSamps*2 {
			v = 0
		}
		binary.LittleEndian.PutUint16(b[i*2:], uint16(v))
	}
	return b
}

func TestPlanSlicesCutsAtQuietestWindow(t *testing.T) {
	total := 400 * SampleRate
	quietAt := (sliceTargetSecs - 3) * SampleRate // 3 s before the target
	slices, err := planSlices(bytes.NewReader(pcmWith(total, 1000, quietAt)), int64(total))
	if err != nil {
		t.Fatal(err)
	}
	if len(slices) != 3 {
		t.Fatalf("want 3 slices for 400 s, got %d: %v", len(slices), slices)
	}
	cut := slices[0].end
	if cut < int64(quietAt) || cut > int64(quietAt+quietWindowSamps*2) {
		t.Fatalf("first cut %d not inside the quiet region [%d,%d]", cut, quietAt, quietAt+quietWindowSamps*2)
	}
	if slices[0].start != 0 || slices[1].start != cut || slices[len(slices)-1].end != int64(total) {
		t.Fatalf("slices are not contiguous: %v", slices)
	}
	for _, s := range slices {
		if s.end-s.start > int64(sliceTargetSecs*SampleRate) {
			t.Fatalf("slice longer than the target: %v", s)
		}
	}
}

func TestPlanSlicesShortRecordingIsOneSlice(t *testing.T) {
	total := 60 * SampleRate
	slices, err := planSlices(bytes.NewReader(make([]byte, total*2)), int64(total))
	if err != nil || len(slices) != 1 || slices[0].end != int64(total) {
		t.Fatalf("got %v %v", slices, err)
	}
}

func TestSplitSentences(t *testing.T) {
	text := "We ship on Friday. Is 3.5 days enough? नहीं, यह काफी नहीं है। ठीक है\nOkay!!"
	var got []string
	for _, s := range splitSentences(text) {
		got = append(got, s.text)
		if r := []rune(text)[s.start:s.end]; string(r) != s.text {
			t.Errorf("offsets %d-%d select %q, not %q", s.start, s.end, string(r), s.text)
		}
	}
	want := []string{"We ship on Friday.", "Is 3.5 days enough?", "नहीं, यह काफी नहीं है।", "ठीक है", "Okay!!"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

func TestSegmentsAreEstimatedByCharacterPosition(t *testing.T) {
	next := 0
	segs := segmentsFor("aaaa. bbbb.", 100, 110, &next)
	if len(segs) != 2 || segs[0].ID != "s0001" || segs[1].ID != "s0002" || next != 2 {
		t.Fatalf("%+v", segs)
	}
	if segs[0].Start != 100 || segs[1].End != 110 || segs[0].End >= segs[1].Start+0.0001 && segs[0].End > segs[1].Start {
		t.Fatalf("times not ordered inside the slice: %+v", segs)
	}
	more := segmentsFor("cc.", 110, 120, &next)
	if more[0].ID != "s0003" {
		t.Fatalf("IDs must continue across slices: %+v", more)
	}
	if segmentsFor("", 0, 1, &next) != nil {
		t.Fatal("empty text yields no segments")
	}
}

var testSegments = []Segment{{ID: "s0001", Text: "Ship Friday."}, {ID: "s0002", Text: "Asha owns it."}}

func TestParseMinutesAcceptsFencedJSONWithEvidence(t *testing.T) {
	raw := "Here you go:\n```json\n" + `{"summary":[{"text":"Ship Friday","evidence":["s0001"]}],"actionItems":[{"task":"Own it","owner":"Asha","deadline":null,"evidence":["s0002"]}],"conclusions":[{"kind":"decision","text":"Ship","evidence":["s0001","s0002"]}]}` + "\n```"
	m, err := parseMinutes(raw, testSegments)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Summary) != 1 || *m.ActionItems[0].Owner != "Asha" || m.ActionItems[0].Deadline != nil {
		t.Fatalf("%+v", m)
	}
}

func TestParseMinutesRejectsBadOrUnsupportedOutput(t *testing.T) {
	for name, raw := range map[string]string{
		"no json":          "sorry",
		"truncated":        `{"summary":[`,
		"missing evidence": `{"summary":[{"text":"x","evidence":[]}],"actionItems":[],"conclusions":[]}`,
		"unknown id":       `{"summary":[{"text":"x","evidence":["s0009"]}],"actionItems":[],"conclusions":[]}`,
		"action no evid":   `{"summary":[],"actionItems":[{"task":"t","owner":null,"deadline":null}],"conclusions":[]}`,
		"unknown id deep":  `{"summary":[],"actionItems":[],"conclusions":[{"kind":"open","text":"x","evidence":["s0001","s0100"]}]}`,
		"bad kind":         `{"summary":[],"actionItems":[],"conclusions":[{"kind":"maybe","text":"x","evidence":["s0001"]}]}`,
		"blank text":       `{"summary":[{"text":" ","evidence":["s0001"]}],"actionItems":[],"conclusions":[]}`,
	} {
		if _, err := parseMinutes(raw, testSegments); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestMinutesMessagesFollowContract(t *testing.T) {
	system, user := minutesMessages("hi", testSegments)
	for _, want := range []string{"Write all output text in Hindi,", "Never invent an owner or deadline", `kind "proposal"`, "Reply with one JSON object and nothing else."} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	if !strings.HasPrefix(user, `{"summary":[{"text":"","evidence":["s0001"]}],`) || !strings.HasSuffix(user, "Transcript:\n[s0001] Ship Friday.\n[s0002] Asha owns it.\n") {
		t.Fatalf("user message: %q", user)
	}
}

func TestSniffFormat(t *testing.T) {
	for want, head := range map[string][]byte{
		"matroska": {0x1A, 0x45, 0xDF, 0xA3, 0, 0},
		"ogg":      []byte("OggS\x00"),
		"wav":      []byte("RIFF\x00\x00\x00\x00WAVEfmt "),
		"mov":      []byte("\x00\x00\x00\x20ftypM4A "),
		"flac":     []byte("fLaC"),
		"mp3":      []byte("ID3\x04"),
	} {
		if got, err := sniffFormat(head); err != nil || got != want {
			t.Errorf("%s: got %q %v", want, got, err)
		}
	}
	for _, head := range [][]byte{[]byte("#EXTM3U\n"), []byte("ffconcat version 1.0"), []byte("<html>"), {}} {
		if _, err := sniffFormat(head); err == nil {
			t.Errorf("accepted %q", head)
		}
	}
}
