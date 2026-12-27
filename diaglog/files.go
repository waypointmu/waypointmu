// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// fileRe matches the log files: <front>-YYYYMMDD.log, and <front>-YYYYMMDD-N.log once a day's
// file passed partBytes.
var fileRe = regexp.MustCompile(`^([a-z]+)-(\d{8})(?:-(\d+))?\.log$`)

// partBytes is where a day's file continues in a new part: a quarter of the budget, so one bad
// day cannot push every other day out at once.
func (l *Log) partBytes() int64 { return max(l.cfg.MaxBytes/4, 64<<10) }

// pruneEvery is how much is written between two prunes in one run.
const pruneEvery = 1 << 20

// appendLocked writes one entry, opening (or rolling) the file as needed. l.mu is held.
func (l *Log) appendLocked(t time.Time, entry string) {
	day := t.Format("20060102")
	if l.f != nil && (day != l.day || l.size >= l.partBytes()) {
		l.closeFile()
	}
	if l.f == nil {
		if err := l.openLocked(t, day); err != nil {
			l.lastErr = err.Error()
			return
		}
	}
	n, err := l.f.WriteString(entry)
	l.size += int64(n)
	l.written += int64(n)
	if err != nil {
		l.lastErr = err.Error()
		l.closeFile()
		return
	}
	l.lastErr = ""
	if l.written >= pruneEvery {
		l.written = 0
		l.pruneLocked(t)
	}
}

// openLocked opens today's file (a new part when the last one is full), prunes old files, and
// writes the run's first entry when this is the run's first file.
func (l *Log) openLocked(t time.Time, day string) error {
	if err := os.MkdirAll(l.cfg.Dir, 0o700); err != nil {
		return err
	}
	l.day = day
	path, size := l.partFor(day)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.f, l.path, l.size = f, path, size
	l.pruneLocked(t)
	if !l.started {
		l.started = true
		v := l.cfg.Version
		if v == "" {
			v = "unknown"
		}
		head := fmt.Sprintf("%s #%d INFO  run     %s %s started (%s/%s, %s), diagnostics level %s\n",
			t.Format("2006-01-02 15:04:05.000 -07:00"), l.cfg.Pid, l.cfg.Front, v, runtime.GOOS, runtime.GOARCH, runtime.Version(), l.Level())
		n, _ := l.f.WriteString(head)
		l.size += int64(n)
	}
	return nil
}

// partFor is the file to append to on day: the last part, or a new one when it is full.
func (l *Log) partFor(day string) (string, int64) {
	base := filepath.Join(l.cfg.Dir, l.cfg.Front+"-"+day)
	path, part := base+".log", 1
	for {
		st, err := os.Stat(path)
		if err != nil {
			return path, 0
		}
		if st.Size() < l.partBytes() {
			return path, st.Size()
		}
		part++
		path = fmt.Sprintf("%s-%d.log", base, part)
	}
}

// File is one log file on disk.
type File struct {
	Name  string `json:"name"`
	Front string `json:"front"`
	Day   string `json:"day"` // YYYYMMDD
	Part  int    `json:"part"`
	Bytes int64  `json:"bytes"`
	Open  bool   `json:"open"` // this process is writing it
}

// files lists the diagnostics folder's log files, oldest first (both fronts when front is "").
func listFiles(dir, front string) []File {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []File
	for _, e := range ents {
		m := fileRe.FindStringSubmatch(e.Name())
		if m == nil || e.IsDir() || (front != "" && m[1] != front) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		part := 1
		if m[3] != "" {
			part, _ = strconv.Atoi(m[3])
		}
		out = append(out, File{Name: e.Name(), Front: m[1], Day: m[2], Part: part, Bytes: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day < out[j].Day
		}
		if out[i].Part != out[j].Part {
			return out[i].Part < out[j].Part
		}
		return out[i].Front < out[j].Front
	})
	return out
}

// pruneLocked removes files older than MaxDays, then the oldest until the folder (both fronts)
// fits MaxBytes. Today's files are never removed: another process may be writing them.
func (l *Log) pruneLocked(t time.Time) {
	today := t.Format("20060102")
	cutoff := t.AddDate(0, 0, -l.cfg.MaxDays).Format("20060102")
	files := listFiles(l.cfg.Dir, "")
	var keep []File
	var total int64
	for _, f := range files {
		if f.Day < cutoff && f.Day != today {
			_ = os.Remove(filepath.Join(l.cfg.Dir, f.Name))
			continue
		}
		keep = append(keep, f)
		total += f.Bytes
	}
	for _, f := range keep {
		if total <= l.cfg.MaxBytes {
			break
		}
		if f.Day == today {
			continue
		}
		if os.Remove(filepath.Join(l.cfg.Dir, f.Name)) == nil {
			total -= f.Bytes
		}
	}
}

// Status is the log's state for /diaglog status and the GUI.
type Status struct {
	Level      string `json:"level"`
	Front      string `json:"front"`
	Folder     string `json:"folder"`
	Path       string `json:"path"`  // the file being written
	Files      []File `json:"files"` // this front's files, oldest first
	Bytes      int64  `json:"bytes"` // this front's files together
	Total      int64  `json:"total"` // the folder, both fronts
	MaxDays    int    `json:"maxDays"`
	MaxBytes   int64  `json:"maxBytes"`
	Redactions int64  `json:"redactions"`
	Err        string `json:"err,omitempty"` // the last write failure
}

// Status lists what is on disk.
func (l *Log) Status() Status {
	if l == nil {
		return Status{Level: Off.String()}
	}
	l.mu.Lock()
	path, lastErr := l.path, l.lastErr
	l.mu.Unlock()
	st := Status{Level: l.Level().String(), Front: l.cfg.Front, Folder: l.cfg.Dir, Path: path,
		MaxDays: l.cfg.MaxDays, MaxBytes: l.cfg.MaxBytes, Redactions: l.Redactions(), Err: lastErr}
	for _, f := range listFiles(l.cfg.Dir, "") {
		st.Total += f.Bytes
		if f.Front != l.cfg.Front {
			continue
		}
		f.Open = path != "" && filepath.Base(path) == f.Name
		st.Files = append(st.Files, f)
		st.Bytes += f.Bytes
	}
	return st
}

// Clear removes this front's log files (the other front's stay) and records that it did.
func (l *Log) Clear() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	l.closeFile()
	l.started = false
	var firstErr error
	for _, f := range listFiles(l.cfg.Dir, l.cfg.Front) {
		if err := os.Remove(filepath.Join(l.cfg.Dir, f.Name)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	l.path = ""
	l.mu.Unlock()
	l.Write(Info, "diaglog", "", "the log was cleared", nil)
	return firstErr
}

// entries reads this front's files (oldest first) as entries: an entry is its first line and the
// indented lines after it.
func (l *Log) entries(from string, fn func(t time.Time, lines []string)) error {
	for _, f := range listFiles(l.cfg.Dir, l.cfg.Front) {
		if from != "" && f.Day < from {
			continue
		}
		if err := readEntries(filepath.Join(l.cfg.Dir, f.Name), fn); err != nil {
			return err
		}
	}
	return nil
}

func readEntries(path string, fn func(t time.Time, lines []string)) error {
	fh, err := os.Open(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var cur []string
	var curT time.Time
	flush := func() {
		if len(cur) > 0 {
			fn(curT, cur)
		}
		cur = nil
	}
	for sc.Scan() {
		s := sc.Text()
		if strings.HasPrefix(s, " ") && len(cur) > 0 {
			cur = append(cur, s)
			continue
		}
		flush()
		curT = entryTime(s)
		cur = []string{s}
	}
	flush()
	return sc.Err()
}

// entryTime reads an entry's timestamp (zero when the line has none).
func entryTime(s string) time.Time {
	const layout = "2006-01-02 15:04:05.000 -07:00"
	if len(s) < len(layout) {
		return time.Time{}
	}
	t, err := time.Parse(layout, s[:len(layout)])
	if err != nil {
		return time.Time{}
	}
	return t
}

// Tail is the last n lines of this front's log (stack lines count), oldest first.
func (l *Log) Tail(n int) ([]string, error) {
	if l == nil || n <= 0 {
		return nil, nil
	}
	l.Summary()
	ring := make([]string, 0, n)
	err := l.entries("", func(_ time.Time, lines []string) {
		for _, s := range lines {
			if len(ring) == n {
				copy(ring, ring[1:])
				ring = ring[:n-1]
			}
			ring = append(ring, s)
		}
	})
	return ring, err
}

// Since is this front's entries of the last d, as text (for a bug report), cut to the newest
// maxBytes when longer (0: no limit). Every line goes through Redact once more, so a file written
// by an older build, or edited by hand, cannot leak through a report either.
func (l *Log) Since(d time.Duration, maxBytes int) (string, error) {
	if l == nil {
		return "", nil
	}
	l.Summary()
	from := l.cfg.Now().Add(-d)
	var out []string
	size := 0
	err := l.entries(from.Format("20060102"), func(t time.Time, lines []string) {
		if !t.IsZero() && t.Before(from) {
			return
		}
		for _, s := range lines {
			c, _ := Redact(s)
			out = append(out, c)
			size += len(c) + 1
		}
	})
	if maxBytes > 0 {
		for size > maxBytes && len(out) > 0 {
			size -= len(out[0]) + 1
			out = out[1:]
		}
	}
	if len(out) == 0 {
		return "", err
	}
	return strings.Join(out, "\n") + "\n", err
}

// Errors is the last n ERROR and CRASH entries' first lines, for an issue form's summary.
func (l *Log) Errors(n int) []string {
	if l == nil || n <= 0 {
		return nil
	}
	var out []string
	_ = l.entries(l.cfg.Now().AddDate(0, 0, -2).Format("20060102"), func(_ time.Time, lines []string) {
		if strings.Contains(lines[0], " ERROR ") || strings.Contains(lines[0], " CRASH ") {
			c, _ := Redact(lines[0])
			out = append(out, c)
			if len(out) > n {
				out = out[1:]
			}
		}
	})
	return out
}
