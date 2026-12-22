package store

import (
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWelcomePack: every player gets one, it opens without a key, and it
// holds the kits, chests and keys.
func TestWelcomePack(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Ann"))
	_, err := s.db.Exec(`INSERT INTO items (user, slot, rarity, name, affixes, kind, data, source, at)
	 SELECT id, '', 0, 'Welcome Pack', '[]', 'chest', '{"id":0,"kind":"chest","rarity":0,"thing":"welcome"}', 'a gift', 0 FROM users`)
	require.NoError(t, err)
	st, err := s.State("a", t0)
	require.NoError(t, err)
	var pack int64
	for _, it := range st.Me.Items {
		if it.Thing == "welcome" {
			pack = it.ID
			assert.Equal(t, "Open", it.Action)
			assert.Empty(t, it.Why)
		}
	}
	require.NotZero(t, pack)
	_, err = s.Use("a", pack, t0)
	require.NoError(t, err)
	st, err = s.State("a", t0)
	require.NoError(t, err)
	got := map[string]int{}
	for _, it := range st.Me.Items {
		got[it.Thing]++
	}
	assert.Zero(t, got["welcome"], "the pack is used up")
	assert.Equal(t, 5, got["repair"])
	assert.Equal(t, 5, got["medkit"])
	for _, id := range []string{"artchest", "redkey", "pupchest", "orangekey", "crate", "crowbar"} {
		assert.Equal(t, 1, got[id], id)
	}
	assert.Len(t, game.WelcomePack, 16)
}

func TestWelcomePackForNewcomers(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 5), hit(2, "a", 5)}, ingest.Cursor{}))
	var packs int
	require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM items WHERE user = 'a' AND data LIKE '%"welcome"%'`).Scan(&packs))
	assert.Equal(t, 1, packs, "on the first message only")
}

func TestExtractor(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "damage", "poison"))
	ex := give(t, s, "a", thing("extractor"))
	assert.Empty(t, find(mine(t, s, "a"), ex).Why)
	msg, err := s.Extract("a", ex, 1, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "Poison")
	me := mine(t, s, "a")
	var worn ItemView
	var poison bool
	for _, it := range me.Items {
		if it.Equipped {
			worn = it
		}
		poison = poison || it.Thing == "poison"
	}
	assert.Len(t, worn.PowerUps, 1)
	assert.True(t, poison, "back in the bag")
	assert.Len(t, me.Items, 2, "the Extractor is used up")
}

func TestTryOnAndSellUnknown(t *testing.T) {
	s := openTestStore(t)
	good := wearNew(t, s, "a", weapon(5, true, "damage5"))
	worse := give(t, s, "a", weapon(1, false))
	msg, err := s.TryOn("a", worse, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "back in the bag")
	assert.True(t, find(mine(t, s, "a"), good).Equipped)
	assert.Positive(t, find(mine(t, s, "a"), worse).DPC, "identified")

	better := weapon(5, true, "damage5", "damage5", "damage")
	better.Weapon.Slots = 20
	bid := give(t, s, "a", better)
	cursed := give(t, s, "a", weapon(-2, false))
	msg, err = s.TryOn("a", 0, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "keep it on")
	assert.Contains(t, msg, "cursed")
	assert.True(t, find(mine(t, s, "a"), cursed).Equipped, "the curse sticks")
	assert.False(t, find(mine(t, s, "a"), bid).Equipped)

	// Selling weapons with no power-ups in bulk, up to a rarity, identified
	// or not (18 Dec 2026, the user).
	s = openTestStore(t)
	junk := weapon(0, false)
	junk.Rarity = game.Junk
	common := weapon(0, false)
	common.Rarity = game.Common
	give(t, s, "b", junk)
	give(t, s, "b", common)
	give(t, s, "b", weapon(0, false)) // Heroic: rarer than asked
	known := weapon(0, false)
	known.Weapon.Identified = true
	known.Rarity = game.Junk
	give(t, s, "b", known)
	setCoins(t, s, "b", 0)
	msg, err = s.SellUnknown("b", game.Common)
	require.NoError(t, err)
	assert.Equal(t, "Sold 3 weapons for 9 slopcoin (9 in all).", msg, "unidentified a quarter off, at least 1 each")
	assert.Len(t, mine(t, s, "b").Items, 1, "only the Heroic is left")
}

// TestSwapKeepsTheBar (B2): a weapon swap (or taking the weapon off) that
// would leave the artefacts running holding more than the new bar is
// refused until they end.
func TestSwapKeepsTheBar(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(0, true, "energy", "energy", "energy", "energy", "energy")) // a bar of 200
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 50)}, ingest.Cursor{}))
	_, err := s.Use("a", give(t, s, "a", thing("td")), t0)
	require.NoError(t, err)
	_, err = s.Use("a", give(t, s, "a", thing("charm")), t0)
	require.NoError(t, err) // 140 held
	plain := weapon(2, false)
	plain.Weapon.Identified = true
	id := give(t, s, "a", plain)
	_, err = s.Use("a", id, t0)
	refused(t, err, "Your artefacts are holding 140 adrenaline, but that weapon's bar is 100")
	_, err = s.Unequip("a", "weapon", t0)
	refused(t, err, "with no weapon the bar is 100")
	_, err = s.Use("a", id, t0.Add(61*time.Minute))
	require.NoError(t, err, "fine once they've ended")
}

// TestUnequip (B7) still takes a weapon off, now in a transaction.
func TestUnequipInATransaction(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(2, false))
	msg, err := s.Unequip("a", "weapon", t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "put the")
	w, err := wornWeapon(s.db, "a")
	require.NoError(t, err)
	assert.Nil(t, w)
	_, err = s.Unequip("a", "weapon", t0)
	refused(t, err, "You aren't wearing anything there.")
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
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 100)}, ingest.Cursor{}))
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
