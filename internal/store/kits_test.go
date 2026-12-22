package store

import (
	"fmt"
	"testing"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoldKitRetunes (M4): a Gold Upgrade Kit on a Weapon of Power adds 10
// tiers, never past the boss you're on.
func TestGoldKitRetunes(t *testing.T) {
	assert.Equal(t, 15, game.Retune(5, 30))
	assert.Equal(t, 12, game.Retune(5, 12))
	assert.Equal(t, 20, game.Retune(20, 12), "never lower")
	assert.Equal(t, 11, game.Retune(0, 40), "pre-tier counts as 1")

	s := openTestStore(t)
	w := weapon(1, true)
	w.Weapon.Tier = 3
	wearNew(t, s, "a", w)
	_, err := s.db.Exec(`UPDATE users SET ladder = 7 WHERE id = 'a'`) // on boss 8
	require.NoError(t, err)
	assert.Equal(t, &RetuneView{Boss: 8, To: 8, Gain: 19}, wornGun(t, s, "a").Retune)
	gold := give(t, s, "a", thing("gold"))
	msg, err := s.Use("a", gold, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, "from tier 3 to tier 8")
	assert.Nil(t, wornGun(t, s, "a").Retune, "as high as it goes")
	gold = give(t, s, "a", thing("gold"))
	assert.Equal(t, "Your weapon's tier is already as high as your boss", find(mine(t, s, "a"), gold).Why)
	_, err = s.Use("a", gold, t0)
	refused(t, err, "can't go past the boss you're on (8)")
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
	require.NoError(t, s.Apply([]ingest.Hit{hit(3, "a", 100)}, ingest.Cursor{}))
	st, _ := s.State("a", t0)
	assert.Equal(t, int64(180), st.Hits[0].Raid)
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

// wornGun is a player's worn weapon as the page gets it.
func wornGun(t *testing.T, s *Store, user string) ItemView {
	t.Helper()
	for _, it := range mine(t, s, user).Items {
		if it.Equipped && it.Kind == game.KindWeapon {
			return it
		}
	}
	t.Fatal("no worn weapon")
	return ItemView{}
}
