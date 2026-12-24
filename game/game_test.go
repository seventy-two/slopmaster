package game

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const noCrit = 0.99

func TestDamageIsCharacters(t *testing.T) {
	d, crit := Damage(Msg{Chars: 120}, Loadout{}, 1, noCrit, 1)
	assert.Equal(t, int64(120), d)
	assert.False(t, crit)

	d, _ = Damage(Msg{Chars: 0}, Loadout{}, 1, noCrit, 1)
	assert.Zero(t, d)
}

func TestTraits(t *testing.T) {
	tr := Traits{Weak: []Trait{TraitPoison, TraitCrit}, Resist: []Trait{TraitEcho}}
	assert.Equal(t, 2.0, tr.Mult(TraitPoison, false))
	assert.Equal(t, 3.0, tr.Mult(TraitCrit, true), "Weakspot")
	assert.Equal(t, 0.5, tr.Mult(TraitEcho, true), "Weakspot doesn't touch resistances")
	assert.Equal(t, 1.0, tr.Mult(TraitVorpal, false))
	assert.Equal(t, "Weak to poison and crits", tr.WeakText())
	assert.Equal(t, "Resists echoes", tr.ResistText())
	assert.Equal(t, tr, ParseTraits(tr.Encode()))
	assert.Equal(t, "|", Traits{}.Encode(), "an empty roll isn't \"\"")
	assert.Equal(t, Traits{}, ParseTraits("|"))

	// A crit against a crit-weak boss: x2 becomes x3 (the extra doubles).
	d, crit := Damage(Msg{Chars: 100}, Loadout{}, 2, 0, 1)
	assert.True(t, crit)
	assert.Equal(t, int64(300), d)
	d, _ = Damage(Msg{Chars: 100}, Loadout{}, 0.5, 0, 1)
	assert.Equal(t, int64(150), d, "resisted: half the extra")

	r := rand.New(rand.NewPCG(3, 4))
	counts := map[int]int{}
	for range 4000 {
		x := RollTraits(r)
		counts[len(x.Weak)]++
		for _, w := range x.Weak {
			assert.NotContains(t, x.Resist, w, "never both ways")
		}
	}
	assert.InDelta(t, 2000, counts[1], 150, "one weakness half the time")
}

func TestDamageCritAndBoost(t *testing.T) {
	d, crit := Damage(Msg{Chars: 100}, Loadout{}, 1, 0.049, 1)
	assert.True(t, crit)
	assert.Equal(t, int64(200), d)
	_, crit = Damage(Msg{Chars: 100}, Loadout{}, 1, 0.05, 1)
	assert.False(t, crit)

	d, _ = Damage(Msg{Chars: 100}, Loadout{}, 1, noCrit, 3)
	assert.Equal(t, int64(300), d, "triple damage")
	d, _ = Damage(Msg{Chars: 100}, Loadout{}, 1, 0.01, 2)
	assert.Equal(t, int64(400), d, "a crit under double damage")
}

func TestDamageLoadout(t *testing.T) {
	d, _ := Damage(Msg{Chars: 100}, Loadout{DamagePct: 70}, 1, noCrit, 1)
	assert.Equal(t, int64(170), d)
	d, _ = Damage(Msg{Chars: 100}, Loadout{DamagePct: -30}, 1, noCrit, 1)
	assert.Equal(t, int64(70), d, "cursed -3")
	d, _ = Damage(Msg{Chars: 100}, Loadout{DamagePct: -500}, 1, noCrit, 1)
	assert.Equal(t, int64(10), d, "never below 10%")
	d, _ = Damage(Msg{Chars: 1}, Loadout{DamagePct: -500}, 1, noCrit, 1)
	assert.Equal(t, int64(1), d, "at least 1")
}

func TestPlayerLevelDamage(t *testing.T) {
	assert.Equal(t, 1.0, LevelMult(1))
	assert.Equal(t, 1.0, LevelMult(0), "no level counts as 1")
	assert.InDelta(t, 2.0, LevelMult(11), 1e-9)

	lo := LoadoutOf(&Weapon{Level: 2})
	lo.LevelMult = LevelMult(11)
	d, crit := Damage(Msg{Chars: 100}, lo, 1, 0.99, 1)
	require.False(t, crit)
	assert.Equal(t, int64(280), d, "+40% weapon, x2 level")

	w := Item{Kind: KindWeapon, Weapon: &Weapon{Gun: "Railgun", Level: 1, Identified: true, Tier: 9}}
	assert.Equal(t, []string{"+20% damage"}, w.Lines(), "the tier is hidden")
}

func TestRaidXP(t *testing.T) {
	assert.Equal(t, int64(RaidKillXP+TopBonusXP), KillXP(0, 10, 10, false))
	assert.Equal(t, int64(RaidKillXP+TopBonusXP), KillXP(TopHitters-1, 10, 10, false))
	assert.Equal(t, int64(RaidKillXP), KillXP(TopHitters, 10, 10, false))
	assert.Equal(t, int64(RaidKillXP), KillXP(-1, 10, 10, false), "bots take no place")
	assert.Equal(t, int64(2*RaidKillXP), KillXP(5, 4, 10, false), "under half the top level: double")
	assert.Equal(t, int64(RaidKillXP), KillXP(5, 5, 10, false), "half exactly: not")
	// T8: a boss dead inside ten minutes pays a quarter, doubling still on top.
	assert.Equal(t, int64(250), KillXP(5, 10, 10, true))
	assert.Equal(t, int64(312), KillXP(0, 10, 10, true))
	assert.Equal(t, int64(500), KillXP(5, 4, 10, true))
	assert.Equal(t, 1, Level(XPPerLevel-1))
	assert.Equal(t, 2, Level(XPPerLevel))
}

func TestStrongerPoison(t *testing.T) {
	lo := LoadoutOf(&Weapon{Power: true, Slots: 10, PowerUps: []string{"poison", "poison5", "poisonp", "poisonpp"}})
	assert.Equal(t, 10+30+50+80, lo.PoisonPct)

	w := &Weapon{Power: true, Slots: 10, PowerUps: []string{"poisonp", "poisonpp"}}
	for _, id := range []string{"poisonp", "poisonpp"} {
		ok, why := CanSlot(w, id)
		assert.False(t, ok, id)
		assert.Contains(t, why, "as many")
	}

	// Rarer than every other power-up, Poison++ rarest of all.
	odds := map[string]float64{}
	for _, o := range PowerUpOdds() {
		odds[o.ID] = o.P
	}
	// As rare (added 14 Dec 2026), or rarer (the crit set, 15 Dec 2026).
	veryRare := map[string]bool{"echop": true, "superecho": true, "padding": true, "supercrit": true, "megacrit": true, "megacritdmg": true, "megavorpal": true, "megaecho": true, "megalucky": true}
	for id, p := range odds {
		if veryRare[id] {
			assert.LessOrEqual(t, p, odds["poisonp"], id)
			continue
		}
		if id != "poisonpp" {
			assert.Greater(t, p, odds["poisonpp"], id)
		}
		if id != "poisonp" && id != "poisonpp" {
			assert.Greater(t, p, odds["poisonp"], id)
		}
	}
	assert.Equal(t, int64(250), SellValue(Item{Kind: KindPowerUp, Thing: "poisonpp"}))
}

// TestCrits: the crit set (15 Dec 2026) raises the chance and the size.
func TestCrits(t *testing.T) {
	m := Msg{Chars: 100}
	assert.Equal(t, 5.0, CritChance(Loadout{}))
	w := &Weapon{Power: true, Level: 5, Attr: AttrKeen, Identified: true,
		PowerUps: []string{"crit", "crit", "critdmg", "supercrit", "megacrit", "megacritdmg"},
		Uniques:  []string{"overkill"}}
	lo := LoadoutOf(w)
	assert.Equal(t, 5+10+8+15+30, int(CritChance(lo)), "base + Keen +5 + 2 Crit (+4% each, R11) + Super + Mega")
	assert.Equal(t, 50+100+50+300+OverkillPct, lo.CritDmgPct)
	lo.CritChanceMult = FocusMult
	assert.Equal(t, 100.0, CritChance(lo), "Focus caps at every message")

	// A crit at 0.3 rolls under 49% but not under 5%.
	plain, _ := Damage(m, Loadout{}, 1, 0.3, 1)
	got, crit := Damage(m, Loadout{CritPct: 44, CritDmgPct: 50}, 1, 0.3, 1)
	assert.True(t, crit)
	assert.InDelta(t, float64(plain)*2.5, float64(got), 1)
	_, crit = Damage(m, Loadout{AlwaysCrit: true}, 1, 0.99, 1)
	assert.True(t, crit, "Deadeye")

	ok, _ := CanSlot(&Weapon{Power: true, Slots: 10, Identified: true, PowerUps: []string{"megacrit"}}, "megacrit")
	assert.False(t, ok, "one Mega Crit a weapon")
}
