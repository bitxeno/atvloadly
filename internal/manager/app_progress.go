package manager

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
)

// appProgressPrefix is the prefix of the machine-readable progress lines that
// `plumesign app backup` and `plumesign app restore` print to stdout.
const appProgressPrefix = "PLUMESIGN_PROGRESS "

// AppProgress is one progress event of a backup or restore, as printed by
// plumesign on stdout: `PLUMESIGN_PROGRESS {"phase":...,"stage":...}`.
//
// Phase is "backup" or "restore". Stage is the step of that phase:
//   - backup: "scan" (counting the tree), "copy", "done"
//   - restore: "scan" (counting the source), "clean" (only with --clean),
//     "copy", "done"
//
// The scan events carry the totals (TotalFiles/TotalBytes); copy events
// report the running DoneFiles/DoneBytes; done carries the final counters.
type AppProgress struct {
	Phase      string `json:"phase"`
	Stage      string `json:"stage"`
	DoneFiles  int    `json:"done_files"`
	TotalFiles int    `json:"total_files"`
	DoneBytes  int64  `json:"done_bytes"`
	TotalBytes int64  `json:"total_bytes"`
	Path       string `json:"path,omitempty"`
}

// Percent returns the progress percentage (0-100) computed from the byte
// counters (falling back to the file counters), or -1 when the total is not
// known yet (e.g. before the scan completed).
func (p AppProgress) Percent() int {
	if p.TotalBytes > 0 {
		return clampPercent(int(p.DoneBytes * 100 / p.TotalBytes))
	}
	if p.TotalFiles > 0 {
		return clampPercent(p.DoneFiles * 100 / p.TotalFiles)
	}
	return -1
}

func clampPercent(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// parseAppProgress parses the JSON payload of one progress line.
func parseAppProgress(payload string) (AppProgress, bool) {
	var p AppProgress
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		return AppProgress{}, false
	}
	if p.Phase == "" || p.Stage == "" {
		return AppProgress{}, false
	}
	return p, true
}

// appProgressScanner is an io.Writer for the streamed output of a plumesign
// app command. It splits the stream into lines: lines with the progress
// prefix become AppProgress events passed to onProgress; everything else is
// kept as plain output for error messages.
type appProgressScanner struct {
	mu         sync.Mutex
	line       []byte
	output     strings.Builder
	onProgress func(AppProgress)
}

func newAppProgressScanner(onProgress func(AppProgress)) *appProgressScanner {
	return &appProgressScanner{onProgress: onProgress}
}

func (s *appProgressScanner) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.line = append(s.line, p...)
	for {
		i := bytes.IndexByte(s.line, '\n')
		if i < 0 {
			break
		}
		line := string(s.line[:i])
		s.line = s.line[i+1:]
		s.handleLine(line)
	}
	return len(p), nil
}

func (s *appProgressScanner) handleLine(line string) {
	line = strings.TrimRight(line, "\r")
	if payload, ok := strings.CutPrefix(line, appProgressPrefix); ok {
		if p, ok := parseAppProgress(payload); ok {
			if s.onProgress != nil {
				s.onProgress(p)
			}
			return
		}
	}
	s.output.WriteString(line)
	s.output.WriteByte('\n')
}

// flush handles a final line without a trailing newline.
func (s *appProgressScanner) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.line) > 0 {
		s.handleLine(string(s.line))
		s.line = nil
	}
}

func (s *appProgressScanner) Output() string {
	return strings.TrimSpace(s.output.String())
}
