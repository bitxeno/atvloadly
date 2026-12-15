package manager

import (
	"strings"
	"testing"
)

func TestAppProgressPercent(t *testing.T) {
	cases := []struct {
		name string
		p    AppProgress
		want int
	}{
		{"bytes", AppProgress{DoneBytes: 25, TotalBytes: 100}, 25},
		{"files fallback", AppProgress{DoneFiles: 1, TotalFiles: 4}, 25},
		{"unknown total", AppProgress{}, -1},
		{"clamped", AppProgress{DoneBytes: 200, TotalBytes: 100}, 100},
	}
	for _, tc := range cases {
		if got := tc.p.Percent(); got != tc.want {
			t.Errorf("%s: Percent() = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestAppProgressScanner(t *testing.T) {
	var events []AppProgress
	s := newAppProgressScanner(func(p AppProgress) { events = append(events, p) })

	line := `PLUMESIGN_PROGRESS {"phase":"backup","stage":"copy","done_files":1,"total_files":2,"done_bytes":5,"total_bytes":10}` + "\n"
	// Feed the stream in two chunks to exercise line reassembly.
	if _, err := s.Write([]byte(line[:20])); err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("partial line produced an event: %+v", events)
	}
	if _, err := s.Write([]byte(line[20:] + "plain log line\n")); err != nil {
		t.Fatal(err)
	}

	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Phase != "backup" || events[0].Stage != "copy" || events[0].DoneBytes != 5 {
		t.Fatalf("event = %+v", events[0])
	}
	if !strings.Contains(s.Output(), "plain log line") || strings.Contains(s.Output(), "PLUMESIGN_PROGRESS") {
		t.Fatalf("output = %q", s.Output())
	}
}

func TestAppProgressScannerKeepsMalformedProgressAsOutput(t *testing.T) {
	var events []AppProgress
	s := newAppProgressScanner(func(p AppProgress) { events = append(events, p) })
	if _, err := s.Write([]byte("PLUMESIGN_PROGRESS not-json\n")); err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("malformed line produced an event: %+v", events)
	}
	if !strings.Contains(s.Output(), "not-json") {
		t.Fatalf("output = %q, want the malformed line kept", s.Output())
	}
}
