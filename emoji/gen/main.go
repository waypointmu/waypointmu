// SPDX-License-Identifier: GPL-3.0-or-later

// Command gen writes emoji/data.tsv from gemoji's db/emoji.json (MIT, github.com/github/gemoji;
// licence in emoji/LICENSE-gemoji). Run from the module root:
//
//	go run ./emoji/gen -in /path/to/emoji.json
//
// One line per emoji, tab-separated: emoji, category, shortcodes (comma-separated), tags
// (comma-separated), "1" when it takes a skin tone, description, the Unicode version that added it
// ("" when gemoji does not say: the newest).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

type entry struct {
	Emoji       string   `json:"emoji"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Aliases     []string `json:"aliases"`
	Tags        []string `json:"tags"`
	SkinTones   bool     `json:"skin_tones"`
	Unicode     string   `json:"unicode_version"`
}

func main() {
	in := flag.String("in", "emoji.json", "gemoji's db/emoji.json")
	out := flag.String("out", "emoji/data.tsv", "the table to write")
	flag.Parse()
	b, err := os.ReadFile(*in)
	if err != nil {
		fail(err)
	}
	var es []entry
	if err := json.Unmarshal(b, &es); err != nil {
		fail(err)
	}
	field := strings.NewReplacer("\t", " ", "\n", " ")
	item := strings.NewReplacer("\t", " ", "\n", " ", ",", " ")
	var sb strings.Builder
	for _, e := range es {
		if e.Emoji == "" || len(e.Aliases) == 0 {
			continue
		}
		skin := ""
		if e.SkinTones {
			skin = "1"
		}
		tags := make([]string, 0, len(e.Tags))
		for _, t := range e.Tags {
			tags = append(tags, item.Replace(t))
		}
		fmt.Fprintf(&sb, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", e.Emoji, e.Category, strings.Join(e.Aliases, ","),
			strings.Join(tags, ","), skin, field.Replace(e.Description), e.Unicode)
	}
	if err := os.WriteFile(*out, []byte(sb.String()), 0o644); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gen:", err)
	os.Exit(1)
}
