package game

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLevels(t *testing.T) {
	assert.Equal(t, 1, Level(0))
	assert.Equal(t, 1, Level(299))
	assert.Equal(t, 2, Level(300))
	assert.Equal(t, 3, Level(600))
	assert.Equal(t, 10, Level(LevelXP(10)))
	assert.Equal(t, 100, MaxHP(1))
	assert.Equal(t, 190, MaxHP(10))
}

func TestStepsAreTenths(t *testing.T) {
	assert.Equal(t, 0, Step(3000, 299))
	assert.Equal(t, 1, Step(3000, 300))
	assert.Equal(t, 9, Step(3000, 2999))
	assert.Equal(t, 9, Step(3000, 3000), "dying isn't an attack")
	assert.Equal(t, 90, StepPct(1))
}

func TestRegen(t *testing.T) {
	assert.Equal(t, 100.0, HPNow(-1, 0, 0, 100, false), "-1 is full")
	assert.InDelta(t, 60, HPNow(10, 0, RegenSeconds/2, 100, false), 0.01, "half the HP back in half the time")
	assert.Equal(t, 100.0, HPNow(10, 0, RegenSeconds*5, 100, false), "never past full")
	// A Booster over the whole time triples the healing; over half of it, doubles it.
	assert.InDelta(t, 40, HPNowBoosted(10, 0, RegenSeconds/10, 100, false, 0, RegenSeconds), 0.01)
	assert.InDelta(t, 30, HPNowBoosted(10, 0, RegenSeconds/10, 100, false, RegenSeconds/20, RegenSeconds), 0.01)
	assert.Equal(t, 0.0, HPNow(0, 0, KnockoutSeconds-1, 100, true), "no regen while knocked out")
	assert.True(t, StillOut(true, 0, KnockoutSeconds-1))
	assert.False(t, StillOut(true, 0, KnockoutSeconds))
	assert.Equal(t, 100.0, HPNow(0, 0, KnockoutSeconds, 100, true), "back at full once it wears off")
}

// TestSweepShare: a sweep takes a share of max HP that grows through the
// fight, more on variants, never enough to knock out a player at full HP.
func TestSweepShare(t *testing.T) {
	assert.InDelta(t, 0.25, SweepShare(1, Normal, 10), 1e-9)
	assert.InDelta(t, 0.41, SweepShare(9, Normal, 10), 1e-9)
	assert.InDelta(t, 0.25*math.Sqrt(1.5), SweepShare(1, Mega, 10), 1e-9)
	assert.InDelta(t, 0.25*0.3, SweepShare(1, Normal, 0), 1e-9, "the first raid boss hits at 30%")
	assert.InDelta(t, 0.25*0.65, SweepShare(1, Normal, 5), 1e-9)
	assert.InDelta(t, 0.25, SweepShare(1, Normal, 40), 1e-9, "never past full size")
	for _, v := range []Variant{Normal, Mega, Mecha, Nuclear, Void} {
		for step := 1; step <= 9; step++ {
			assert.Less(t, SweepShare(step, v, 10), 1.0)
			assert.LessOrEqual(t, SweepShare(step, v, 10), SweepMax)
		}
	}
	assert.False(t, Boss{}.CanRage())
	assert.True(t, Boss{Variant: Mecha}.CanRage())
}

func TestLifesteal(t *testing.T) {
	w := &Weapon{Gun: "Bio Gun", Level: 3, Attr: AttrVampire, Power: true, Slots: 8, PowerUps: []string{"vampire", "vampire"}}
	lo := LoadoutOf(w)
	assert.Equal(t, 76, lo.LifestealPct)
	// Each tenth of the boss heals 76% of max HP.
	assert.InDelta(t, 76.0, Heal(100, 1000, 100, lo), 1e-9)
	assert.InDelta(t, 38.0, Heal(50, 1000, 100, lo), 1e-9)
	assert.InDelta(t, 152.0, Heal(1e9, 5e9, 100, lo), 1e-9, "a huge hit on a huge boss heals by share, not raw damage")
	assert.Zero(t, Heal(100, 0, 100, lo))
	assert.Equal(t, 60, lo.DamagePct, "a Vampiric weapon's level is damage as well as lifesteal")
	assert.Equal(t, "Vampiric Bio Gun of Power +3", Item{Kind: KindWeapon, Weapon: &Weapon{Gun: "Bio Gun", Level: 3, Attr: AttrVampire, Power: true, Identified: true}}.Name())
}

// TestStepNeverOverflows (B3): dmg x 100 overflowed int64 past 9.2e16 HP.
func TestStepNeverOverflows(t *testing.T) {
	hp := int64(1e17)
	assert.Equal(t, 9, Step(hp, hp/100*99))
	assert.Equal(t, 5, Step(hp, hp/2))
	assert.Equal(t, 1, Step(hp, hp/10))
	assert.Equal(t, 0, Step(hp, hp/10-1))
	assert.Equal(t, 9, Step(9e18, 9e18-1))
	assert.Equal(t, 9, Step(100, 500), "more damage than HP")
}

// TestAttackHP: a raid boss's attack is hit points set by its level, less of
// a stronger player and capped for a weaker one.
func TestAttackHP(t *testing.T) {
	assert.Equal(t, 76, RaidLevel([]int{76, 76}, []int64{5, 1}))
	assert.Equal(t, 88, RaidLevel([]int{95, 17}, []int64{91, 9}), "counted by damage")
	assert.Zero(t, RaidLevel(nil, nil))

	assert.InDelta(t, 0.33*850, AttackHP(0.33, 76, 76), 1e-9)
	assert.InDelta(t, 0.33*850, AttackHP(0.33, 76, 93), 1e-9, "the same hit, off more HP")
	assert.InDelta(t, 0.33*260*AttackCap, AttackHP(0.33, 76, 17), 1e-9, "capped")
	assert.InDelta(t, 0.33*260, AttackHP(0.33, 0, 17), 1e-9, "no level: their own")
	for level := 1; level <= 300; level += 7 {
		assert.Less(t, AttackHP(SweepMax, 200, level), float64(MaxHP(level)), "never out from full health")
	}
}
