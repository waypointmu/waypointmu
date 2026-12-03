// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

// The cmcp repository's CMCP 2 conformance vectors (conformance/v2, copied into
// testdata/conformance-v2 with their source commit) run against the core's protocol rules: the
// handshake pairings, surface choice and levels, and every step of the definitions, scopes and
// contexts scenarios through the core's model (the SDK's session.ModelV2 inside Session), with every
// message and definition validated against the schemas. The runner follows the cmcp repository's
// own (sdks/go/internal/conform/v2.go), which this module cannot import.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
	"github.com/itsnotyoutoday/cmcp/sdks/go/schema"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
)

func readVectors(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "conformance-v2", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestConformanceV2(t *testing.T) {
	checks := 0
	t.Run("handshake", func(t *testing.T) { checks += runHandshake(t, readVectors(t, "handshake.json")) })
	t.Run("presentation", func(t *testing.T) { checks += runPresentation(t, readVectors(t, "presentation.json")) })
	t.Run("levels", func(t *testing.T) { checks += runLevels(t, readVectors(t, "levels.json")) })
	for _, f := range []string{"definitions", "scopes", "contexts"} {
		t.Run(f, func(t *testing.T) { checks += runModel(t, readVectors(t, f+".json")) })
	}
	t.Logf("cmcp conformance/v2: %d checks", checks)
	if checks < 122 { // every model check of the cmcp repository's validate_v2.py
		t.Fatalf("only %d checks ran", checks)
	}
}

func runHandshake(t *testing.T, raw []byte) int {
	var f struct {
		Scenarios []struct {
			Name           string
			ClientSupports []string `json:"client_supports"`
			ServerServes   []int    `json:"server_serves"`
			AnswersPrefix  bool     `json:"answers_prefix"`
			Expect         string
			Details        map[string]any
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, sc := range f.Scenarios {
		out, det := sdk.Negotiate(sc.ClientSupports, sc.ServerServes, sc.AnswersPrefix)
		if string(out) != sc.Expect {
			t.Errorf("%s: outcome %q, want %q", sc.Name, out, sc.Expect)
		}
		for k, v := range sc.Details {
			if fmt.Sprint(det[k]) != fmt.Sprint(v) {
				t.Errorf("%s: details[%s] %v, want %v", sc.Name, k, det[k], v)
			}
		}
	}
	return len(f.Scenarios)
}

func runPresentation(t *testing.T, raw []byte) int {
	var f struct {
		Scenarios []struct {
			Name       string
			Prefs      []string
			Surfaces   []string
			Remembered *string
			Expect     string
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, sc := range f.Scenarios {
		rem := ""
		if sc.Remembered != nil {
			rem = *sc.Remembered
		}
		if got := sdk.ChooseSurface(sc.Prefs, sc.Surfaces, rem); got != sc.Expect {
			t.Errorf("%s: %q, want %q", sc.Name, got, sc.Expect)
		}
	}
	return len(f.Scenarios)
}

func runLevels(t *testing.T, raw []byte) int {
	var f struct {
		Scenarios []struct {
			Name         string
			ContextLevel *int `json:"context_level"`
			ClientCap    *int `json:"client_cap"`
			Expect       int
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, sc := range f.Scenarios {
		a, b := 0, 0
		if sc.ContextLevel != nil {
			a = *sc.ContextLevel
		}
		if sc.ClientCap != nil {
			b = *sc.ClientCap
		}
		if got := sdk.EffectiveLevel(a, b); got != sc.Expect {
			t.Errorf("%s: %d, want %d", sc.Name, got, sc.Expect)
		}
	}
	return len(f.Scenarios)
}

type v2Step struct {
	DefsRef *msg.DefRef `json:"defs_ref"`
	Defs    *struct {
		Doc    json.RawMessage `json:"doc"`
		SHA256 string          `json:"sha256"`
	} `json:"defs"`
	Subscribe  string              `json:"subscribe"`
	Msg        []json.RawMessage   `json:"msg"`
	Expect     *[]string           `json:"expect"`
	Stack      *[]string           `json:"stack"`
	Active     *string             `json:"active"`
	Owners     map[string]*string  `json:"owners"`
	Refcounts  map[string]int      `json:"refcounts"`
	TextClient *bool               `json:"text_client"`
	Panes      map[string][]string `json:"panes"`
}

func runModel(t *testing.T, raw []byte) int {
	var f struct {
		Scenarios []struct {
			Name     string
			Surfaces []string
			Steps    []v2Step
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	sch := schema.Default()
	now := time.Unix(1700000000, 0)
	n := 0
	for _, sc := range f.Scenarios {
		m := sdk.NewModelV2()
		m.SetSurfaces(sc.Surfaces, nil)
		for i, st := range sc.Steps {
			n++
			name := fmt.Sprintf("%s step %d", sc.Name, i)
			var got, problems []string
			switch {
			case st.DefsRef != nil:
				got = m.OnServerDef(*st.DefsRef)
			case st.Defs != nil:
				doc, err := orderedCompact(st.Defs.Doc)
				if err != nil {
					t.Errorf("%s: doc: %v", name, err)
					continue
				}
				if errs := sch.ValidateJSON("v2/definition.json", doc); len(errs) > 0 && !strings.Contains(sc.Name, "reject") && st.Expect != nil && !hasReject(*st.Expect) {
					problems = append(problems, "definition schema: "+errs[0].Error())
				}
				got, _ = m.OnDefs(doc, st.Defs.SHA256)
			case st.Subscribe != "":
				m.AddExplicit([]msg.SubSpec{{Pkg: st.Subscribe}})
			case len(st.Msg) == 2:
				var pkg string
				_ = json.Unmarshal(st.Msg[0], &pkg)
				body := st.Msg[1]
				if file := schema.V2Schema(pkg); file != "" {
					if errs := sch.ValidateJSON(file, body); len(errs) > 0 {
						problems = append(problems, pkg+" schema: "+errs[0].Error())
					}
				}
				v, err := msg.DecodeV2(pkg, body, func(p string) bool {
					d := m.Definition()
					return d != nil && d.HasPackage(p)
				})
				if err != nil {
					t.Errorf("%s: decode %s: %v", name, pkg, err)
					continue
				}
				switch x := v.(type) {
				case *msg.Scope:
					got = m.OnScope(x)
				case *msg.ContextV2:
					got = m.OnContext(x, now)
				case *msg.Layout:
					got = m.OnLayout(x)
				case *msg.DataV2:
					got, _ = m.OnData(pkg, x, now)
				default:
					got = []string{sdk.ActIgnoreUnkPkg}
					if m.Definition() == nil {
						got = []string{sdk.ActIgnoreNoDefs}
					}
				}
			default:
				t.Errorf("%s: unknown step", name)
				continue
			}
			if st.Expect != nil && !reflect.DeepEqual(nonNil(got), nonNil(*st.Expect)) {
				problems = append(problems, fmt.Sprintf("actions %v != %v", got, *st.Expect))
			}
			if st.Stack != nil && !reflect.DeepEqual(nonNil(m.StackKeys()), nonNil(*st.Stack)) {
				problems = append(problems, fmt.Sprintf("stack %v != %v", m.StackKeys(), *st.Stack))
			}
			if st.Active != nil {
				a := m.ActiveLayout()
				if a == "" {
					a = "none"
				}
				if a != *st.Active {
					problems = append(problems, fmt.Sprintf("active %q != %q", a, *st.Active))
				}
			}
			if st.Owners != nil {
				have := map[string]*string{}
				for s, o := range m.Owners() {
					if o == nil {
						have[s] = nil
					} else {
						v := o.ID + "@" + strconv.Itoa(o.EpochOrOne())
						have[s] = &v
					}
				}
				if !reflect.DeepEqual(have, st.Owners) {
					b1, _ := json.Marshal(have)
					b2, _ := json.Marshal(st.Owners)
					problems = append(problems, fmt.Sprintf("owners %s != %s", b1, b2))
				}
			}
			if st.Refcounts != nil && !reflect.DeepEqual(m.Refcounts(), st.Refcounts) {
				problems = append(problems, fmt.Sprintf("refcounts %v != %v", m.Refcounts(), st.Refcounts))
			}
			if st.Panes != nil && !reflect.DeepEqual(m.Panes(), st.Panes) {
				problems = append(problems, fmt.Sprintf("panes %v != %v", m.Panes(), st.Panes))
			}
			if st.TextClient != nil && m.TextClient() != *st.TextClient {
				problems = append(problems, fmt.Sprintf("text_client %v != %v", m.TextClient(), *st.TextClient))
			}
			if len(problems) > 0 {
				t.Errorf("%s: %s", name, strings.Join(problems, "; "))
			}
		}
	}
	return n
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func hasReject(a []string) bool {
	for _, s := range a {
		if strings.HasPrefix(s, "reject_defs") {
			return true
		}
	}
	return false
}

// orderedCompact re-emits raw JSON compactly, keys in their given order, UTF-8 unescaped (the
// canonical form the vectors' hashes are over).
func orderedCompact(raw json.RawMessage) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	str := func(s string) {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(s)
		out.Write(bytes.TrimRight(b.Bytes(), "\n"))
	}
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch v := tok.(type) {
		case json.Delim:
			open, close := byte('['), byte(']')
			if v == '{' {
				open, close = '{', '}'
			}
			out.WriteByte(open)
			for first := true; dec.More(); first = false {
				if !first {
					out.WriteByte(',')
				}
				if v == '{' {
					k, _ := dec.Token()
					str(k.(string))
					out.WriteByte(':')
				}
				if err := walk(); err != nil {
					return err
				}
			}
			_, _ = dec.Token()
			out.WriteByte(close)
		case string:
			str(v)
		case json.Number:
			out.WriteString(v.String())
		case bool:
			out.WriteString(strconv.FormatBool(v))
		case nil:
			out.WriteString("null")
		}
		return nil
	}
	if err := walk(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
