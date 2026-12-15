package game

import (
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

func TestAttackDamage(t *testing.T) {
	assert.Equal(t, 30, AttackDamage(0, Normal))
	assert.Equal(t, 37, AttackDamage(0, Mega))
	assert.Equal(t, 52, AttackDamage(0, Void))
	assert.Equal(t, 93, AttackDamage(10, Normal))
	assert.False(t, Boss{}.CanRage())
	assert.True(t, Boss{Variant: Mecha}.CanRage())
}

func TestLifesteal(t *testing.T) {
	w := &Weapon{Gun: "Bio Gun", Level: 3, Attr: AttrVampire, Power: true, Slots: 8, PowerUps: []string{"vampire", "vampire"}}
	lo := LoadoutOf(w)
	assert.Equal(t, 19, lo.LifestealPct)
	assert.Equal(t, 19.0, Heal(100, lo))
	assert.Equal(t, 60, lo.DamagePct, "a Vampiric weapon's level is damage as well as lifesteal")
	assert.Equal(t, "Vampiric Bio Gun of Power +3", Item{Kind: KindWeapon, Weapon: &Weapon{Gun: "Bio Gun", Level: 3, Attr: AttrVampire, Power: true, Identified: true}}.Name())
}

func TestShopPrices(t *testing.T) {
	for _, s := range Shop {
		th, ok := Things[s.Thing]
		assert.True(t, ok, s.Thing)
		assert.Greater(t, s.Price, SellValue(Item{Kind: th.Kind, Thing: s.Thing}), "%s: buying costs more than selling pays", s.Thing)
	}
	assert.Equal(t, int64(0), Price("vorpal"))
}
