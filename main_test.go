package main

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
	"github.com/seventy-two/slopmaster/internal/web"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStateIsGzipped (B6): the page's JSON goes gzipped when the browser
// takes it; the page itself and the event stream don't.
func TestStateIsGzipped(t *testing.T) {
	srv := web.NewServer(&web.Server{Files: pageFiles(), Store: openTestStore(t)})
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	zr, err := gzip.NewReader(rec.Body)
	require.NoError(t, err)
	var st store.State
	require.NoError(t, json.NewDecoder(zr).Decode(&st))
	assert.NotEmpty(t, st.Raid.Name)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	assert.Empty(t, rec.Header().Get("Content-Encoding"), "only when asked")
	assert.True(t, json.Valid(rec.Body.Bytes()))

	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Empty(t, rec.Header().Get("Content-Encoding"))
	assert.Contains(t, rec.Body.String(), "Slopmaster")
}

func TestBossSprites(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bush.png"), []byte("png"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bush-mecha.png"), []byte("png"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "blair.png"), []byte("png"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bush-void.png"), []byte("png"), 0o644))
	f := bossSprites(dir)
	path := func(u string) string { return strings.SplitN(u, "?v=", 2)[0] }
	assert.Equal(t, "/bosses/bush.png", path(f("bush", game.Normal)))
	assert.Contains(t, f("bush", game.Normal), "?v=", "versioned, so a redraw isn't cached")
	assert.Equal(t, "/bosses/bush-mecha.png", path(f("bush", game.Mecha)))
	assert.Equal(t, "/bosses/bush-void.png", path(f("bush", game.Void)))
	assert.Equal(t, "/bosses/bush.png", path(f("bush", game.Nuclear)), "no Nuclear picture: the normal one")
	assert.Equal(t, "/bosses/blair.png", path(f("blair", game.Mecha)), "no Mecha picture: the normal one")
	assert.Equal(t, "", f("nobody", game.Normal))

	srv := web.NewServer(&web.Server{Files: pageFiles(), Store: openTestStore(t), BossDir: dir})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/bosses/bush.png", nil))
	assert.Equal(t, 200, rec.Code)
}

func TestBossAnims(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "anim"), 0o755))
	for _, f := range []string{"rho-idle.webp", "rho-attack.webp", "tau-attack.webp"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "anim", f), []byte("webp"), 0o644))
	}
	f := bossAnims(dir)
	assert.Regexp(t, `^/bosses/anim/rho\?v=\w+$`, f("rho", game.Normal))
	assert.Empty(t, f("rho", game.Mecha), "her Mecha is another picture")
	assert.Empty(t, f("tau", game.Normal), "no idle, no animation")
	assert.Empty(t, bossAnims(t.TempDir())("rho", game.Normal), "no folder")
}

func TestFestive(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "xmas"), 0o755))
	for _, f := range []string{"rho.png", "pet-rho.png", "xmas/rho.png"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, f), []byte("png"), 0o644))
	}
	now := hatsOff.Add(-time.Second)
	f := festive(bossSprites(dir), bossSprites(filepath.Join(dir, "xmas")), func() time.Time { return now })
	assert.Contains(t, f("rho", game.Normal), "/bosses/xmas/rho.png?v=")
	assert.Contains(t, f("pet-rho", game.Normal), "/bosses/pet-rho.png?v=", "no hat: as usual")
	now = hatsOff
	assert.Contains(t, f("rho", game.Normal), "/bosses/rho.png?v=", "Christmas is over")
	page, err := os.ReadFile("web/index.html")
	require.NoError(t, err)
	assert.Contains(t, string(page), "Date.UTC(2027, 0, 2)", "the page stops with the hats")
}

func TestLoadRoster(t *testing.T) {
	defer game.SetRoster(game.DefaultRoster)
	path := filepath.Join(t.TempDir(), "roster.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"ladder":[{"id":"a","name":"Alpha","weak":"short"}],"raid":[{"id":"r","name":"Rho"}]}`), 0o644))
	require.NoError(t, loadRoster(path))
	assert.Equal(t, "Alpha", game.Ladder(0, game.WallStart).Name)
	assert.Equal(t, "Rho", game.Raid(0).Name)
	require.NoError(t, os.WriteFile(path, []byte(`{"ladder":[]}`), 0o644))
	assert.Error(t, loadRoster(path))
}

func TestStaticPage(t *testing.T) {
	srv := web.NewServer(&web.Server{Files: pageFiles(), Store: openTestStore(t)})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 200, rec.Code)
	assert.Contains(t, rec.Body.String(), "Slopmaster")
}

func TestEffectLibrariesAreServed(t *testing.T) {
	// embed skips files starting with "_" unless told not to; effects import
	// their category's _lib.js.
	srv := web.NewServer(&web.Server{Files: pageFiles(), Store: openTestStore(t)})
	for _, path := range []string{"/pixelfx/fx/impacts/_lib.js", "/pixelfx/fx/impacts/crit-hit.js", "/pixelfx/core/index.js"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		assert.Equal(t, 200, rec.Code, path)
	}
}

func TestEverySpriteExists(t *testing.T) {
	for _, g := range game.Guns {
		path := "web/sprites/guns/" + strings.ToLower(strings.ReplaceAll(g, " ", "-")) + ".png"
		_, err := webFiles.Open(path)
		assert.NoError(t, err, g)
	}
	for id := range game.Things {
		_, err := webFiles.Open("web/sprites/items/" + id + ".png")
		assert.NoError(t, err, id)
	}
}

func TestIngestCountsHits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	appendLog(t, path, line(1, "a", "old", nil))
	s := openTestStore(t)
	in := &ingest.Ingester{Path: path, GuildID: guild, ChannelID: channel}
	mu := &sync.Mutex{}
	n, err := ingestLog(s, in, mu)
	require.NoError(t, err)
	assert.Zero(t, n, "first run")
	appendLog(t, path, line(2, "a", "hello", nil), line(3, "b", "hi", nil))
	n, err = ingestLog(s, in, mu)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
}

// Helpers: the store as the store package's tests set it up, and lines of
// evelyn's message log (as in the ingest package's tests).

const (
	guild   = "g1"
	channel = "c1"
)

func openTestStore(t *testing.T) *store.Store {
	s, err := store.OpenTest(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func line(id int, author, content string, mod func(map[string]any)) string {
	r := map[string]any{
		"id": fmt.Sprint(id), "guild_id": guild, "channel_id": channel,
		"author_id": author, "author_name": "Name " + author, "type": 0,
		"timestamp": time.Date(2026, 12, 9, 12, 0, id%60, 0, time.UTC), "content": content,
	}
	if mod != nil {
		mod(r)
	}
	b, _ := json.Marshal(r)
	return string(b) + "\n"
}

func appendLog(t *testing.T, path string, lines ...string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	require.NoError(t, err)
	defer f.Close()
	for _, l := range lines {
		_, err := f.WriteString(l)
		require.NoError(t, err)
	}
}

func TestBossScenes(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "scene"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scene", "boss-1.png"), []byte("x"), 0o644))
	scene := bossScenes(dir)
	require.Contains(t, scene("boss-1", game.Normal), "/bosses/scene/boss-1.png?v=")
	require.Empty(t, scene("boss-1", game.Mega), "variants have backdrops of their own")
	require.Empty(t, scene("boss-2", game.Normal))
}
