// Package wiki holds the wiki's ready-made pages (23 Dec 2026, the user's
// ask) and the live numbers any page can use. Players' own versions are in
// the database (internal/store/wiki.go): a page shows its newest version
// there, or the one here if nobody has edited it.
package wiki

import (
	"embed"
	"fmt"
	"slices"
	"strings"
)

// Page is one version of a page.
type Page struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Group   string `json:"group"`
	Icon    string `json:"icon"` // a thing's ID
	Summary string `json:"summary"`
	Body    string `json:"body"`
}

// Groups are the headings the pages are listed under, in order.
var Groups = []string{"Start here", "Bosses", "Gear", "Loot and money", "More", "Players' guides"}

// PlayersGroup is where a new page goes unless its writer picks another.
const PlayersGroup = "Players' guides"

//go:embed pages/*.md
var files embed.FS

// order is the ready-made pages in reading order.
var order = []string{
	"getting-started", "messages", "damage", "glossary",
	"your-ladder", "raid-bosses", "boss-types", "health",
	"weapons", "power-ups", "vorpals", "crits-echoes-poison", "special-effects", "artefacts", "slop-grid",
	"drops", "chests-and-keys", "kits", "slopcoin", "melting-pot", "slop-exchange", "daily-jobs",
	"seasons-and-pets", "editing",
}

// BuiltIn is the ready-made pages, in reading order.
var BuiltIn = load()

// Find is a ready-made page by its slug.
func Find(slug string) (Page, bool) {
	i := slices.IndexFunc(BuiltIn, func(p Page) bool { return p.Slug == slug })
	if i < 0 {
		return Page{}, false
	}
	return BuiltIn[i], true
}

func load() []Page {
	out := make([]Page, 0, len(order))
	for _, slug := range order {
		b, err := files.ReadFile("pages/" + slug + ".md")
		if err != nil {
			panic(err)
		}
		p, err := parse(slug, string(b))
		if err != nil {
			panic(err)
		}
		out = append(out, p)
	}
	return out
}

// parse reads a page file: "key: value" lines, a line of ---, then the page.
func parse(slug, s string) (Page, error) {
	p := Page{Slug: slug}
	head, body, ok := strings.Cut(s, "\n---\n")
	if !ok {
		return p, fmt.Errorf("wiki page %s: no --- line", slug)
	}
	for _, l := range strings.Split(head, "\n") {
		k, v, _ := strings.Cut(l, ": ")
		switch k {
		case "title":
			p.Title = v
		case "group":
			p.Group = v
		case "icon":
			p.Icon = v
		case "summary":
			p.Summary = v
		default:
			return p, fmt.Errorf("wiki page %s: what is %q?", slug, l)
		}
	}
	p.Body = strings.TrimSpace(body)
	return p, nil
}
