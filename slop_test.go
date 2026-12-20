package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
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
	assert.Equal(t, 3, CountChars(strings.Repeat("x", 5000)), "spam")
	assert.Equal(t, 3, CountChars(strings.Repeat("a", 216)))
	assert.Equal(t, 18, CountChars(strings.Repeat("noodle", 60)))
	assert.Equal(t, 19, CountChars("fuck you hitler "+strings.Repeat("!", 140)))
	assert.Equal(t, 11, CountChars("e"+strings.Repeat("z", 60)+" health"))
	assert.Equal(t, 6, CountChars("hahahahahahahaha"))
	assert.Equal(t, 7, CountChars("a a a a a a a a a"))
	assert.Equal(t, 32, CountChars("that boss was too strong, really"), "ordinary chat is untouched")
	assert.Equal(t, 12, CountChars("bookkeeper!!"), "short doubles are fine")
	assert.Equal(t, 0, CountChars("   "))
}

func TestMessageChars(t *testing.T) {
	assert.Equal(t, 5, MessageChars("hello", 0, 0))
	assert.Equal(t, 4+15, MessageChars("look https://example.com/a/very/long/link", 0, 0), "a link is 15")
	assert.Equal(t, 30, MessageChars("https://a.example https://b.example", 0, 0))
	assert.Equal(t, 15, MessageChars("", 1, 0), "an image on its own")
	assert.Equal(t, 2+30+15, MessageChars("hi", 2, 1), "two uploads and a sticker")
	assert.Equal(t, 2, MessageChars("<:kek:123> hi", 0, 0), "custom emoji still count for nothing")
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
		line(9, "a", "<:only:123> <@456>", nil),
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

	// With no channel set, every channel in the guild counts.
	everywhere := &Ingester{Path: path, GuildID: guild}
	hits, _, err = everywhere.Read(Cursor{Offset: 0}, false)
	require.NoError(t, err)
	var ids []uint64
	for _, h := range hits {
		ids = append(ids, h.MsgID)
	}
	assert.Equal(t, []uint64{1, 2, 4, 8}, ids)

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

func TestLines(t *testing.T) {
	assert.Equal(t, 0, Lines("  \n "))
	assert.Equal(t, 1, Lines("one line"))
	assert.Equal(t, 1, Lines("\n\none line\n\n"))
	assert.Equal(t, 4, Lines("a\nb\nc\nd"))
	assert.Equal(t, 5, Lines("para one\n\npara two\n\npara three"), "blank lines between paragraphs count")
	assert.Equal(t, 3, Lines("a\r\nb\r\nc"))
}

func TestLongMessagesDoNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	_, cur, err := in.Read(Cursor{}, true)
	require.NoError(t, err)
	appendLog(t, path,
		line(2, "a", "four\nshort\nlines\nhere", nil),
		line(3, "a", "Great question! Here's a breakdown:\n\n1. First\n2. Second\n3. Third", nil),
	)
	hits, cur, err := in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(2), hits[0].MsgID)

	// One huge line is a paste too; a long link is just 15.
	appendLog(t, path,
		line(4, "a", prose(MaxMessageChars), nil),
		line(5, "a", prose(MaxMessageChars+1), nil),
		line(6, "a", "short https://example.com/"+strings.Repeat("y", 400), nil),
		line(7, "a", "", func(r map[string]any) { r["attachments"] = 1 }),
	)
	hits, _, err = in.Read(cur, false)
	require.NoError(t, err)
	var ids []uint64
	for _, h := range hits {
		ids = append(ids, h.MsgID)
	}
	assert.Equal(t, []uint64{4, 6, 7}, ids, "an image on its own counts now")
}

func TestIngestMissingLog(t *testing.T) {
	in := &Ingester{Path: filepath.Join(t.TempDir(), "none.jsonl")}
	hits, cur, err := in.Read(Cursor{Offset: 5}, false)
	require.NoError(t, err)
	assert.Empty(t, hits)
	assert.Equal(t, int64(5), cur.Offset)
}

func openTestStore(t *testing.T) *Store {
	// Neutral bosses: weaknesses and resistances are random and would move
	// every damage figure. TestBossTraits turns them on.
	rollTraits = func(game.RNG) game.Traits { return game.Traits{} }
	// No mutators either; TestMutators turns them on.
	rollMutator = func(game.RNG) game.Mutator { return game.NoMutator }
	// No daily jobs either; TestDailyJobs turns them on.
	dailyJobs = func(string) []game.Job { return nil }
	// Full-size sweeps: most fight tests predate the early ramp, which
	// TestEarlyRaidsHitSofter covers.
	sweepKills = func(int) int { return 10 }
	// The next raid boss arrives at once; TestNoRaidOverflow covers the minute.
	raidArrival = func() int64 { return 0 }
	// The wall clock for raid bosses' age; TestChatClock covers chat time.
	chatTime = false
	// No Overheat; TestOverheat covers it.
	overheatOn = false
	// Every raid kill posts; TestRaidPostsEveryFifth covers the real rule.
	game.RaidPostEvery = 1
	s, err := OpenStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	// Test players are old hands: they've opened the page (so they're named
	// in Discord) and had their Welcome Pack. newcomers turns this off.
	_, err = s.db.Exec(`CREATE TRIGGER test_old_hands AFTER INSERT ON users BEGIN
		UPDATE users SET joined = 1, welcomed = 1 WHERE id = NEW.id; END`)
	require.NoError(t, err)
	// The first raid boss spawned at t0, when test hits land.
	_, err = s.db.Exec(`UPDATE raids SET started = ?, clock_start = ? WHERE idx = 0`, t0.Unix(), t0.Unix())
	require.NoError(t, err)
	require.NoError(t, setChatClock(s.db, t0.Unix(), t0.Unix()))
	return s
}

// newcomers makes players arrive as they really do: not joined, no Welcome
// Pack yet.
func newcomers(t *testing.T, s *Store) {
	_, err := s.db.Exec(`DROP TRIGGER test_old_hands`)
	require.NoError(t, err)
}

var t0 = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func hit(id uint64, user string, chars int) Hit {
	return Hit{MsgID: id, UserID: user, Name: "Name " + user, Chars: chars, At: t0}
}

func TestApplyDamagesRaidAndLadder(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 100), hit(2, "b", 50)}, Cursor{Offset: 10, LastID: 2}))

	st, err := s.State("a", t0)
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
	// Boss 1 has 200 HP, Boss 2 207 (621 even as a Void variant): 2,000
	// characters kills both and goes on, whatever the crit or variant.
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 2000)}, Cursor{}))
	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, st.Me.Boss.Idx, 2)
	assert.Positive(t, st.Me.Boss.Dmg)
	assert.GreaterOrEqual(t, len(st.Me.Items), st.Me.Boss.Idx, "an item per kill")
	for _, it := range st.Me.Items {
		assert.False(t, it.Equipped)
		if it.Kind == game.KindWeapon {
			assert.NotEmpty(t, it.RarityName)
		}
		assert.Regexp(t, `^((Mega|Mecha|Nuclear|Void)-)?Boss ([1-9]|1[0-9])$`, it.Source)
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
	// 5,000 HP: a and b take it down together, c never hits it.
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 3000), hit(2, "b", 3000)}, Cursor{}))
	require.NoError(t, s.TouchUser("c", "Name c"))

	st, err := s.State("", t0)
	require.NoError(t, err)
	assert.Equal(t, 1, st.Raid.Idx, "the next raid boss is up")
	assert.True(t, strings.HasSuffix(st.Raid.Name, "Raid boss 2"), st.Raid.Name) // perhaps a variant
	assert.Zero(t, st.Raid.Dmg, "damage past the kill is lost (T6)")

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
	assert.Equal(t, int64(game.RaidBaseHP), raid.Top[0].Dmg+raid.Top[1].Dmg)
	names := map[string]bool{}
	for _, d := range raid.Drops {
		names[d.Name] = true
	}
	assert.Equal(t, map[string]bool{"Name a": true, "Name b": true}, names)

	c, err := s.State("c", t0)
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
		st, err := s.State("a", t0)
		require.NoError(t, err)
		return st
	}
	a, b := run(), run()
	assert.Equal(t, a.Me, b.Me)
	assert.Equal(t, a.Raid, b.Raid)
}

// give adds an item to a player's bag and returns its ID.
func give(t *testing.T, s *Store, user string, it game.Item) int64 {
	t.Helper()
	require.NoError(t, s.TouchUser(user, "Name "+user))
	id, err := addItem(s.db, user, it, "test", t0)
	require.NoError(t, err)
	return id
}

func weapon(level int, power bool, powerUps ...string) game.Item {
	w := &game.Weapon{Gun: "Minigun", Level: level, Power: power, PowerUps: powerUps}
	if power {
		w.Slots = 5 + level
	}
	return game.Item{Kind: game.KindWeapon, Rarity: game.Heroic, Weapon: w}
}

func thing(id string) game.Item { return game.Item{Kind: game.Things[id].Kind, Thing: id} }

func mine(t *testing.T, s *Store, user string) *MeView {
	t.Helper()
	st, err := s.State(user, t0)
	require.NoError(t, err)
	require.NotNil(t, st.Me)
	return st.Me
}

func mineAt(t *testing.T, s *Store, user string, at time.Time) *MeView {
	t.Helper()
	st, err := s.State(user, at)
	require.NoError(t, err)
	require.NotNil(t, st.Me)
	return st.Me
}

func find(me *MeView, id int64) ItemView {
	for _, it := range me.Items {
		if it.ID == id {
			return it
		}
	}
	return ItemView{}
}

func refused(t *testing.T, err error, want string) {
	t.Helper()
	why, ok := isRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	assert.Contains(t, why, want)
}

func TestWeaponChangesDamage(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(10, false))
	msg, err := s.Use("a", id, t0)
	require.NoError(t, err)
	assert.Equal(t, "The Heroic Minigun is a Minigun +10.", msg, "wearing identifies it")
	_, err = s.Use("b", id, t0)
	assert.ErrorIs(t, err, ErrNotYours)

	// Message 3's crit roll doesn't crit (checked), so 100 chars at +200% is 300.
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 100)}, Cursor{}))
	st, err := s.State("a", t0)
	require.NoError(t, err)
	require.False(t, st.Hits[0].Crit)
	assert.Equal(t, int64(300), st.Hits[0].Raid)
	me := find(st.Me, id)
	assert.True(t, me.Equipped)
	assert.Equal(t, "Unequip", me.Action)

	// The side bar shows it.
	require.Len(t, st.Players, 1)
	require.NotNil(t, st.Players[0].Weapon)
	assert.Equal(t, "Minigun +10", st.Players[0].Weapon.Name)
	assert.Equal(t, int64(300), st.Players[0].Dealt)

	_, err = s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	assert.False(t, find(mine(t, s, "a"), id).Equipped)
}

func TestCursedWeaponSticks(t *testing.T) {
	s := openTestStore(t)
	cursed := give(t, s, "a", weapon(-2, false))
	other := give(t, s, "a", weapon(3, false))
	msg, err := s.Use("a", cursed, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "It's cursed!")
	assert.Equal(t, "Your weapon is cursed", find(mine(t, s, "a"), other).Why)

	_, err = s.Use("a", other, t0)
	refused(t, err, "cursed")
	_, err = s.Unequip("a", "weapon", t0)
	refused(t, err, "cursed")

	// -2 is -20%: message 3 doesn't crit, 100 chars do 80.
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 100)}, Cursor{}))
	st, _ := s.State("a", t0)
	assert.Equal(t, int64(80), st.Hits[0].Raid)

	repair := give(t, s, "a", thing("repair"))
	msg, err = s.Use("a", repair, t0)
	require.NoError(t, err)
	assert.Equal(t, "The curse lifts: your Minigun -2 is now a Minigun +0.", msg)
	_, err = s.Use("a", other, t0)
	require.NoError(t, err)
	assert.Empty(t, find(mine(t, s, "a"), repair).Name, "the kit is used up")
}

func TestPowerUpsAndKits(t *testing.T) {
	s := openTestStore(t)
	plain := give(t, s, "a", weapon(1, false))
	dmg := give(t, s, "a", thing("damage5"))
	_, err := s.Use("a", dmg, t0)
	refused(t, err, "Weapon of Power")

	_, err = s.Use("a", plain, t0)
	require.NoError(t, err)
	assert.Equal(t, "Only a Weapon of Power has power-up slots.", find(mine(t, s, "a"), dmg).Why)

	gold := give(t, s, "a", thing("gold"))
	msg, err := s.Use("a", gold, t0)
	require.NoError(t, err)
	assert.Equal(t, "Your Minigun +1 is now a Minigun of Power +1 with 6 power-up slots.", msg)

	msg, err = s.Use("a", dmg, t0)
	require.NoError(t, err)
	assert.Equal(t, "Super Damage slotted into your Minigun of Power +1 (1 of 6 slots).", msg)
	second := give(t, s, "a", thing("damage5"))
	_, err = s.Use("a", second, t0)
	refused(t, err, "as many Super Damage")

	up := give(t, s, "a", thing("upgrade"))
	msg, err = s.Use("a", up, t0)
	require.NoError(t, err)
	assert.Equal(t, "Your Minigun of Power +1 now has 7 power-up slots.", msg)

	w := find(mine(t, s, "a"), plain)
	require.Len(t, w.PowerUps, 1)
	assert.Equal(t, "Super Damage", w.PowerUps[0].Name)
	// +20% from the level, times +50% from Super Damage (R11): message 3 does 180.
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 100)}, Cursor{}))
	st, _ := s.State("a", t0)
	assert.Equal(t, int64(180), st.Hits[0].Raid)
}

func TestSell(t *testing.T) {
	s := openTestStore(t)
	mythic := weapon(5, true, "damage", "lucky")
	mythic.Rarity = game.Mythic
	mythic.Weapon.Identified = true
	w := give(t, s, "a", mythic)
	pet := give(t, s, "a", game.PetOf(&game.PetDef{ID: "pet-x", Name: "X's Pet"}))
	key := give(t, s, "a", thing("redkey"))
	assert.Equal(t, int64(220), find(mine(t, s, "a"), w).Sell)
	assert.Zero(t, find(mine(t, s, "a"), pet).Sell)

	msg, err := s.Sell("a", key)
	require.NoError(t, err)
	assert.Equal(t, "Sold the Red Key for 20 slopcoin (20 in all).", msg)
	_, err = s.Sell("a", pet)
	refused(t, err, "Pets aren't for sale")
	_, err = s.Sell("b", w)
	assert.ErrorIs(t, err, ErrNotYours)

	_, err = s.Use("a", w, t0)
	require.NoError(t, err)
	assert.Zero(t, find(mine(t, s, "a"), w).Sell, "worn: not for sale")
	_, err = s.Sell("a", w)
	refused(t, err, "Take the")
	_, err = s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	msg, err = s.Sell("a", w)
	require.NoError(t, err)
	assert.Equal(t, "Sold the Minigun of Power +5 for 220 slopcoin (240 in all).", msg)
	me := mine(t, s, "a")
	assert.Equal(t, int64(240), me.Slopcoin)
	assert.Len(t, me.Items, 1, "only the pet is left")
}

func TestChests(t *testing.T) {
	s := openTestStore(t)
	chest := give(t, s, "a", thing("pupchest"))
	assert.Equal(t, "Needs a Orange Key", find(mine(t, s, "a"), chest).Why)
	_, err := s.Use("a", chest, t0)
	refused(t, err, "You need a Orange Key")

	key := give(t, s, "a", thing("orangekey"))
	_, err = s.Use("a", key, t0)
	refused(t, err, "chest")
	msg, err := s.Use("a", chest, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "The Power-up Chest held: ")
	me := mine(t, s, "a")
	require.Len(t, me.Items, 3, "three power-ups; the chest and key are gone")
	for _, it := range me.Items {
		assert.Equal(t, game.KindPowerUp, it.Kind)
		assert.Equal(t, "a Power-up Chest", it.Source)
	}
}

func TestArtefacts(t *testing.T) {
	s := openTestStore(t)
	dd := give(t, s, "a", thing("dd"))
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 750)}, Cursor{}))
	assert.InDelta(t, 100, mine(t, s, "a").Adrenaline, 1e-9, "chat doesn't fill it; the bar starts free")
	msg, err := s.Use("a", dd, t0)
	require.NoError(t, err)
	assert.Equal(t, "Double Damage! Your messages do 2× damage for the next 60 minutes.", msg)
	me := mine(t, s, "a")
	assert.Equal(t, 2, me.Boost)
	assert.Equal(t, int64(3600), me.BoostLeft)
	assert.InDelta(t, 50, me.Adrenaline, 1e-9, "Double Damage holds 50 while it runs")
	assert.InDelta(t, 100, mineAt(t, s, "a", t0.Add(61*time.Minute)).Adrenaline, 1e-9, "and lets go when it ends")

	h := hit(3, "a", 100)
	h.MsgID = 1003 // doesn't crit (checked)
	h.At = t0.Add(time.Minute)
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	st, _ := s.State("a", t0)
	require.False(t, st.Hits[0].Crit)
	assert.Equal(t, int64(200), st.Hits[0].Raid)
	assert.Equal(t, 2, st.Players[0].Boosted)

	h.MsgID, h.At = 1005, t0.Add(61*time.Minute)
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))
	st, _ = s.State("a", t0.Add(61*time.Minute))
	require.False(t, st.Hits[0].Crit)
	assert.Equal(t, int64(100), st.Hits[0].Raid, "worn off")
	assert.Equal(t, 1, st.Me.Boost)
}

func TestPoisonTicks(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "poison5", "poison", "poison", "poison", "poison", "poison"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	// 100% poison: 100 more damage over 4 ticks.
	require.NoError(t, s.Apply([]Hit{hit(3, "a", 100)}, Cursor{}))
	n, err := s.ApplyPoison(t0)
	require.NoError(t, err)
	assert.Zero(t, n, "nothing due yet")
	n, err = s.ApplyPoison(t0.Add(61 * time.Second))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	n, err = s.ApplyPoison(t0.Add(5 * time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	st, _ := s.State("a", t0)
	var poison int64
	for _, h := range st.Hits {
		if h.Kind == "poison" {
			poison += h.Raid
		}
	}
	assert.Equal(t, int64(100), poison)
	assert.Equal(t, int64(200), st.Raid.Dmg)
}

func TestLuckyFinds(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "superlucky", "lucky", "lucky", "lucky"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []Hit
	for i := 1; i <= 400; i++ {
		hits = append(hits, hit(uint64(100+i), "a", 5))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	its, err := items(s.db, "a", `AND source = 'a lucky find'`)
	require.NoError(t, err)
	// 6% a message: about 24 of 400.
	assert.InDelta(t, 24, len(its), 14)
}

func TestVorpal(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "vorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []Hit
	for i := 1; i <= 2000; i++ {
		hits = append(hits, hit(uint64(i), "a", 1))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	st, _ := s.State("a", t0)
	// 2,000 one-character messages could never kill Boss 1 (300 HP) without
	// Vorpal; at 1 in 200 it kills about 10 bosses.
	assert.Greater(t, st.Me.Boss.Idx, 2)
}

// TestGunRenames checks migration 11 swaps the guns all at once, so a gun
// renamed to another's old name isn't renamed twice.
func TestGunRenames(t *testing.T) {
	s := openTestStore(t)
	var exprs []string
	for _, r := range game.GunRenames {
		exprs = append(exprs, r[0])
	}
	for _, old := range exprs {
		var got string
		require.NoError(t, s.db.QueryRow(`SELECT `+gunRenamed("?"), "Lucky "+old+" of Power +3").Scan(&got))
		for _, r := range game.GunRenames {
			if r[0] == old {
				assert.Equal(t, "Lucky "+r[1]+" of Power +3", got)
			}
		}
	}
	for _, g := range game.Guns {
		assert.FileExists(t, filepath.Join("web/sprites/guns", strings.ToLower(strings.ReplaceAll(g, " ", "-"))+".png"))
	}
}

// TestVorpalDry checks the dry streak: up one a message, back to 0 on a
// Vorpal, and shown on the worn weapon (and only a weapon with Vorpal).
func TestVorpalDry(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "vorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var want int64
	procs := 0
	for i := 1; i <= 600; i++ {
		require.NoError(t, s.Apply([]Hit{hit(uint64(i), "a", 1)}, Cursor{}))
		var vorpal bool
		require.NoError(t, s.db.QueryRow(`SELECT vorpal FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&vorpal))
		if vorpal {
			want, procs = 0, procs+1
		} else {
			want++
		}
	}
	require.Positive(t, procs)
	st, err := s.State("a", t0)
	require.NoError(t, err)
	var worn *ItemView
	for i, it := range st.Me.Items {
		if it.Equipped && it.Kind == game.KindWeapon {
			worn = &st.Me.Items[i]
		}
	}
	require.NotNil(t, worn)
	require.NotNil(t, worn.VorpalDry)
	assert.Equal(t, want, *worn.VorpalDry)
	assert.InDelta(t, 0.005, worn.VorpalChance, 1e-9)
	require.NotNil(t, st.Players[0].Weapon.VorpalDry)
	assert.Equal(t, want, *st.Players[0].Weapon.VorpalDry)

	// A weapon without Vorpal shows no streak.
	plain := give(t, s, "b", weapon(0, true, "damage"))
	_, err = s.Use("b", plain, t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]Hit{hit(9999, "b", 5)}, Cursor{}))
	st, err = s.State("b", t0)
	require.NoError(t, err)
	for _, it := range st.Me.Items {
		assert.Nil(t, it.VorpalDry)
	}
}

func TestVariantsSpawnAndAreAnnounced(t *testing.T) {
	s := openTestStore(t)
	var hits []Hit
	for i := 1; i <= 300; i++ {
		h := hit(uint64(i), fmt.Sprint("p", i%3), 2000)
		h.At = t0.Add(time.Duration(i) * 4 * time.Hour) // time to heal between
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, Cursor{}))

	var raidVariants, ladderVariants int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM raids WHERE variant != ''`).Scan(&raidVariants))
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM kills WHERE kind = 'ladder' AND boss LIKE '%-%'`).Scan(&ladderVariants))
	assert.Positive(t, raidVariants)
	assert.Positive(t, ladderVariants)

	all, err := s.kills(`WHERE k.announce = 1 ORDER BY k.id`)
	require.NoError(t, err)
	for _, k := range all {
		if k.Kind != "ladder" {
			continue
		}
		var notable bool
		for _, d := range k.Drops {
			notable = notable || d.Notable
		}
		assert.Fail(t, "ladder kills aren't announced", "%s (notable drop: %v)", k.Boss, notable)
	}

	// The raid boss in the state carries its variant and name.
	st, err := s.State("", t0)
	require.NoError(t, err)
	var v string
	var power float64
	require.NoError(t, s.db.QueryRow(`SELECT variant, power FROM raids WHERE ended IS NULL`).Scan(&v, &power))
	assert.Equal(t, game.Variant(v), st.Raid.Variant)
	assert.Equal(t, game.Raid(st.Raid.Idx).With(game.Variant(v)).Scaled(power).HP, st.Raid.HP)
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

	srv := NewServer(&Server{Store: openTestStore(t), BossDir: dir})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/bosses/bush.png", nil))
	assert.Equal(t, 200, rec.Code)
}

func TestPetItemsShowTheirSprite(t *testing.T) {
	defer func() { PetSprite = func(string) string { return "" } }()
	PetSprite = func(id string) string { return "/bosses/" + id + ".png" }
	s := openTestStore(t)
	give(t, s, "a", game.PetOf(&game.PetDef{ID: "pet-bush", Name: "Bush's WMD"}))
	me := mine(t, s, "a")
	require.Len(t, me.Items, 1)
	assert.Equal(t, "Bush's WMD", me.Items[0].Name)
	assert.Equal(t, "/bosses/pet-bush.png", me.Items[0].Sprite)
	assert.Equal(t, "Wear", me.Items[0].Action)
}

func TestSeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	rec := func(id int, author string, at time.Time, chars int) string {
		return line(id, author, prose(chars), func(r map[string]any) { r["timestamp"] = at })
	}
	var lines []string
	lines = append(lines, rec(1, "old", now.Add(-10*24*time.Hour), 300)) // too old
	for i := 0; i < 60; i++ {
		lines = append(lines, rec(100+i, fmt.Sprint("p", i%3), now.Add(-time.Duration(i)*time.Hour), 300))
	}
	appendLog(t, path, lines...)

	s := openTestStore(t)
	n, err := Seed(s, in, now, 7*24*time.Hour, false)
	require.NoError(t, err)
	assert.Equal(t, 60, n)

	st, err := s.State("", now)
	require.NoError(t, err)
	require.Len(t, st.Players, 3, "the too-old message's author never played")
	for _, p := range st.Players {
		assert.Equal(t, int64(20*Softened(300)), p.Dealt, "their characters count as damage (long ones softened)")
		assert.Nil(t, p.Weapon, "no kills, no loot")
		assert.Equal(t, "Boss 1", p.Boss)
	}
	assert.Equal(t, 0, st.Raid.Idx, "the first raid boss")
	assert.Zero(t, st.Raid.Dmg, "untouched")
	assert.Empty(t, st.Kills)
	assert.Empty(t, st.Hits)

	// The cursor is at the end: the same messages never count twice.
	hits, _, err := in.Read(mustCursor(t, s), false)
	require.NoError(t, err)
	assert.Empty(t, hits)

	_, err = Seed(s, in, now, 7*24*time.Hour, false)
	assert.ErrorIs(t, err, errAlreadyStarted)
}

func mustCursor(t *testing.T, s *Store) Cursor {
	c, ok, err := s.Cursor()
	require.NoError(t, err)
	require.True(t, ok)
	return c
}

func TestRaidKillRemembersTheNextBoss(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 3000), hit(2, "b", 3000)}, Cursor{}))
	ann, err := s.Announcements(0)
	require.NoError(t, err)
	var raid *KillView
	for i := range ann {
		if ann[i].Kind == "raid" {
			raid = &ann[i]
		}
	}
	require.NotNil(t, raid)
	require.NotNil(t, raid.Next)
	now, err := s.RaidNow()
	require.NoError(t, err)
	assert.Equal(t, now.Name, raid.Next.Name)
	assert.Equal(t, now.HP, raid.Next.HP)

	in := &Internal{Store: s, Mu: &sync.Mutex{}}
	rec := httptest.NewRecorder()
	in.ServeHTTP(rec, httptest.NewRequest("GET", "/raid", nil))
	require.Equal(t, 200, rec.Code)
	assert.Contains(t, rec.Body.String(), `"name":"`+now.Name+`"`)
	assert.Contains(t, rec.Body.String(), `"channel":"`)
	assert.NotEmpty(t, rec.Header().Get("X-Slop-DB"))
}

func TestJoinedOnlyAfterLogin(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 10), hit(2, "b", 10)}, Cursor{}))
	srv := NewServer(&Server{Store: s, LinkKey: []byte("k"), Now: func() time.Time { return t0 }})
	tok := SignLink([]byte("k"), LinkClaims{User: "a", Name: "Name a", Expires: t0.Add(time.Minute).Unix()})
	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/login?t="+tok, nil))
	st, err := s.State("", t0)
	require.NoError(t, err)
	joined := map[string]bool{}
	for _, p := range st.Players {
		joined[p.ID] = p.Joined
	}
	assert.Equal(t, map[string]bool{"a": true, "b": false}, joined)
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

func TestUniqueEffects(t *testing.T) {
	s := openTestStore(t)
	w := weapon(5, true)
	w.Rarity = game.Ultimate
	w.Weapon.Uniques = []string{"doubletap", "thunder"}
	id := give(t, s, "a", w)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	var hits []Hit
	for i := 1; i <= keepHits; i++ { // the hits table keeps the newest keepHits
		hits = append(hits, hit(uint64(i), "a", 1))
	}
	require.NoError(t, s.Apply(hits, Cursor{}))
	var doubles, thunders int
	rows, err := s.db.Query(`SELECT special FROM hits`)
	require.NoError(t, err)
	for rows.Next() {
		var sp string
		require.NoError(t, rows.Scan(&sp))
		doubles += strings.Count(sp, "double")
		thunders += strings.Count(sp, "thunder")
	}
	rows.Close()
	assert.InDelta(t, 20, doubles, 11, "10% double taps")
	assert.InDelta(t, 10, thunders, 8, "5% thunderclaps")
	st, err := s.State("a", t0)
	require.NoError(t, err)
	var shown bool
	for _, h := range st.Hits {
		shown = shown || len(h.Special) > 0
	}
	assert.True(t, shown, "the page sees them")
}

func TestMidasAndPlunder(t *testing.T) {
	run := func(uniques ...string) (*Store, int64, []KillView) {
		s := openTestStore(t)
		w := weapon(5, true)
		w.Weapon.Uniques = uniques
		id := give(t, s, "a", w)
		_, err := s.Use("a", id, t0)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]Hit{hit(1, "a", 290), hit(3, "a", 290)}, Cursor{}))
		ks, err := s.kills(`WHERE k.kind = 'ladder'`)
		require.NoError(t, err)
		require.NotEmpty(t, ks)
		return s, mine(t, s, "a").Slopcoin, ks
	}
	_, coins, _ := run()
	assert.Zero(t, coins)

	_, coins, ks := run("midas")
	var want int64
	for _, k := range ks {
		want += int64(10 * (k.BossIdx + 1))
	}
	assert.Equal(t, want, coins, "Midas: 10 x each boss's number")

	_, _, ks = run("plunder")
	for _, k := range ks {
		assert.GreaterOrEqual(t, len(k.Drops), 2, "Plunder: the weapon and an extra, at least (%s)", k.Boss)
	}
}

func TestMigrationFromTheFirstSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	// The first schema had no poison table.
	a, b := strings.Index(schema, "CREATE TABLE IF NOT EXISTS poison"), strings.Index(schema, "CREATE TABLE IF NOT EXISTS sessions")
	old := schema[:a] + schema[b:]
	_, err = db.Exec(old)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO users (id, name, ladder, messages) VALUES ('dk', 'dk', 2, 11);
		INSERT INTO raid_dmg (raid, user, dmg) VALUES (0, 'dk', 400);
		INSERT INTO items (user, slot, rarity, name, affixes, source, at) VALUES ('dk', 'armour', 1, 'Common armour', '[]', 'Boss 1', 1)`)
	require.NoError(t, err)
	db.Close()

	s, err := OpenStore(path)
	require.NoError(t, err)
	defer s.Close()
	me := mine(t, s, "dk")
	require.Len(t, me.Items, 1, "old armour is gone; only the Welcome Pack (migration 16)")
	assert.Equal(t, "welcome", me.Items[0].Thing)
	assert.Equal(t, 2, me.Boss.Idx)
	assert.Equal(t, int64(400), me.Dealt)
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

	id := give(t, s, "a", weapon(2, false))
	post := func(path, body, origin string, withCookie bool) (int, string) {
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
		return rec.Code, rec.Body.String()
	}
	use := fmt.Sprintf(`{"id":%d}`, id)
	code, _ := post("/api/use", use, "https://evil.example", true)
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = post("/api/use", use, "https://slop.example", false)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = post("/api/use", `{"id":9999}`, "https://slop.example", true)
	assert.Equal(t, http.StatusNotFound, code)
	code, body := post("/api/use", use, "https://slop.example", true)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"message":"The Heroic Minigun is a Minigun +2."`)
	assert.True(t, get().Me.Items[0].Equipped)
	code, body = post("/api/unequip", `{"slot":"weapon"}`, "https://slop.example", true)
	assert.Equal(t, http.StatusOK, code)
	assert.False(t, get().Me.Items[0].Equipped)
	code, body = post("/api/unequip", `{"slot":"weapon"}`, "https://slop.example", true)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "You aren't wearing anything there.")

	code, _ = post("/api/logout", ``, "https://slop.example", true)
	assert.Equal(t, http.StatusNoContent, code)
	assert.Nil(t, get().Me)
}
func TestStaticPage(t *testing.T) {
	srv := NewServer(&Server{Store: openTestStore(t)})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 200, rec.Code)
	assert.Contains(t, rec.Body.String(), "Slopmaster")
}

func TestEffectLibrariesAreServed(t *testing.T) {
	// embed skips files starting with "_" unless told not to; effects import
	// their category's _lib.js.
	srv := NewServer(&Server{Store: openTestStore(t)})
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
	assert.Equal(t, http.StatusNoContent, post(`{"user":"a","name":"A","chars":6000}`))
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

func TestLadderKillsAreNeverAnnounced(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Ann"))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	p := player{id: "a", name: "Ann", ladder: 5}
	for seed := uint64(1); seed <= 3000; seed++ {
		require.NoError(t, killLadder(tx, p, game.Ladder(5, game.WallStart), rand.New(rand.NewPCG(seed, 1)), t0))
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
	notable := 0
	for _, k := range all {
		for _, d := range k.Drops {
			if d.Notable {
				notable++
			}
			assert.NotEmpty(t, d.RarityName)
			assert.Regexp(t, `^#[0-9a-f]{6}$`, d.Color)
		}
		assert.False(t, announced[k.ID], "kill %d: %+v", k.ID, k.Drops)
	}
	assert.Positive(t, notable, "even with Mythic+ drops among them")
	assert.Empty(t, ann)
}

func TestRaidScalesWithLevels(t *testing.T) {
	s := openTestStore(t)
	// a kills raid boss 1 alone inside an hour, so raid boss 2 spawns
	// game.RaidSizeMax times its size, and a gets the top-hitter XP.
	_, err := s.db.Exec(`INSERT INTO users (id, name, xp) VALUES ('a', 'a', ?)`, game.LevelXP(11))
	require.NoError(t, err)
	w := weapon(0, false)
	w.Weapon.Tier = 20
	_, err = s.Use("a", give(t, s, "a", w), t0)
	require.NoError(t, err)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 2000)}, Cursor{}))
	idx, _, b, err := currentRaid(s.db)
	require.NoError(t, err)
	require.Equal(t, 1, idx)
	var v game.Variant
	require.NoError(t, s.db.QueryRow(`SELECT variant FROM raids WHERE idx = 1`).Scan(&v))
	want := game.Raid(1).With(v).Scaled(game.RaidSizeMax).HP
	assert.Equal(t, want, b.HP)

	// The kill post shows the scaled boss too.
	ann, err := s.Announcements(0)
	require.NoError(t, err)
	for _, k := range ann {
		if k.Kind == "raid" {
			require.NotNil(t, k.Next)
			assert.Equal(t, want, k.Next.HP)
		}
	}
	var xp int64
	require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = 'a'`).Scan(&xp))
	assert.Equal(t, game.LevelXP(11)+game.KillXP(0, 11, 11, true), xp)
}

// TestRaidKillXP: everyone who hit the raid boss gets the same XP, the top
// three by damage a bonus; damage itself gives none.
func TestRaidKillXP(t *testing.T) {
	s := openTestStore(t)
	oldRaid(t, s) // a real fight: full XP (a kill inside ten minutes pays a quarter, T8)
	hp := game.Raid(0).HP
	hits := []Hit{hit(1, "a", 10), hit(2, "b", 20), hit(3, "c", 30), hit(4, "d", 40)}
	require.NoError(t, s.Apply(hits, Cursor{}))
	xp := func(u string) int64 {
		var n int64
		require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = ?`, u).Scan(&n))
		return n
	}
	assert.Zero(t, xp("a"), "no kill yet, no XP")
	require.NoError(t, s.Apply([]Hit{hit(5, "e", int(hp))}, Cursor{}))
	top := int64(game.RaidKillXP + game.TopBonusXP)
	assert.Equal(t, top, xp("e"))
	assert.Equal(t, top, xp("d"))
	assert.Equal(t, top, xp("c"))
	assert.Equal(t, int64(game.RaidKillXP), xp("b"))
	assert.Equal(t, int64(game.RaidKillXP), xp("a"))
}

func ladderOf(t *testing.T, s *Store, user string) int {
	t.Helper()
	var n int
	require.NoError(t, s.db.QueryRow(`SELECT ladder FROM users WHERE id = ?`, user).Scan(&n))
	return n + 1
}

func voiceLine(id int, user string, secs int) string {
	return line(id, user, "", func(r map[string]any) {
		r["type"] = messageTypeVoice
		r["channel_id"] = "voice1"
		r["voice_seconds"] = secs
	})
}

func TestIngestVoiceTicks(t *testing.T) {
	assert.Equal(t, 8, VoiceChars(60), "500 an hour")
	assert.Equal(t, VoiceChars(VoiceMaxSeconds), VoiceChars(3600))

	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel}
	appendLog(t, path,
		line(100, "a", "hello", nil),
		voiceLine(150, "b", 60), // written before message 120 arrived
		line(120, "a", "late but earlier", nil),
		voiceLine(151, "a", 0),  // nothing to count
		voiceLine(152, "c", 60), // a voice channel, though the game's chat is c1
	)
	hits, cur, err := in.Read(Cursor{}, false)
	require.NoError(t, err)
	var got []string
	for _, h := range hits {
		got = append(got, fmt.Sprintf("%d %s %d %v", h.MsgID, h.UserID, h.Chars, h.Voice))
	}
	assert.Equal(t, []string{"100 a 5 false", "150 b 8 true", "120 a 16 false", "152 c 8 true"}, got)
	assert.Equal(t, uint64(120), cur.LastID)
	assert.Equal(t, uint64(152), cur.LastVoice)

	// A replaced log doesn't count ticks twice either.
	require.NoError(t, os.WriteFile(path, []byte(voiceLine(152, "c", 60)+voiceLine(153, "c", 60)), 0600))
	hits, _, err = in.Read(Cursor{Offset: 1 << 30, LastID: cur.LastID, LastVoice: cur.LastVoice}, false)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, uint64(153), hits[0].MsgID)
}

func TestVoiceIsPlainDamage(t *testing.T) {
	s := openTestStore(t)
	// A level 9 player with a +1 weapon with every effect a message could roll.
	_, err := s.db.Exec(`INSERT INTO users (id, name, xp) VALUES ('a', 'a', ?)`, game.LevelXP(9))
	require.NoError(t, err)
	w := game.Item{Kind: game.KindWeapon, Rarity: game.Ultimate, Weapon: &game.Weapon{Gun: "Railgun", Level: 1,
		Power: true, Slots: 6, PowerUps: []string{"vorpal", "poison5", "superlucky"},
		Uniques: []string{"doubletap", "thunder", "executioner"}}}
	id := give(t, s, "a", w)
	_, err = s.Use("a", id, t0)
	require.NoError(t, err)

	var hits []Hit
	for i := range 5 { // five minutes: not enough for the raid boss to hit back
		h := hit(uint64(1000+i), "a", VoiceChars(60))
		h.Voice = true
		h.At = t0.Add(time.Duration(i) * time.Minute)
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, Cursor{}))

	st, err := s.State("a", t0.Add(5*time.Minute))
	require.NoError(t, err)
	per := int64(math.Round(float64(VoiceChars(60)) * 1.2 * game.LevelMult(9)))
	assert.Equal(t, 5*per, st.Raid.Dmg, "no crits, procs or poison")
	assert.Equal(t, 5*per, st.Me.Dealt)
	assert.Zero(t, st.Me.Messages, "voice isn't messages")
	assert.InDelta(t, 100, st.Me.Adrenaline, 1e-9, "the bar, all free")
	for _, it := range st.Me.Items {
		assert.NotEqual(t, "a lucky find", it.Source)
	}
	var poison int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM poison`).Scan(&poison))
	assert.Zero(t, poison)
	assert.Equal(t, "voice", st.Hits[0].Kind)
}

func TestLuckyFindsOnYouPanel(t *testing.T) {
	s := openTestStore(t)
	w := weapon(10, true, "lucky", "lucky", "lucky", "superlucky")
	w.Weapon.Attr = game.AttrLucky // +5% a message, +6% from power-ups: about 1 in 9
	id := give(t, s, "a", w)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)

	var hits []Hit
	for i := range 100 {
		h := hit(uint64(2000+i), "a", 5)
		h.At = t0.Add(time.Duration(i) * time.Second)
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, Cursor{}))

	var lucky int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE user = 'a' AND source = 'a lucky find'`).Scan(&lucky))
	require.Positive(t, lucky, "some messages found something")
	st, err := s.State("a", t0.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Len(t, st.Me.Finds, min(lucky, 20), "every find shows (up to 20)")
	assert.NotEmpty(t, st.Me.Finds[0].Name)
	assert.GreaterOrEqual(t, st.Me.Finds[0].At, st.Me.Finds[len(st.Me.Finds)-1].At, "newest first")

	// Half an hour on, they've dropped off the panel (but stay in the bag).
	st, err = s.State("a", t0.Add(32*time.Minute))
	require.NoError(t, err)
	assert.Empty(t, st.Me.Finds)
}

func TestUpgradeKitStopsAtMaxSlots(t *testing.T) {
	s := openTestStore(t)
	w := weapon(10, true)
	w.Weapon.Slots = game.MaxSlots - 1
	w.Weapon.Identified = true
	id := give(t, s, "a", w)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)

	kit1 := give(t, s, "a", thing("upgrade"))
	kit2 := give(t, s, "a", thing("upgrade"))
	msg, err := s.Use("a", kit1, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, fmt.Sprintf("now has %d power-up slots", game.MaxSlots))

	assert.Equal(t, fmt.Sprintf("Your weapon has the most slots (%d)", game.MaxSlots), find(mine(t, s, "a"), kit2).Why)
	_, err = s.Use("a", kit2, t0)
	refused(t, err, "the most slots")
	assert.Contains(t, game.Things["upgrade"].Desc, fmt.Sprintf("up to %d", game.MaxSlots))
}

// TestCatchUpLadders: damage already past a boss's HP (after a rebalance
// lowered it) kills it straight away, carrying the rest up the ladder.
func TestCatchUpLadders(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]Hit{hit(1, "a", 20), hit(2, "b", 20)}, Cursor{}))
	_, err := s.db.Exec(`UPDATE users SET ladder = 0, ladder_variant = '', ladder_dmg = ? WHERE id = 'a'`,
		game.Ladder(0, game.WallStart).HP+game.Ladder(1, game.WallStart).HP+game.Ladder(2, game.WallStart).HP+10)
	require.NoError(t, err)
	n, err := s.CatchUpLadders(t0)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "only a was past their boss")
	var ladder int
	var dmg int64
	require.NoError(t, s.db.QueryRow(`SELECT ladder, ladder_dmg FROM users WHERE id = 'a'`).Scan(&ladder, &dmg))
	assert.GreaterOrEqual(t, ladder, 1, "at least boss 1 died")
	assert.Less(t, dmg, game.Ladder(ladder, game.WallStart).HP*3, "the rest carried on")
	var kills int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM kills WHERE kind = 'ladder' AND user = 'a'`).Scan(&kills))
	assert.Equal(t, ladder, kills)
	n, err = s.CatchUpLadders(t0)
	require.NoError(t, err)
	assert.Zero(t, n, "nothing left to catch up")
}

// TestEnergyFindsArtefacts: Energy is Lucky for artefacts. Five Energy
// power-ups and an Energy weapon at +10 are 10% a message.
func TestEnergyFindsArtefacts(t *testing.T) {
	s := openTestStore(t)
	w := weapon(10, true, "energy", "energy", "energy", "energy", "energy")
	w.Weapon.Attr = game.AttrEnergy
	id := give(t, s, "a", w)
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)

	var hits []Hit
	for i := range 1000 {
		h := hit(uint64(5000+i), "a", 5)
		h.At = t0.Add(time.Duration(i) * time.Second)
		hits = append(hits, h)
	}
	require.NoError(t, s.Apply(hits, Cursor{}))

	var n, other int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE user = 'a' AND source = 'a surge of energy' AND kind = 'artefact'`).Scan(&n))
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE user = 'a' AND source = 'a surge of energy' AND kind != 'artefact'`).Scan(&other))
	assert.InDelta(t, 100, n, 35, "about 1 message in 10")
	assert.Zero(t, other, "only artefacts")
	assert.InDelta(t, 10, game.LoadoutOf(w.Weapon).ArtefactPct, 1e-9)
}

// TestCodeBlocks: a table in ``` (Evelyn's stock prices) counts by its
// visible text, and its rows aren't a wall of text; the length limit stays.
func TestCodeBlocks(t *testing.T) {
	ticker := "```ansi\nTSLA   365.14  \x1b[2;32m+15.97\x1b[0m\nDIS    132.82  \x1b[2;32m+1.12\x1b[0m\nSPCX   147.46  \x1b[2;32m+2.70\x1b[0m\nANT    123.21  \x1b[2;32m+1.57\x1b[0m\nGME    26.56   \x1b[2;31m-0.20\x1b[0m\n```"
	assert.LessOrEqual(t, Lines(ticker), MaxLines, "rows in a code block aren't lines")
	h, ok := (&Ingester{GuildID: guild}).parse([]byte(line(1, "a", ticker, nil)))
	require.True(t, ok, "the ticker counts")
	assert.Equal(t, CountChars(ticker), h.Chars)
	assert.Equal(t, CountChars("TSLA 365.14 +15.97 DIS 132.82 +1.12 SPCX 147.46 +2.70 ANT 123.21 +1.57 GME 26.56 -0.20"), CountChars(ticker))
	assert.Equal(t, 5, Lines("a\nb\nc\nd\ne"), "plain lines still count")
	assert.Equal(t, 3, Lines("look:\n```\nx\ny\nz\n```\nthat's it"))
}

// TestMegaVorpal: each proc kills six ladder bosses (two past the wall) and
// takes half the raid boss (18 Dec 2026, the user).
func TestMegaVorpal(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "megavorpal"))
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	// The Shield keeps the raid boss's attacks off.
	require.NoError(t, startEffect(s.db, "a", game.EffectShield, t0))
	procs, raidHP := 0, int64(0)
	for i := 1; i <= 1500 && procs < 3; i++ {
		raidIdx, _, before, err := currentRaid(s.db)
		require.NoError(t, err)
		var ladderBefore int
		require.NoError(t, s.db.QueryRow(`SELECT ladder FROM users WHERE id = 'a'`).Scan(&ladderBefore))
		require.NoError(t, s.Apply([]Hit{hit(uint64(i), "a", 1)}, Cursor{}))
		var sp string
		var rd int64
		require.NoError(t, s.db.QueryRow(`SELECT special, raid FROM hits WHERE user = 'a' AND kind = 'hit' ORDER BY id DESC LIMIT 1`).Scan(&sp, &rd))
		if !strings.Contains(sp, "megavorpal") {
			continue
		}
		procs++
		raidHP = before.HP
		var ladder int
		require.NoError(t, s.db.QueryRow(`SELECT ladder FROM users WHERE id = 'a'`).Scan(&ladder))
		_ = raidIdx
		assert.GreaterOrEqual(t, ladder, ladderBefore+2, "at least two bosses down")
		assert.LessOrEqual(t, ladder, ladderBefore+6, "at most six")
		assert.GreaterOrEqual(t, rd, raidHP/2, "half the raid boss")
	}
	assert.Positive(t, procs, "1 in 300 over 1,500 messages")
}

// TestBossTraits: a boss weak to poison takes double poison, one resisting
// it half; new bosses roll their own traits.
func TestBossTraits(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "a", weapon(0, true, "poisonp")) // 100% of each hit as poison
	_, err := s.Use("a", id, t0)
	require.NoError(t, err)
	poisonFor := func(traits game.Traits, msg uint64) int64 {
		_, err := s.db.Exec(`UPDATE raids SET traits = ? WHERE ended IS NULL`, traits.Encode())
		require.NoError(t, err)
		_, err = s.db.Exec(`UPDATE users SET ladder_traits = ? WHERE id = 'a'`, game.Traits{}.Encode())
		require.NoError(t, err)
		_, err = s.db.Exec(`DELETE FROM poison`)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]Hit{hit(msg, "a", 30)}, Cursor{}))
		var p int64
		require.NoError(t, s.db.QueryRow(`SELECT COALESCE(SUM(raid), 0) FROM poison`).Scan(&p))
		return p
	}
	plain := poisonFor(game.Traits{}, 3)
	require.Positive(t, plain)
	assert.InDelta(t, plain*2, poisonFor(game.Traits{Weak: []game.Trait{game.TraitPoison}}, 4), 2)
	assert.InDelta(t, plain/2, poisonFor(game.Traits{Resist: []game.Trait{game.TraitPoison}}, 5), 2)

	st, err := s.State("a", t0)
	require.NoError(t, err)
	assert.Equal(t, "Resists poison", st.Raid.ResistText)

	// New ladder bosses roll their own.
	rollTraits = func(r game.RNG) game.Traits { return game.RollTraits(r) }
	defer func() { rollTraits = func(game.RNG) game.Traits { return game.Traits{} } }()
	require.NoError(t, s.Apply([]Hit{hit(6, "a", 300)}, Cursor{}))
	var traits string
	require.NoError(t, s.db.QueryRow(`SELECT ladder_traits FROM users WHERE id = 'a'`).Scan(&traits))
	assert.Contains(t, traits, "|", "rolled")
}

// prose is n characters of ordinary-looking text with no short piece repeated
// in a row, so the spam rule leaves its count alone.
func prose(n int) string {
	const s = "the quick brown fox jumps over the lazy dog and keeps running far "
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(s)
	}
	return b.String()[:n]
}
