package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	guild   = "g1"
	channel = "c1"
)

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

func TestCountChars(t *testing.T) {
	assert.Equal(t, 5, CountChars("hello"))
	assert.Equal(t, 11, CountChars("hello   \n\n world"))
	assert.Equal(t, 4, CountChars("look https://example.com/a/very/long/link"))
	assert.Equal(t, 2, CountChars("<:kek:123456789> hi <@123> <@!45> <#678> <@&9> <t:1700000000:R>"))
	assert.Equal(t, 3, CountChars("héé"))
	assert.Equal(t, MaxChars, CountChars(strings.Repeat("x", 5000)))
	assert.Equal(t, 0, CountChars("   "))
}

func TestIngestFilters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	appendLog(t, path, line(1, "a", "before the game", nil))

	hits, cur, err := in.Read(Cursor{}, true)
	require.NoError(t, err)
	assert.Empty(t, hits, "first run starts at the end")

	appendLog(t, path,
		line(2, "a", "hello there", nil),
		line(3, "b", "a bot", func(r map[string]any) { r["bot"] = true }),
		line(4, "a", "other channel", func(r map[string]any) { r["channel_id"] = "c2" }),
		line(5, "a", "other guild", func(r map[string]any) { r["guild_id"] = "g2" }),
		line(6, "a", "!weather bristol", nil),
		line(7, "a", "joined", func(r map[string]any) { r["type"] = 7 }),
		line(8, "b", "a reply", func(r map[string]any) { r["type"] = 19; r["reply_to"] = "2" }),
		line(9, "a", "https://only.a/link", nil),
		"not json\n",
		`{"id":"10","guild_id":"g1","channel_id":"c1","author_id":"a","type":0,"content":"half a li`,
	)
	hits, cur, err = in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 2)
	assert.Equal(t, uint64(2), hits[0].MsgID)
	assert.Equal(t, 11, hits[0].Chars)
	assert.False(t, hits[0].Reply)
	assert.Equal(t, "Name a", hits[0].Name)
	assert.True(t, hits[1].Reply)
	assert.Equal(t, uint64(8), cur.LastID)

	// The half-written line is finished later.
	appendLog(t, path, `ne"}`+"\n")
	hits, cur, err = in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(10), hits[0].MsgID)

	// A replaced log is read from the start without repeats.
	require.NoError(t, os.WriteFile(path, []byte(line(2, "a", "hello there", nil)+line(11, "a", "new", nil)), 0600))
	hits, _, err = in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(11), hits[0].MsgID)
}

func TestIngestMissingLog(t *testing.T) {
	in := &Ingester{Path: filepath.Join(t.TempDir(), "none.jsonl")}
	hits, cur, err := in.Read(Cursor{Offset: 5}, false)
	require.NoError(t, err)
	assert.Empty(t, hits)
	assert.Equal(t, int64(5), cur.Offset)
}

func openTestStore(t *testing.T) *Store {
	s, err := OpenStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

var t0 = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func hit(id uint64, user string, chars int) Hit {
	return Hit{MsgID: id, UserID: user, Name: "Name " + user, Chars: chars, At: t0}
}

func TestApplyDamagesRaidAndLadder(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 100), hit(2, "b", 50)}, Cursor{Offset: 10, LastID: 2}))

	st, err := s.State("a")
	require.NoError(t, err)
	// Raid boss 1 has no weakness to these; crits may double a hit.
	assert.GreaterOrEqual(t, st.Raid.Dmg, int64(150))
	assert.Equal(t, "Raid boss 1", st.Raid.Name)
	require.Len(t, st.RaidTop, 2)
	assert.Equal(t, "Name a", st.RaidTop[0].Name)
	require.NotNil(t, st.Me)
	assert.Equal(t, "Boss 1", st.Me.Boss.Name)
	assert.GreaterOrEqual(t, st.Me.Boss.Dmg, int64(100))
	assert.Equal(t, int64(1), st.Me.Messages)
	require.Len(t, st.Hits, 2)
	assert.Equal(t, "b", st.Hits[0].User, "newest first")

	cur, ok, err := s.Cursor()
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, Cursor{Offset: 10, LastID: 2}, cur)
}

func TestLadderKillDropsLootAndCarriesOver(t *testing.T) {
	s := openTestStore(t)
	// Boss 1 has 300 HP, Boss 2 550 (weak to short): 1,000 characters kills
	// Boss 1 and Boss 2 and goes into Boss 3, whatever the crit.
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 1000)}, Cursor{}))
	st, err := s.State("a")
	require.NoError(t, err)
	assert.GreaterOrEqual(t, st.Me.Boss.Idx, 2)
	assert.Positive(t, st.Me.Boss.Dmg)
	assert.GreaterOrEqual(t, len(st.Me.Items), st.Me.Boss.Idx, "an item per kill")
	for _, it := range st.Me.Items {
		assert.False(t, it.Equipped)
		assert.NotEmpty(t, it.RarityName)
		assert.Contains(t, []string{"Boss 1", "Boss 2", "Boss 3", "Boss 4"}, it.Source)
	}
	var ladderKills int
	for _, k := range st.Kills {
		if k.Kind == "ladder" {
			ladderKills++
			assert.Equal(t, "Name a", k.User)
		}
	}
	assert.Equal(t, st.Me.Boss.Idx, ladderKills)
}

func TestRaidKillSharesLoot(t *testing.T) {
	s := openTestStore(t)
	// 3,000 HP: a and b take it down together, c never hits it.
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 2000), hit(2, "b", 2000)}, Cursor{}))
	require.NoError(t, s.TouchUser("c", "Name c"))

	st, err := s.State("")
	require.NoError(t, err)
	assert.Equal(t, 1, st.Raid.Idx, "the next raid boss is up")
	assert.Equal(t, "Raid boss 2", st.Raid.Name)
	assert.Positive(t, st.Raid.Dmg, "overflow carries on")

	ann, err := s.Announcements(0)
	require.NoError(t, err)
	var raid *KillView
	for i := range ann {
		if ann[i].Kind == "raid" {
			raid = &ann[i]
		}
	}
	require.NotNil(t, raid)
	assert.Equal(t, "Raid boss 1", raid.Boss)
	require.Len(t, raid.Top, 2)
	assert.Equal(t, int64(3000), raid.Top[0].Dmg+raid.Top[1].Dmg)
	names := map[string]bool{}
	for _, d := range raid.Drops {
		names[d.Name] = true
	}
	assert.Equal(t, map[string]bool{"Name a": true, "Name b": true}, names)

	c, err := s.State("c")
	require.NoError(t, err)
	assert.Empty(t, c.Me.Items)

	later, err := s.Announcements(ann[len(ann)-1].ID)
	require.NoError(t, err)
	assert.Empty(t, later)
}

func TestApplyIsDeterministic(t *testing.T) {
	run := func() *State {
		s := openTestStore(t)
		for i := 1; i <= 40; i++ {
			require.NoError(t, s.Apply([]Hit{hit(uint64(i), "a", 150)}, Cursor{}))
		}
		st, err := s.State("a")
		require.NoError(t, err)
		return st
	}
	a, b := run(), run()
	assert.Equal(t, a.Me, b.Me)
	assert.Equal(t, a.Raid, b.Raid)
}

func TestGearChangesDamage(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	id, err := addItem(s.db, "a", game.Item{Slot: game.Weapon, Rarity: game.Heroic, Name: "Heroic weapon",
		Affixes: []game.Affix{{Kind: game.AffixPower, Value: 100}}}, "test", t0)
	require.NoError(t, err)
	require.NoError(t, s.Equip("a", id))
	assert.ErrorIs(t, s.Equip("b", id), ErrNotYours)

	// Message 3's crit roll doesn't crit (checked), so 100 chars at +100% is 200.
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 100)}, Cursor{}))
	st, err := s.State("a")
	require.NoError(t, err)
	require.False(t, st.Hits[0].Crit)
	assert.Equal(t, int64(200), st.Hits[0].Raid)
	assert.True(t, st.Me.Items[0].Equipped)

	require.NoError(t, s.Unequip("a", game.Weapon))
	st, err = s.State("a")
	require.NoError(t, err)
	assert.False(t, st.Me.Items[0].Equipped)
}

func TestEquipReplacesSlot(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	one, _ := addItem(s.db, "a", game.Item{Slot: game.Weapon, Name: "one"}, "test", t0)
	two, _ := addItem(s.db, "a", game.Item{Slot: game.Weapon, Name: "two"}, "test", t0)
	require.NoError(t, s.Equip("a", one))
	require.NoError(t, s.Equip("a", two))
	worn, err := gear(s.db, "a")
	require.NoError(t, err)
	require.Len(t, worn, 1)
	assert.Equal(t, "two", worn[0].Name)
}

func TestLinks(t *testing.T) {
	key := []byte("secret")
	now := t0
	tok := SignLink(key, LinkClaims{User: "a", Name: "Ann", Expires: now.Add(15 * time.Minute).Unix()})

	c, err := VerifyLink(key, tok, now)
	require.NoError(t, err)
	assert.Equal(t, "a", c.User)
	assert.Equal(t, "Ann", c.Name)

	_, err = VerifyLink(key, tok, now.Add(16*time.Minute))
	assert.Error(t, err, "expired")
	_, err = VerifyLink([]byte("other"), tok, now)
	assert.Error(t, err, "wrong key")
	_, err = VerifyLink(key, tok+"x", now)
	assert.Error(t, err, "tampered signature")
	_, err = VerifyLink(key, "e30."+strings.Split(tok, ".")[1], now)
	assert.Error(t, err, "tampered claims")
	_, err = VerifyLink(nil, tok, now)
	assert.Error(t, err, "no key")
	far := SignLink(key, LinkClaims{User: "a", Expires: now.Add(48 * time.Hour).Unix()})
	_, err = VerifyLink(key, far, now)
	assert.Error(t, err, "too far ahead")
}

// TestLinkMatchesEvelyn pins the token format: Evelyn's commands/slop test
// expects exactly this token for the same claims.
func TestLinkMatchesEvelyn(t *testing.T) {
	const evelyn = "eyJ1IjoiYSIsIm4iOiJBbm4iLCJlIjoxNzY1MjgxNjAwfQ.tiuOiSRD5r8W4EfH-gD5Idy7Tqtq6rsva8p_pnSU4MY"
	assert.Equal(t, evelyn, SignLink([]byte("secret"), LinkClaims{User: "a", Name: "Ann", Expires: 1765281600}))
	c, err := VerifyLink([]byte("secret"), evelyn, time.Unix(1765281600-60, 0))
	require.NoError(t, err)
	assert.Equal(t, "Ann", c.Name)
}

func TestSessions(t *testing.T) {
	s := openTestStore(t)
	tok, err := s.NewSession("a", t0)
	require.NoError(t, err)
	u, err := s.SessionUser(tok, t0.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, "a", u)
	u, _ = s.SessionUser(tok, t0.Add(SessionLife+time.Hour))
	assert.Empty(t, u, "expired")
	u, _ = s.SessionUser("nope", t0)
	assert.Empty(t, u)
	require.NoError(t, s.EndSession(tok))
	u, _ = s.SessionUser(tok, t0)
	assert.Empty(t, u)
}

func TestWebLoginAndEquip(t *testing.T) {
	s := openTestStore(t)
	key := []byte("k")
	srv := NewServer(&Server{Store: s, LinkKey: key, Now: func() time.Time { return t0 }})

	// No login: the raid is visible, there's no "me".
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	require.Equal(t, 200, rec.Code)
	var st State
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &st))
	assert.Nil(t, st.Me)
	assert.Equal(t, "Raid boss 1", st.Raid.Name)

	// A bad link goes back to the page.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/login?t=junk", nil))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "/?login=expired", rec.Header().Get("Location"))
	assert.Empty(t, rec.Result().Cookies())

	// A good one logs in.
	tok := SignLink(key, LinkClaims{User: "a", Name: "Ann", Expires: t0.Add(time.Minute).Unix()})
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/login?t="+tok, nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	srv.ServeHTTP(rec, req)
	require.Equal(t, http.StatusSeeOther, rec.Code)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.True(t, cookies[0].HttpOnly)
	assert.True(t, cookies[0].Secure)

	get := func() State {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/state", nil)
		req.AddCookie(cookies[0])
		srv.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code)
		var st State
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &st))
		return st
	}
	st = get()
	require.NotNil(t, st.Me)
	assert.Equal(t, "Ann", st.Me.Name)

	id, _ := addItem(s.db, "a", game.Item{Slot: game.Trinket, Name: "t"}, "test", t0)
	post := func(path, body, origin string, withCookie bool) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Host = "slop.example"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if withCookie {
			req.AddCookie(cookies[0])
		}
		srv.ServeHTTP(rec, req)
		return rec.Code
	}
	assert.Equal(t, http.StatusForbidden, post("/api/equip", fmt.Sprintf(`{"id":%d}`, id), "https://evil.example", true))
	assert.Equal(t, http.StatusUnauthorized, post("/api/equip", fmt.Sprintf(`{"id":%d}`, id), "https://slop.example", false))
	assert.Equal(t, http.StatusNotFound, post("/api/equip", `{"id":9999}`, "https://slop.example", true))
	assert.Equal(t, http.StatusOK, post("/api/equip", fmt.Sprintf(`{"id":%d}`, id), "https://slop.example", true))
	assert.True(t, get().Me.Items[0].Equipped)
	assert.Equal(t, http.StatusOK, post("/api/unequip", `{"slot":"trinket"}`, "https://slop.example", true))
	assert.False(t, get().Me.Items[0].Equipped)

	assert.Equal(t, http.StatusNoContent, post("/api/logout", ``, "https://slop.example", true))
	assert.Nil(t, get().Me)
}

func TestStaticPage(t *testing.T) {
	srv := NewServer(&Server{Store: openTestStore(t)})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 200, rec.Code)
	assert.Contains(t, rec.Body.String(), "Slopmaster")
}

func TestInternal(t *testing.T) {
	s := openTestStore(t)
	mu := &sync.Mutex{}
	in := &Internal{Store: s, Mu: mu, Now: func() time.Time { return t0 }}
	post := func(body string) int {
		rec := httptest.NewRecorder()
		in.ServeHTTP(rec, httptest.NewRequest("POST", "/debug/hit", strings.NewReader(body)))
		return rec.Code
	}
	assert.Equal(t, http.StatusNotFound, post(`{"user":"a","name":"A","chars":10}`), "debug is off")

	in.AllowDebug = true
	assert.Equal(t, http.StatusInternalServerError, post(`{"user":"a","name":"A","chars":10}`), "no cursor yet")
	require.NoError(t, s.SetCursor(Cursor{Offset: 7, LastID: 3}))
	assert.Equal(t, http.StatusBadRequest, post(`{"user":"a"}`))
	assert.Equal(t, http.StatusNoContent, post(`{"user":"a","name":"A","chars":4000}`))
	cur, _, _ := s.Cursor()
	assert.Equal(t, Cursor{Offset: 7, LastID: 3}, cur, "the cursor is kept")

	rec := httptest.NewRecorder()
	in.ServeHTTP(rec, httptest.NewRequest("GET", "/kills?after=0", nil))
	require.Equal(t, 200, rec.Code)
	db, _ := s.DBID()
	assert.Len(t, db, 16)
	assert.Equal(t, db, rec.Header().Get("X-Slop-DB"))
	var ks []KillView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ks))
	require.NotEmpty(t, ks)
	assert.Equal(t, "raid", ks[0].Kind)
}

func TestEventsPushChanges(t *testing.T) {
	hub := NewHub()
	srv := httptest.NewServer(NewServer(&Server{Store: openTestStore(t), Hub: hub}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/events")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
	assert.Equal(t, "no", resp.Header.Get("X-Accel-Buffering"))

	r := bufio.NewReader(resp.Body)
	first, err := r.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "retry: 3000\n", first)
	require.Eventually(t, func() bool { return hub.Subscribers() == 1 }, time.Second, 10*time.Millisecond)

	hub.Notify()
	hub.Notify() // two quick notices may arrive as one
	var got string
	for got != "data: changed\n" {
		got, err = r.ReadString('\n')
		require.NoError(t, err)
	}
	resp.Body.Close()
	require.Eventually(t, func() bool { return hub.Subscribers() == 0 }, time.Second, 10*time.Millisecond)
}

func TestIngestCountsHits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	appendLog(t, path, line(1, "a", "old", nil))
	s := openTestStore(t)
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	mu := &sync.Mutex{}
	n, err := ingest(s, in, mu)
	require.NoError(t, err)
	assert.Zero(t, n, "first run")
	appendLog(t, path, line(2, "a", "hello", nil), line(3, "b", "hi", nil))
	n, err = ingest(s, in, mu)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
}

func TestOnlyVeryRareLadderDropsAreAnnounced(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Ann"))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	for seed := uint64(1); seed <= 3000; seed++ {
		require.NoError(t, killLadder(tx, "a", "Ann", 5, game.Ladder(5), rand.New(rand.NewPCG(seed, 1)), t0))
	}
	require.NoError(t, tx.Commit())

	all, err := s.kills(`ORDER BY k.id`)
	require.NoError(t, err)
	ann, err := s.kills(`WHERE k.announce = 1 ORDER BY k.id`) // Announcements pages by 20
	require.NoError(t, err)
	announced := map[int64]bool{}
	for _, k := range ann {
		announced[k.ID] = true
	}
	for _, k := range all {
		var notable bool
		for _, d := range k.Drops {
			notable = notable || d.Notable
			assert.NotEmpty(t, d.RarityName)
			assert.Regexp(t, `^#[0-9a-f]{6}$`, d.Color)
		}
		assert.Equal(t, notable, announced[k.ID], "kill %d: %+v", k.ID, k.Drops)
	}
	// Mythic or better is 1.5%, 2.1% with this boss's luck: ~64 of 3,000.
	assert.InDelta(t, 64, len(ann), 25)
}
