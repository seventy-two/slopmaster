package store

import (
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/wiki"
)

// The wiki (23 Dec 2026, the user's ask): any logged-in player can change any
// page or add one. Table wiki keeps every version ever saved and nothing is
// overwritten, so any change can be put back. A ready-made page nobody has
// edited comes from internal/wiki, as version 0.

// Limits on what a page can hold, in characters.
const (
	wikiTitleMax   = 60
	wikiSummaryMax = 160
	wikiNoteMax    = 120
	wikiBodyMax    = 20000
	wikiPagesMax   = 300
	wikiSavesHour  = 40 // a player's saves in an hour
	wikiRecentMax  = 30
)

// WikiPage is a page as it is now. Version is its newest saved version's ID
// (0: the ready-made one).
type WikiPage struct {
	wiki.Page
	Version   int64  `json:"version"`
	By        string `json:"by,omitempty"`
	At        int64  `json:"at,omitempty"`
	ReadyMade bool   `json:"ready_made,omitempty"` // it came with the game, so it can't be deleted
	Gone      bool   `json:"gone,omitempty"`       // deleted; History can bring it back
}

// WikiEdit is a line of a page's history, or of the recent changes.
type WikiEdit struct {
	Version int64  `json:"version"`
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	By      string `json:"by"`
	Note    string `json:"note,omitempty"`
	At      int64  `json:"at"`
	Gone    bool   `json:"gone,omitempty"`
	New     bool   `json:"new,omitempty"` // the page's first version
}

// WikiView is everything the Wiki tab needs.
type WikiView struct {
	Pages  []WikiPage `json:"pages"`
	Recent []WikiEdit `json:"recent"`
	Groups []string   `json:"groups"`
	Bits   wiki.Bits  `json:"bits"`
	// CanEdit says whether the viewer is logged in.
	CanEdit bool `json:"can_edit"`
}

const wikiCols = `w.slug, w.title, w.grp, w.icon, w.summary, w.body, w.id, COALESCE(u.name, ''), w.at, w.gone`

func scanWiki(row interface{ Scan(...any) error }) (WikiPage, error) {
	var p WikiPage
	err := row.Scan(&p.Slug, &p.Title, &p.Group, &p.Icon, &p.Summary, &p.Body, &p.Version, &p.By, &p.At, &p.Gone)
	_, p.ReadyMade = wiki.Find(p.Slug)
	return p, err
}

// wikiPage is a page as it is now; ok is false if there has never been one.
func wikiPage(q querier, slug string) (p WikiPage, ok bool, err error) {
	p, err = scanWiki(q.QueryRow(`SELECT `+wikiCols+` FROM wiki w LEFT JOIN users u ON u.id = w.user WHERE w.slug = ? ORDER BY w.id DESC LIMIT 1`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		b, ok := wiki.Find(slug)
		return WikiPage{Page: b, ReadyMade: ok}, ok, nil
	}
	return p, err == nil, err
}

// Wiki is every page (deleted ones aside), ready-made ones first and in
// order, then players' own, oldest first.
func (s *Store) Wiki(user string) (WikiView, error) {
	v := WikiView{Groups: wiki.Groups, Bits: wiki.AllBits(), CanEdit: user != "", Recent: []WikiEdit{}}
	rows, err := s.db.Query(`SELECT ` + wikiCols + ` FROM wiki w LEFT JOIN users u ON u.id = w.user
		WHERE w.id IN (SELECT MAX(id) FROM wiki GROUP BY slug)
		ORDER BY (SELECT MIN(id) FROM wiki f WHERE f.slug = w.slug)`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	saved := map[string]WikiPage{}
	var own []WikiPage
	for rows.Next() {
		p, err := scanWiki(rows)
		if err != nil {
			return v, err
		}
		if saved[p.Slug] = p; !p.ReadyMade && !p.Gone {
			own = append(own, p)
		}
	}
	if err := rows.Err(); err != nil {
		return v, err
	}
	for _, b := range wiki.BuiltIn {
		p, ok := saved[b.Slug]
		if !ok {
			p = WikiPage{Page: b, ReadyMade: true}
		}
		v.Pages = append(v.Pages, p)
	}
	v.Pages = append(v.Pages, own...)
	v.Recent, err = wikiEdits(s.db, "", wikiRecentMax)
	return v, err
}

// wikiEdits is the newest changes, to one page or ("") all of them.
func wikiEdits(q querier, slug string, limit int) ([]WikiEdit, error) {
	rows, err := q.Query(`SELECT w.id, w.slug, w.title, COALESCE(u.name, ''), w.note, w.at, w.gone,
			w.id = (SELECT MIN(id) FROM wiki f WHERE f.slug = w.slug)
		FROM wiki w LEFT JOIN users u ON u.id = w.user WHERE ? IN ('', w.slug) ORDER BY w.id DESC LIMIT ?`, slug, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WikiEdit{}
	for rows.Next() {
		var e WikiEdit
		if err := rows.Scan(&e.Version, &e.Slug, &e.Title, &e.By, &e.Note, &e.At, &e.Gone, &e.New); err != nil {
			return nil, err
		}
		if _, readyMade := wiki.Find(e.Slug); readyMade {
			e.New = false
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// WikiHistory is a page's versions, newest first. A ready-made page's first
// is version 0.
func (s *Store) WikiHistory(slug string) ([]WikiEdit, error) {
	out, err := wikiEdits(s.db, slug, 500)
	if b, ok := wiki.Find(slug); ok && err == nil {
		out = append(out, WikiEdit{Slug: slug, Title: b.Title, Note: "The page that came with the game"})
	}
	return out, err
}

// WikiVersion is one version of a page, and the one before it (nil for the
// first).
func (s *Store) WikiVersion(slug string, version int64) (p WikiPage, before *WikiPage, err error) {
	readyMade, has := wiki.Find(slug)
	if version == 0 {
		if !has {
			return p, nil, ErrNotYours
		}
		return WikiPage{Page: readyMade, ReadyMade: true}, nil, nil
	}
	const from = `SELECT ` + wikiCols + ` FROM wiki w LEFT JOIN users u ON u.id = w.user WHERE w.slug = ? AND `
	p, err = scanWiki(s.db.QueryRow(from+`w.id = ?`, slug, version))
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil, ErrNotYours
	}
	if err != nil {
		return p, nil, err
	}
	b, err := scanWiki(s.db.QueryRow(from+`w.id < ? ORDER BY w.id DESC LIMIT 1`, slug, version))
	switch {
	case err == nil:
		before = &b
	case !errors.Is(err, sql.ErrNoRows):
		return p, nil, err
	case has:
		before = &WikiPage{Page: readyMade, ReadyMade: true}
	}
	return p, before, nil
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// wikiSlug is a new page's address, from its title.
func wikiSlug(title string) string {
	return strings.Trim(notSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
}

// tidyWiki trims a field, drops control characters and evens out line ends.
func tidyWiki(s string, lines bool) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' && lines:
			return r
		case r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// SaveWiki saves a page: a new one if p.Slug is "", otherwise a new version
// of that one. base is the version the writer started from, so two people
// writing at once can't wipe out each other's work unseen. It returns the
// page's slug.
func (s *Store) SaveWiki(user string, p wiki.Page, base int64, note string, now time.Time) (string, error) {
	p.Title, p.Summary, note = tidyWiki(p.Title, false), tidyWiki(p.Summary, false), tidyWiki(note, false)
	p.Body = tidyWiki(p.Body, true)
	long := func(s string, most int) bool { return utf8.RuneCountInString(s) > most }
	switch {
	case p.Title == "":
		return "", refuse("Give the page a title.")
	case p.Body == "":
		return "", refuse("The page is empty.")
	case long(p.Title, wikiTitleMax):
		return "", refuse("That title is too long: %d characters at most.", wikiTitleMax)
	case long(p.Summary, wikiSummaryMax):
		return "", refuse("That one-line summary is too long: %d characters at most.", wikiSummaryMax)
	case long(note, wikiNoteMax):
		return "", refuse("That note is too long: %d characters at most.", wikiNoteMax)
	case long(p.Body, wikiBodyMax):
		return "", refuse("That page is too long: %d characters at most. Could it be two pages?", wikiBodyMax)
	}
	if !slices.Contains(wiki.Groups, p.Group) {
		p.Group = wiki.PlayersGroup
	}
	if _, ok := game.Things[p.Icon]; !ok {
		p.Icon = ""
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	fresh := p.Slug == ""
	if fresh {
		if p.Slug = wikiSlug(p.Title); p.Slug == "" {
			return "", refuse("The title needs at least one letter from A to Z, or a number.")
		}
	}
	was, ok, err := wikiPage(tx, p.Slug)
	if err != nil {
		return "", err
	}
	switch {
	case fresh && ok && !was.Gone:
		return "", refuse("There's already a page called that. Edit it, or pick another title.")
	case fresh:
		var pages int
		if err := tx.QueryRow(`SELECT COUNT(DISTINCT slug) FROM wiki`).Scan(&pages); err != nil {
			return "", err
		}
		if pages >= wikiPagesMax {
			return "", refuse("The wiki is full. Add to a page that's already there.")
		}
	case !ok:
		return "", ErrNotYours
	case was.Version != base:
		return "", refuse("%s saved this page while you were writing. Your version is still here: read theirs, then press Save again to put yours over it.", orSomebody(was.By))
	case !was.Gone && was.Page == p:
		return "", refuse("Nothing has changed.")
	}
	if err := writeWiki(tx, user, p, note, false, now); err != nil {
		return "", err
	}
	return p.Slug, tx.Commit()
}

// DeleteWiki takes a player's page off the wiki. It's kept, so History can
// bring it back. Ready-made pages stay.
func (s *Store) DeleteWiki(user, slug string, base int64, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, ok, err := wikiPage(tx, slug)
	if err != nil {
		return err
	}
	switch {
	case !ok || p.Gone:
		return ErrNotYours
	case p.ReadyMade:
		return refuse("Pages that came with the game can be edited, but not deleted.")
	case p.Version != base:
		return refuse("%s has just changed this page. Have a look before you delete it.", orSomebody(p.By))
	}
	if err := writeWiki(tx, user, p.Page, "", true, now); err != nil {
		return err
	}
	return tx.Commit()
}

// writeWiki adds a version of a page, unless the player has saved too often.
func writeWiki(tx querier, user string, p wiki.Page, note string, gone bool, now time.Time) error {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM wiki WHERE user = ? AND at > ?`, user, now.Add(-time.Hour).Unix()).Scan(&n); err != nil {
		return err
	}
	if n >= wikiSavesHour {
		return refuse("That's a lot of changes for one hour. Take a break and try again later: your writing is kept.")
	}
	_, err := tx.Exec(`INSERT INTO wiki (slug, title, grp, icon, summary, body, user, note, gone, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Slug, p.Title, p.Group, p.Icon, p.Summary, p.Body, user, note, gone, now.Unix())
	return err
}

func orSomebody(name string) string {
	if name == "" {
		return "Somebody"
	}
	return name
}
