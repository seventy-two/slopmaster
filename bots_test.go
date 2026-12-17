package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/seventy-two/slopmaster/game"
)

// TestBotsThatPlay: only listed bots count, and never Evelyn's own posts.
func TestBotsThatPlay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	in := &Ingester{Path: path, GuildID: guild, ChannelID: channel, Bots: map[string]bool{"evelyn": true}}
	appendLog(t, path, line(1, "a", "before", nil))
	_, cur, err := in.Read(Cursor{}, true)
	require.NoError(t, err)
	isBot := func(r map[string]any) { r["bot"] = true }
	appendLog(t, path,
		line(2, "evelyn", "$599 in the US", isBot),
		// A slash command's card reply counts by its embed text; a long one doesn't.
		line(5, "evelyn", "", func(r map[string]any) { r["bot"] = true; r["type"] = 20; r["embed_text"] = "Weather\nRain, 9°" }),
		line(6, "evelyn", "", func(r map[string]any) {
			r["bot"] = true
			r["type"] = 20
			r["embed_text"] = strings.Repeat("words ", 80)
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
	assert.Equal(t, CountChars("Weather Rain, 9°"), hits[1].Chars)
	hits = hits[:1]

	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply(hits, Cursor{}))
	st, err := s.State("", t0)
	require.NoError(t, err)
	require.Len(t, st.Players, 1)
	assert.True(t, st.Players[0].Bot)

	// A Welcome Pack on its first message, and only then.
	again := hits[0]
	again.MsgID = 99
	require.NoError(t, s.Apply([]Hit{again}, Cursor{}))
	var packs int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM items WHERE user = 'evelyn' AND data LIKE '%"welcome"%'`).Scan(&packs))
	assert.Equal(t, 1, packs)
}

// TestBotsNeverTakeATopThreeBonus: a bot that out-hits people gets the plain
// kill XP, and the top three people still get the bonus.
func TestBotsNeverTakeATopThreeBonus(t *testing.T) {
	s := openTestStore(t)
	hp := game.Raid(0).HP
	bot := hit(1, "bot", 50)
	bot.Bot = true
	require.NoError(t, s.Apply([]Hit{bot, hit(2, "a", 10), hit(3, "b", 20), hit(4, "c", 30)}, Cursor{}))
	big := hit(5, "bot", int(hp))
	big.Bot = true
	require.NoError(t, s.Apply([]Hit{big}, Cursor{}))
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
	require.NoError(t, s.Apply([]Hit{h}, Cursor{}))

	plain := weapon(1, true)
	plain.Weapon.Identified = true
	give(t, s, "bot", plain)
	mythic := wop()
	mythic.Rarity = game.Mythic
	mythic.Weapon.Identified = false
	mythicID := give(t, s, "bot", mythic)
	spare := wop()
	spare.Rarity = game.Eternal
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
	// The spare Eternal (below Mythic) was sold, not listed.
	assert.False(t, ids[spareID])
	var listed int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM listings WHERE seller = 'bot'`).Scan(&listed))
	assert.Zero(t, listed)

	// A spare Mythic goes on the Exchange at twice what the game would pay.
	other := wop()
	other.Rarity = game.Mythic
	other.Weapon.Level = 0
	other.Weapon.Identified = true
	otherID := give(t, s, "bot", other)
	_, err = s.RunBots(t0.Add(time.Minute))
	require.NoError(t, err)
	var min int64
	require.NoError(t, s.db.QueryRow(`SELECT min_price FROM listings WHERE seller = 'bot'`).Scan(&min))
	assert.Equal(t, 2*sellValue(StoredItem{Item: other}), min)
	_ = otherID

	// Nothing left to do: a second run does nothing.
	n, err = s.RunBots(t0.Add(2 * time.Minute))
	require.NoError(t, err)
	assert.Zero(t, n)
}
