package game

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanSlot(t *testing.T) {
	wop := &Weapon{Power: true, Slots: 2, Level: 0}
	ok, _ := CanSlot(wop, "damage5")
	assert.True(t, ok)
	wop.PowerUps = []string{"damage5"}
	ok, why := CanSlot(wop, "damage5")
	assert.False(t, ok)
	assert.Contains(t, why, "as many Super Damage")
	wop.PowerUps = []string{"damage5", "damage"}
	ok, why = CanSlot(wop, "damage")
	assert.False(t, ok)
	assert.Contains(t, why, "full")
	ok, why = CanSlot(&Weapon{Level: 3}, "damage")
	assert.False(t, ok)
	assert.Contains(t, why, "Weapon of Power")
	ok, _ = CanSlot(nil, "damage")
	assert.False(t, ok)
	ok, _ = CanSlot(wop, "repair")
	assert.False(t, ok)
}

func TestRollWeapon(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	cursed := map[Rarity]int{}
	for rarity := Junk; rarity <= Ultimate; rarity++ {
		for i := 0; i < 2000; i++ {
			it := RollWeapon(r, rarity, WeaponOptions{})
			w := it.Weapon
			require.NotNil(t, w)
			assert.Equal(t, KindWeapon, it.Kind)
			assert.False(t, w.Identified)
			assert.Contains(t, Guns, w.Gun)
			if w.Cursed() {
				cursed[rarity]++
				assert.GreaterOrEqual(t, w.Level, -3)
				assert.Equal(t, AttrNone, w.Attr, "curses are plain damage")
			} else if rarity == Junk {
				assert.True(t, w.Level == 0 || (w.Level >= JunkJackMin && w.Level <= JunkJackMax), "junk: +0 or a jackpot")
			} else {
				assert.GreaterOrEqual(t, w.Level, levels[rarity][0])
				assert.LessOrEqual(t, w.Level, levels[rarity][1])
			}
			if rarity >= Mythic {
				assert.True(t, w.Power)
				assert.Equal(t, 5+w.Level, w.Slots)
			} else {
				assert.False(t, w.Power)
			}
		}
	}
	assert.InDelta(t, 1000, cursed[Junk], 100)
	assert.InDelta(t, 300, cursed[Common], 60)
	assert.InDelta(t, 100, cursed[Eternal], 40)
	assert.Zero(t, cursed[Mythic])

	for i := 0; i < 500; i++ {
		it := RollWeapon(r, Junk, WeaponOptions{NoCurse: true, Identified: true})
		assert.False(t, it.Weapon.Cursed())
		assert.True(t, it.Weapon.Identified)
	}
}

func TestJunkIsAScratchCard(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	var cursed, plain, jackpot, attr int
	for i := 0; i < 100000; i++ {
		w := RollWeapon(r, Junk, WeaponOptions{}).Weapon
		switch {
		case w.Cursed():
			cursed++
		case w.Level == 0:
			plain++
		default:
			jackpot++
			if w.Attr != AttrNone {
				attr++
			}
		}
	}
	assert.InDelta(t, 50000, cursed, 700)
	assert.InDelta(t, 40000, plain, 700)
	assert.InDelta(t, 10000, jackpot, 400, "one in ten")
	assert.InDelta(t, 6900, attr, 300, "jackpots roll attributes like any weapon")
}

func TestUniques(t *testing.T) {
	r := rand.New(rand.NewPCG(21, 22))
	seen := map[string]int{}
	for rarity := Junk; rarity <= Ultimate; rarity++ {
		for i := 0; i < 600; i++ {
			w := RollWeapon(r, rarity, WeaponOptions{}).Weapon
			require.Len(t, w.Uniques, UniqueCount(rarity), rarity.String())
			seenHere := map[string]bool{}
			for _, u := range w.Uniques {
				assert.False(t, seenHere[u], "no unique twice")
				seenHere[u] = true
			}
			for _, u := range w.Uniques {
				seen[u]++
			}
		}
	}
	assert.Len(t, seen, len(Uniques), "every unique turns up")
	assert.Equal(t, []int{0, 1, 1, 2, 3}, []int{UniqueCount(Eternal), UniqueCount(Mythic), UniqueCount(Ancient), UniqueCount(Legendary), UniqueCount(Ultimate)})
	for _, u := range uniqueOrder {
		_, ok := Uniques[u]
		assert.True(t, ok, u)
	}

	lo := LoadoutOf(&Weapon{Uniques: []string{"doubletap", "weakspot", "midas"}})
	assert.True(t, lo.DoubleTap && lo.Weakspot && lo.Midas)
	assert.False(t, lo.Thunder || lo.Plunder || lo.Executioner)

	assert.Equal(t, 3.0, Traits{Weak: []Trait{TraitPoison}}.Mult(TraitPoison, lo.Weakspot), "weakspot: triple")

	it := Item{Kind: KindWeapon, Rarity: Mythic, Weapon: &Weapon{Gun: "Railgun", Level: 5, Power: true, Slots: 10, Uniques: []string{"thunder"}, Identified: true}}
	assert.Contains(t, it.Lines(), "★ Thunderclap: 5% chance a message also deals 3% of the raid boss's HP")

	plain := LadderLoot(rand.New(rand.NewPCG(5, 5)), 0, 0, Ladder(0, WallStart), false, 0)
	plundered := LadderLoot(rand.New(rand.NewPCG(5, 5)), 0, 0, Ladder(0, WallStart), false, 1)
	assert.Len(t, plundered, len(plain)+1, "plunder: one more item")
}

// TestWeaponTiers: tiers count, slowly, so rarity still matters.
func TestWeaponTiers(t *testing.T) {
	assert.Equal(t, 1.0, TierMult(0), "weapons from before tiers")
	assert.Equal(t, 1.0, TierMult(1))
	assert.InDelta(t, 1.035, TierMult(2), 1e-9)

	lo := LoadoutOf(&Weapon{Level: 2, Tier: 3})
	d, _ := Damage(Msg{Chars: 1000}, lo, 1, 0.99, 1)
	assert.Equal(t, int64(math.Round(1000*1.4*1.035*1.035)), d)

	// The user's yardstick: a tier 20 Eternal (+4..5) about matches a tier
	// 10 Legendary (+8..9); a tier 11 Junk never beats a tier 10 Ultimate.
	eternal := (&Weapon{Level: 5, Tier: 20}).DPC(1)
	legendary := (&Weapon{Level: 8, Tier: 10}).DPC(1)
	assert.InDelta(t, legendary, eternal, legendary*0.1)
	assert.Less(t, (&Weapon{Tier: 11}).DPC(1), (&Weapon{Level: 10, Tier: 10}).DPC(1))

	drops := LadderLoot(rand.New(rand.NewPCG(1, 2)), 8, 0, Ladder(8, WallStart), false, 0)
	assert.Equal(t, 9, drops[0].Weapon.Tier, "boss 9 drops tier 9")
	assert.Equal(t, 4, RaidLoot(rand.New(rand.NewPCG(1, 2)), 0.5, 0, Raid(0), false, 4)[0].Weapon.Tier)
	assert.Equal(t, 7, OpenChest(rand.New(rand.NewPCG(1, 2)), "crate", 7, 0)[0].Weapon.Tier)
}

func TestDPC(t *testing.T) {
	assert.Equal(t, 1.0, (&Weapon{}).DPC(1))
	assert.InDelta(t, 1.6, (&Weapon{Level: 3}).DPC(1), 1e-9)
	assert.InDelta(t, 1.8, (&Weapon{Level: 4, Attr: AttrEnergy}).DPC(1), 1e-9, "an Energy weapon's level is damage too")
	assert.InDelta(t, 0.8, (&Weapon{Level: -2}).DPC(1), 1e-9)
	assert.InDelta(t, 1.2*(1+0.5+0.1)*1.5, (&Weapon{Level: 1, Power: true, PowerUps: []string{"damage5", "damage"}}).DPC(6), 1e-9, "level 6: x1.5; Damage power-ups multiply (R11)")
	six := &Weapon{Level: 9, Power: true, PowerUps: []string{"damage", "damage", "damage", "damage", "damage", "damage"}}
	assert.InDelta(t, 2.8*1.6, six.DPC(1), 1e-9, "six Damage on a +9 gun: x1.6, not +60 points")
}
