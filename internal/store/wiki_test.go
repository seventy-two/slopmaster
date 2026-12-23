package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/wiki"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// refusedWith checks that err is a refusal whose message contains text.
func refusedWith(t *testing.T, err error, text string) {
	t.Helper()
	why, ok := IsRefused(err)
	require.True(t, ok, "refused: %v", err)
	assert.Contains(t, why, text)
}

// findWiki is a page in the view, or nil.
func findWiki(v WikiView, slug string) *WikiPage {
	for i := range v.Pages {
		if v.Pages[i].Slug == slug {
			return &v.Pages[i]
		}
	}
	return nil
}

// TestWikiEdit: a ready-made page can be edited, keeps every version, and
// goes back to how it came.
func TestWikiEdit(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 30), hit(2, "b", 30)}, ingest.Cursor{}))
	v, err := s.Wiki("")
	require.NoError(t, err)
	assert.False(t, v.CanEdit)
	assert.Len(t, v.Pages, len(wiki.BuiltIn))
	assert.Empty(t, v.Recent)

	p, _ := wiki.Find("vorpals")
	_, err = s.SaveWiki("a", p, 0, "", t0)
	refusedWith(t, err, "Nothing has changed")

	first := p
	first.Body = "One.\r\n\x00Two."
	slug, err := s.SaveWiki("a", first, 0, "shorter", t0)
	require.NoError(t, err)
	assert.Equal(t, "vorpals", slug)
	v, err = s.Wiki("b")
	require.NoError(t, err)
	assert.True(t, v.CanEdit)
	assert.Len(t, v.Pages, len(wiki.BuiltIn), "still one of each")
	now := findWiki(v, "vorpals")
	assert.Equal(t, "One.\nTwo.", now.Body)
	assert.Equal(t, "Name a", now.By)
	assert.True(t, now.ReadyMade)
	require.Len(t, v.Recent, 1)
	assert.False(t, v.Recent[0].New, "the page was there already")

	// b started from the ready-made page, so b hasn't seen a's.
	late := p
	late.Body = "Mine."
	_, err = s.SaveWiki("b", late, 0, "", t0)
	refusedWith(t, err, "Name a saved this page")
	_, err = s.SaveWiki("b", late, now.Version, "", t0)
	require.NoError(t, err)

	h, err := s.WikiHistory("vorpals")
	require.NoError(t, err)
	require.Len(t, h, 3)
	assert.Equal(t, []string{"Name b", "Name a", ""}, []string{h[0].By, h[1].By, h[2].By})
	page, before, err := s.WikiVersion("vorpals", h[0].Version)
	require.NoError(t, err)
	assert.Equal(t, "Mine.", page.Body)
	assert.Equal(t, "One.\nTwo.", before.Body)
	_, before, err = s.WikiVersion("vorpals", h[1].Version)
	require.NoError(t, err)
	assert.Equal(t, p.Body, before.Body, "the first edit is compared with the ready-made page")
	page, before, err = s.WikiVersion("vorpals", 0)
	require.NoError(t, err)
	assert.Nil(t, before)
	_, err = s.SaveWiki("a", page.Page, h[0].Version, "", t0)
	require.NoError(t, err)

	_, _, err = s.WikiVersion("damage", h[0].Version)
	assert.ErrorIs(t, err, ErrNotYours, "another page's version")
	refusedWith(t, s.DeleteWiki("a", "damage", 0, t0), "not deleted")
}

// TestWikiOwnPage: players' pages can be added, deleted and brought back.
func TestWikiOwnPage(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 30)}, ingest.Cursor{}))
	p := wiki.Page{Title: "  My  Build! ", Group: "Nowhere", Icon: "../x", Body: "Hi"}
	slug, err := s.SaveWiki("a", p, 0, "", t0)
	require.NoError(t, err)
	assert.Equal(t, "my-build", slug)
	_, err = s.SaveWiki("a", p, 0, "", t0)
	refusedWith(t, err, "already a page called that")
	v, err := s.Wiki("a")
	require.NoError(t, err)
	got := findWiki(v, slug)
	require.NotNil(t, got)
	assert.Equal(t, wiki.PlayersGroup, got.Group)
	assert.Empty(t, got.Icon)
	assert.True(t, v.Recent[0].New)

	require.NoError(t, s.DeleteWiki("a", slug, got.Version, t0))
	assert.ErrorIs(t, s.DeleteWiki("a", slug, got.Version, t0), ErrNotYours, "gone already")
	v, err = s.Wiki("a")
	require.NoError(t, err)
	assert.Nil(t, findWiki(v, slug))
	h, err := s.WikiHistory(slug)
	require.NoError(t, err)
	require.Len(t, h, 2)
	assert.True(t, h[0].Gone)
	_, err = s.SaveWiki("a", got.Page, h[0].Version, "", t0)
	require.NoError(t, err, "put back just as it was")
	v, err = s.Wiki("a")
	require.NoError(t, err)
	assert.NotNil(t, findWiki(v, slug))
	_, err = s.SaveWiki("a", wiki.Page{Slug: "never-was", Title: "X", Body: "Y"}, 0, "", t0)
	assert.ErrorIs(t, err, ErrNotYours)
}

func TestWikiLimits(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 30)}, ingest.Cursor{}))
	for want, p := range map[string]wiki.Page{
		"Give the page a title": {Body: "x"},
		"is empty":              {Title: "x", Body: " \n "},
		"title is too long":     {Title: strings.Repeat("é", wikiTitleMax+1), Body: "x"},
		"summary is too long":   {Title: "x", Summary: strings.Repeat("x", wikiSummaryMax+1), Body: "x"},
		"page is too long":      {Title: "x", Body: strings.Repeat("x", wikiBodyMax+1)},
		"at least one letter":   {Title: "???", Body: "x"},
	} {
		_, err := s.SaveWiki("a", p, 0, "", t0)
		refusedWith(t, err, want)
	}
	for i := range wikiSavesHour {
		_, err := s.SaveWiki("a", wiki.Page{Title: strings.Repeat("x", i+1), Body: "x"}, 0, "", t0)
		require.NoError(t, err)
	}
	last := wiki.Page{Title: "One more", Body: "x"}
	_, err := s.SaveWiki("a", last, 0, "", t0)
	refusedWith(t, err, "Take a break")
	_, err = s.SaveWiki("a", last, 0, "", t0.Add(2*time.Hour))
	require.NoError(t, err)
}

// TestWikiOutlivesSeasons: a new season keeps every version.
func TestWikiOutlivesSeasons(t *testing.T) {
	dir := t.TempDir()
	old := openTestStore(t)
	require.NoError(t, old.Apply([]ingest.Hit{hit(1, "a", 30)}, ingest.Cursor{}))
	slug, err := old.SaveWiki("a", wiki.Page{Title: "Kept", Body: "x"}, 0, "why", t0)
	require.NoError(t, err)
	want, err := old.WikiHistory(slug)
	require.NoError(t, err)
	_, err = old.db.Exec(`VACUUM INTO ?`, filepath.Join(dir, "old.db"))
	require.NoError(t, err)
	_, err = NewSeason(filepath.Join(dir, "old.db"), filepath.Join(dir, "new.db"), t0)
	require.NoError(t, err)
	s, err := OpenStore(filepath.Join(dir, "new.db"))
	require.NoError(t, err)
	defer s.Close()
	got, err := s.WikiHistory(slug)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}
