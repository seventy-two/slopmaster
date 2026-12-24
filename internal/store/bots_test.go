package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBotsThatPlay: only listed bots count, and never Evelyn's own posts.
func TestBotsThatPlay(t *testing.T) {
	noShadows(t)
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &ingest.Ingester{Path: path, GuildID: guild, ChannelID: channel, Bots: map[string]bool{"evelyn": true}}
	appendLog(t, path, line(1, "a", "before", nil))
	_, cur, err := in.Read(ingest.Cursor{}, true)
	require.NoError(t, err)
	isBot := func(r map[string]any) { r["bot"] = true }
	appendLog(t, path,
		line(2, "evelyn", "$599 in the US", isBot),
		// A slash command's card reply counts by its embed text; a long one doesn't.
		line(5, "evelyn", "", func(r map[string]any) { r["bot"] = true; r["type"] = 20; r["embed_text"] = "Weather\nRain, 9°" }),
		line(6, "evelyn", "", func(r map[string]any) {
			r["bot"] = true
			r["type"] = 20
			r["embed_text"] = prose(480)
		}),
		line(3, "evelyn", "🏷️ dk listed their gun", func(r map[string]any) { r["bot"] = true; r["slop"] = true }),
		line(4, "f1bot", "lights out", isBot),
	)
	hits, _, err := in.Read(cur, false)
	require.NoError(t, err)
	require.Len(t, hits, 2)
	assert.Equal(t, "evelyn", hits[0].UserID)
	assert.True(t, hits[0].Bot)
	assert.Equal(t, uint64(5), hits[1].MsgID)
	assert.Equal(t, ingest.CountChars("Weather Rain, 9°"), hits[1].Chars)
	hits = hits[:1]

	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	st, err := s.State("", t0)
	require.NoError(t, err)
	require.Len(t, st.Players, 1)
	assert.True(t, st.Players[0].Bot)

	// A Welcome Pack on its first message, and only then.
	again := hits[0]
	again.MsgID = 99
	require.NoError(t, s.Apply([]ingest.Hit{again}, ingest.Cursor{}))
	var packs int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM items WHERE user = 'evelyn' AND data LIKE '%"welcome"%'`).Scan(&packs))
	assert.Equal(t, 1, packs)
}

// TestBotsNeverTakeATopThreeBonus: a bot that out-hits people gets the plain
// kill XP, and the top three people still get the bonus.
func TestBotsNeverTakeATopThreeBonus(t *testing.T) {
	noShadows(t)
	s := openTestStore(t)
	oldRaid(t, s) // a real fight: full XP (a kill inside ten minutes pays a quarter, T8)
	hp := game.Raid(0).HP
	bot := hit(1, "bot", 50)
	bot.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{bot, hit(2, "a", 10), hit(3, "b", 20), hit(4, "c", 30)}, ingest.Cursor{}))
	big := hit(5, "bot", int(hp))
	big.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{big}, ingest.Cursor{}))
	xp := func(u string) int64 {
		var n int64
		require.NoError(t, s.db.QueryRow(`SELECT xp FROM users WHERE id = ?`, u).Scan(&n))
		return n
	}
	assert.Equal(t, int64(game.RaidKillXP), xp("bot"))
	for _, u := range []string{"a", "b", "c"} {
		assert.Equal(t, int64(game.RaidKillXP+game.TopBonusXP), xp(u), u)
	}
}

// TestBotAutopilot: a bot's bag sorts itself out.
func TestBotAutopilot(t *testing.T) {
	s := openTestStore(t)
	h := hit(1, "bot", 50)
	h.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{h}, ingest.Cursor{}))

	plain := weapon(1, true)
	plain.Weapon.Identified = true
	give(t, s, "bot", plain)
	mythic := wop()
	mythic.Rarity = game.Mythic
	mythic.Weapon.Identified = false
	mythicID := give(t, s, "bot", mythic)
	spare := wop()
	spare.Rarity = game.Ancient
	spare.Weapon.Level = 0
	spare.Weapon.Identified = true
	spareID := give(t, s, "bot", spare)
	junk := weapon(0, false)
	junk.Rarity = game.Junk
	junkID := give(t, s, "bot", junk)
	for _, th := range []string{"damage", "damage", "poison", "pupchest", "orangekey"} {
		give(t, s, "bot", thing(th))
	}
	ddID := give(t, s, "bot", thing("dd"))
	_, err := s.db.Exec(`UPDATE users SET adrenaline = 60 WHERE id = 'bot'`)
	require.NoError(t, err)

	n, err := s.RunBots(t0)
	require.NoError(t, err)
	assert.Positive(t, n)

	me := mine(t, s, "bot")
	var worn *ItemView
	ids := map[int64]bool{}
	for i, it := range me.Items {
		ids[it.ID] = true
		if it.Equipped && it.Kind == game.KindWeapon {
			worn = &me.Items[i]
		}
	}
	require.NotNil(t, worn)
	assert.Equal(t, mythicID, worn.ID, "tried on the Mythic (it can't be cursed) and kept it, the best")
	assert.GreaterOrEqual(t, len(worn.PowerUps), 3, "power-ups slotted")
	assert.False(t, ids[junkID], "unidentified Junk sold: no Repair Kit to risk it")
	assert.False(t, ids[ddID], "Double Damage used")
	assert.Equal(t, 2, me.Boost)
	for _, it := range me.Items {
		assert.NotEqual(t, game.KindChest, it.Kind, "chest opened")
	}
	// The spare Ancient went into the pot.
	assert.False(t, ids[spareID])
	var listed int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM listings WHERE seller = 'bot'`).Scan(&listed))
	assert.Zero(t, listed)

	// So does a spare Legendary: weapons don't go on the Exchange.
	other := wop()
	other.Rarity = game.Legendary
	other.Weapon.Level = 0
	other.Weapon.Identified = true
	otherID := give(t, s, "bot", other)
	// Of three Mega Crits one is slotted and one kept for the next gun (one
	// per weapon). The third is rare, so it goes on the Exchange at five times
	// the game's price; a third Super Damage isn't, so it's sold.
	for range 3 {
		give(t, s, "bot", thing("megacrit"))
		give(t, s, "bot", thing("damage5"))
	}
	for i := range 10 {
		_, err = s.RunBots(t0.Add(time.Duration(i+1) * time.Second))
		require.NoError(t, err)
	}
	assert.False(t, bagHas(t, s, "bot", other.Name()))
	_ = otherID
	var price int64
	var data string
	require.NoError(t, s.db.QueryRow(`SELECT min_price, data FROM listings WHERE seller = 'bot'`).Scan(&price, &data))
	assert.Contains(t, data, `"megacrit"`)
	assert.Equal(t, 5*game.SellValue(thing("megacrit")), price)
	left := map[string]int{}
	for _, it := range mine(t, s, "bot").Items {
		left[it.Thing]++
	}
	assert.Equal(t, 1, left["damage5"], "one for the next gun, the other sold")
	assert.Equal(t, 1, left["megacrit"])
	pts, _, err := pot(s.db, "bot", game.KindWeapon)
	require.NoError(t, err)
	assert.Positive(t, pts, "the spare guns")

	// Nothing left to do: a second run does nothing.
	n, err = s.RunBots(t0.Add(2 * time.Minute))
	require.NoError(t, err)
	assert.Zero(t, n)
}

func TestBotsRelistCheaperAndQuietly(t *testing.T) {
	s := openTestStore(t)
	id := give(t, s, "bot", thing("megacrit"))
	_, err := s.db.Exec(`UPDATE users SET bot = 1 WHERE id = 'bot'`)
	require.NoError(t, err)
	_, err = s.List("bot", id, 400, 1, t0)
	require.NoError(t, err)
	news, err := s.News(0)
	require.NoError(t, err)
	assert.Empty(t, news, "bots' listings aren't posted")
	_, err = s.SettleExchange(t0.Add(2 * time.Hour))
	require.NoError(t, err)
	var back ItemView
	for _, it := range mine(t, s, "bot").Items {
		back = it
	}
	assert.Equal(t, 1, back.Relists)
}

func TestAutopilotOnlyWears(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 5)}, ingest.Cursor{}))
	mythic := weapon(6, true)
	mythic.Rarity = game.Mythic
	mid := give(t, s, "a", mythic)
	give(t, s, "a", weapon(3, false)) // unidentified Heroic: could be cursed
	give(t, s, "a", thing("damage"))
	_, err := s.RunBots(t0)
	require.NoError(t, err)
	me := mine(t, s, "a")
	assert.True(t, find(me, mid).Equipped)
	for _, it := range me.Items {
		if it.Kind == game.KindPowerUp || it.Kind == game.KindChest {
			assert.False(t, it.Equipped)
		}
		if it.Rarity == game.Heroic && it.Kind == game.KindWeapon {
			assert.Zero(t, it.DPC, "never risks a curse")
		}
	}
	assert.Len(t, me.Items, 4, "nothing opened, sold or slotted")

	// Once they've opened the page it stops.
	_, err = s.db.Exec(`UPDATE users SET joined = 1 WHERE id = 'a'`)
	require.NoError(t, err)
	_, err = s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	_, err = s.RunBots(t0)
	require.NoError(t, err)
	assert.False(t, find(mine(t, s, "a"), mid).Equipped)
}

// TestBotShadows: with four people chatting, a bot's own message counts,
// and it gets about a quarter of everyone's messages as its own too.
func TestBotShadows(t *testing.T) {
	s := openTestStore(t)
	bot := hit(1, "evelyn", 30)
	bot.Bot = true
	require.NoError(t, s.Apply([]ingest.Hit{bot}, ingest.Cursor{}))
	var dealt, msgs int64
	require.NoError(t, s.db.QueryRow(`SELECT dealt, messages FROM users WHERE id = 'evelyn'`).Scan(&dealt, &msgs))
	assert.Equal(t, int64(1), msgs, "a bot's own message counts")
	assert.Positive(t, dealt)

	var hits []ingest.Hit
	for i := range 2000 {
		hits = append(hits, hit(uint64(100+i), fmt.Sprintf("p%d", i%4), 30))
	}
	require.NoError(t, s.Apply(hits, ingest.Cursor{}))
	require.NoError(t, s.db.QueryRow(`SELECT messages FROM users WHERE id = 'evelyn'`).Scan(&msgs))
	assert.InDelta(t, 501, msgs, 80, "its own and about one in four of 2,000 messages")
	var bot1 int
	require.NoError(t, s.db.QueryRow(`SELECT bot FROM users WHERE id = 'evelyn'`).Scan(&bot1))
	assert.Equal(t, 1, bot1)
}
