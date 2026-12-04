// SPDX-License-Identifier: GPL-3.0-or-later

package bufstore

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/store"
)

// read runs f on the database after writing what is queued (reads see every Append made before
// them).
func (s *Store) read(f func() error) error {
	if err := s.Flush(); err != nil {
		return err
	}
	s.dbmu.Lock()
	defer s.dbmu.Unlock()
	if s.db == nil {
		return ErrClosed
	}
	return f()
}

func (s *Store) rows(world, where string, args []any, order string, n int) ([]Record, error) {
	var out []Record
	err := s.read(func() error {
		id, ok := s.ids[world]
		if !ok {
			return nil
		}
		q := `SELECT seq, kind, z, data FROM buf_lines WHERE world = ?` + where + ` ORDER BY seq ` + order + ` LIMIT ?`
		_, rows, err := store.QueryAll(s.db, q, append(append([]any{id}, args...), n)...)
		if err != nil {
			return err
		}
		for _, r := range rows {
			b, _ := r[3].([]byte)
			if asInt(r[2]) == 1 {
				if b, err = s.dec.DecodeAll(b, nil); err != nil {
					return fmt.Errorf("bufstore: %s line %d: %w", world, asInt(r[0]), err)
				}
			}
			rec := Record{World: world, Seq: uint64(asInt(r[0]))}
			if err := decodeRecord(b, &rec); err != nil {
				return fmt.Errorf("bufstore: %s line %d: %w", world, rec.Seq, err)
			}
			out = append(out, rec)
		}
		return nil
	})
	if order == "DESC" {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, err
}

// Tail is world's newest n lines, oldest first.
func (s *Store) Tail(world string, n int) ([]Record, error) {
	return s.rows(world, "", nil, "DESC", n)
}

// Before is up to n lines older than seq, oldest first (paging back through a long history).
func (s *Store) Before(world string, seq uint64, n int) ([]Record, error) {
	return s.rows(world, " AND seq < ?", []any{int64(seq)}, "DESC", n)
}

// After is up to n lines newer than seq, oldest first.
func (s *Store) After(world string, seq uint64, n int) ([]Record, error) {
	return s.rows(world, " AND seq > ?", []any{int64(seq)}, "ASC", n)
}

// Marks are world's marks by name.
func (s *Store) Marks(world string) (map[string]uint64, error) {
	out := map[string]uint64{}
	err := s.read(func() error {
		id, ok := s.ids[world]
		if !ok {
			return nil
		}
		_, rows, err := store.QueryAll(s.db, `SELECT name, seq FROM buf_marks WHERE world = ?`, id)
		for _, r := range rows {
			out[asString(r[0])] = uint64(asInt(r[1]))
		}
		return err
	})
	return out, err
}

// Inputs is world's newest n input lines, oldest first.
func (s *Store) Inputs(world string, n int) ([]string, error) {
	var out []string
	err := s.read(func() error {
		id, ok := s.ids[world]
		if !ok {
			return nil
		}
		_, rows, err := store.QueryAll(s.db, `SELECT text FROM buf_input WHERE world = ? ORDER BY n DESC LIMIT ?`, id, n)
		for i := len(rows) - 1; i >= 0; i-- {
			out = append(out, asString(rows[i][0]))
		}
		return err
	})
	return out, err
}

// WorldStat describes one world's buffer.
type WorldStat struct {
	World       string
	Lines       int
	Bytes       int64
	Inputs      int
	First, Last time.Time
}

// Status is the buffer's worlds, sorted by name, and the total of record bytes.
func (s *Store) Status() ([]WorldStat, int64, error) {
	var out []WorldStat
	var total int64
	err := s.read(func() error {
		byID := map[int64]*WorldStat{}
		for name, id := range s.ids {
			byID[id] = &WorldStat{World: name}
		}
		_, rows, err := store.QueryAll(s.db, `SELECT world, COUNT(*), COALESCE(SUM(size), 0), MIN(ts), MAX(ts) FROM buf_lines GROUP BY world`)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if w := byID[asInt(r[0])]; w != nil {
				w.Lines, w.Bytes = int(asInt(r[1])), asInt(r[2])
				w.First, w.Last = time.UnixMicro(asInt(r[3])), time.UnixMicro(asInt(r[4]))
				total += w.Bytes
			}
		}
		_, rows, err = store.QueryAll(s.db, `SELECT world, COUNT(*) FROM buf_input GROUP BY world`)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if w := byID[asInt(r[0])]; w != nil {
				w.Inputs = int(asInt(r[1]))
			}
		}
		for _, w := range byID {
			if w.Lines > 0 || w.Inputs > 0 {
				out = append(out, *w)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].World < out[j].World })
	return out, total, err
}

// Err is the last write error (nil once a write succeeds again).
func (s *Store) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Export formats.
const (
	FormatText   = "text"   // plain text, gagged lines left out
	FormatANSI   = "ansi"   // SGR colours (24-bit kept), URL links as OSC 8
	FormatNDJSON = "ndjson" // one JSON object per line with everything (the stored form, uncompressed)
)

// Export writes world's buffer, oldest first, in a format above.
func (s *Store) Export(w io.Writer, world, format string) (int, error) {
	bw := bufio.NewWriter(w)
	n := 0
	var after uint64
	for {
		recs, err := s.After(world, after, 1000)
		if err != nil {
			return n, err
		}
		if len(recs) == 0 {
			break
		}
		for _, r := range recs {
			after = r.Seq
			switch format {
			case FormatNDJSON:
				b, err := encodeRecord(&r)
				if err != nil {
					return n, err
				}
				var m map[string]any
				_ = json.Unmarshal(b, &m)
				m["seq"], m["kind"] = r.Seq, r.Kind.String()
				b, _ = json.Marshal(m)
				bw.Write(b)
			case FormatANSI:
				if r.Gagged {
					continue
				}
				bw.WriteString(ANSI(r.Spans))
			default:
				if r.Gagged {
					continue
				}
				bw.WriteString(r.Text())
			}
			bw.WriteByte('\n')
			n++
		}
	}
	return n, bw.Flush()
}

// ANSI renders spans as SGR text: colours exactly (38;2 for 24-bit), attributes, and URL links as
// OSC 8 (send and prompt links do nothing outside a client, so they are plain styled text).
func ANSI(spans []line.Span) string {
	var b strings.Builder
	for _, s := range spans {
		var p []string
		for _, a := range []struct {
			a line.Attr
			c string
		}{{line.Bold, "1"}, {line.Dim, "2"}, {line.Italic, "3"}, {line.Underline, "4"}, {line.Blink, "5"}, {line.Reverse, "7"},
			{line.Hidden, "8"}, {line.Strike, "9"}, {line.Overline, "53"}} {
			if s.Attr&a.a != 0 {
				p = append(p, a.c)
			}
		}
		p = append(p, sgrColor(s.Fg, 38)...)
		p = append(p, sgrColor(s.Bg, 48)...)
		url := ""
		if s.Link != nil && s.Link.Kind == line.LinkURL {
			url = s.Link.URL
		}
		if url != "" {
			b.WriteString("\x1b]8;;" + url + "\x1b\\")
		}
		if len(p) > 0 {
			b.WriteString("\x1b[" + strings.Join(p, ";") + "m")
		}
		b.WriteString(s.Text)
		if len(p) > 0 {
			b.WriteString("\x1b[0m")
		}
		if url != "" {
			b.WriteString("\x1b]8;;\x1b\\")
		}
	}
	return b.String()
}

func sgrColor(c line.Color, base int) []string {
	switch c.Kind {
	case line.Indexed:
		return []string{fmt.Sprint(base), "5", fmt.Sprint(c.Index)}
	case line.RGB:
		return []string{fmt.Sprint(base), "2", fmt.Sprint(c.RGB >> 16 & 0xff), fmt.Sprint(c.RGB >> 8 & 0xff), fmt.Sprint(c.RGB & 0xff)}
	}
	return nil
}
