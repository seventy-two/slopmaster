package game

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const noCrit = 0.99

func TestDamageIsCharacters(t *testing.T) {
	d, crit := Damage(Msg{Chars: 120}, nil, WeakNone, noCrit)
	assert.Equal(t, int64(120), d)
	assert.False(t, crit)

	d, _ = Damage(Msg{Chars: 0}, nil, WeakNone, noCrit)
	assert.Zero(t, d)
}

func TestDamageWeakness(t *testing.T) {
	cases := []struct {
		name string
		m    Msg
		weak Weakness
		want int64
	}{
		{"reply vs replies", Msg{Chars: 100, Reply: true}, WeakReplies, 200},
		{"plain vs replies", Msg{Chars: 100}, WeakReplies, 100},
		{"short vs short", Msg{Chars: 59}, WeakShort, 118},
		{"60 is not short", Msg{Chars: 60}, WeakShort, 60},
		{"long vs long", Msg{Chars: 200}, WeakLong, 400},
		{"199 is not long", Msg{Chars: 199}, WeakLong, 199},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _ := Damage(c.m, nil, c.weak, noCrit)
			assert.Equal(t, c.want, d)
		})
	}
}

func TestDamageCrit(t *testing.T) {
	d, crit := Damage(Msg{Chars: 100}, nil, WeakNone, 0.049)
	assert.True(t, crit)
	assert.Equal(t, int64(200), d)

	_, crit = Damage(Msg{Chars: 100}, nil, WeakNone, 0.05)
	assert.False(t, crit)

	gear := []Item{{Affixes: []Affix{{AffixCritChance, 10}, {AffixCritDamage, 50}}}}
	d, crit = Damage(Msg{Chars: 100}, gear, WeakNone, 0.14)
	assert.True(t, crit)
	assert.Equal(t, int64(250), d)
}

func TestDamageAffixes(t *testing.T) {
	gear := []Item{
		{Affixes: []Affix{{AffixPower, 10}}},
		{Affixes: []Affix{{AffixReplies, 20}, {AffixShort, 30}}},
		{Affixes: []Affix{{AffixLong, 40}}},
	}
	d, _ := Damage(Msg{Chars: 100}, gear, WeakNone, noCrit)
	assert.Equal(t, int64(110), d, "power only")
	d, _ = Damage(Msg{Chars: 100, Reply: true}, gear, WeakNone, noCrit)
	assert.Equal(t, int64(130), d, "power + replies")
	d, _ = Damage(Msg{Chars: 10, Reply: true}, gear, WeakNone, noCrit)
	assert.Equal(t, int64(16), d, "power + replies + short")
	d, _ = Damage(Msg{Chars: 300}, gear, WeakLong, noCrit)
	assert.Equal(t, int64(900), d, "power + long, doubled by weakness")
}

func TestDamageAtLeastOne(t *testing.T) {
	d, _ := Damage(Msg{Chars: 1}, []Item{{Affixes: []Affix{{AffixPower, -90}}}}, WeakNone, noCrit)
	assert.Equal(t, int64(1), d)
}

func TestLadderGrows(t *testing.T) {
	prev := int64(0)
	for n := 0; n < 30; n++ {
		b := Ladder(n)
		assert.Greater(t, b.HP, prev, "boss %d", n)
		assert.NotEmpty(t, b.Name)
		prev = b.HP
	}
	assert.Equal(t, "Boss 11", Ladder(10).Name)
	assert.Equal(t, int64(96000), Ladder(10).HP)
}

func TestRaidGrows(t *testing.T) {
	assert.Equal(t, int64(3000), Raid(0).HP)
	assert.Equal(t, int64(4200), Raid(1).HP)
	assert.Equal(t, "Raid boss 3", Raid(2).Name)
	for n := 1; n < 30; n++ {
		assert.Greater(t, Raid(n).HP, Raid(n-1).HP)
	}
}

func TestRoundHP(t *testing.T) {
	assert.Equal(t, int64(12000), roundHP(12345))
	assert.Equal(t, int64(99), roundHP(99.4))
	assert.Equal(t, int64(150), roundHP(149.6))
}

func TestRollRarityDistribution(t *testing.T) {
	count := func(luck float64) map[Rarity]int {
		r := rand.New(rand.NewPCG(1, 2))
		got := map[Rarity]int{}
		for i := 0; i < 1000000; i++ {
			got[RollRarity(r, luck)]++
		}
		return got
	}
	plain := count(0)
	want := map[Rarity]float64{Junk: 450000, Common: 250000, Superior: 150000, Heroic: 80000, Fabled: 40000,
		Eternal: 15000, Mythic: 8000, Ancient: 4000, Legendary: 2000, Ultimate: 1000}
	for r, n := range want {
		assert.InEpsilon(t, n, plain[r], 0.1, r.String())
	}
	lucky := count(1)
	assert.InEpsilon(t, 2500, lucky[Ultimate], 0.1)
	assert.Less(t, lucky[Junk], plain[Junk])
}

func TestTiers(t *testing.T) {
	assert.Len(t, Tiers, int(Ultimate)+1)
	assert.Len(t, affixCount, len(Tiers))
	assert.Equal(t, "#e65a5a", Mythic.Color())
	assert.False(t, Eternal.Notable())
	assert.True(t, Mythic.Notable())
	assert.True(t, Ultimate.Notable())
	assert.Equal(t, "Unknown", Rarity(99).String())
}

func TestRollItem(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for rarity := Junk; rarity <= Ultimate; rarity++ {
		for i := 0; i < 200; i++ {
			it := RollItem(r, rarity)
			require.Len(t, it.Affixes, affixCount[rarity])
			assert.NotEqual(t, Pet, it.Slot)
			seen := map[AffixKind]bool{}
			for _, a := range it.Affixes {
				assert.False(t, seen[a.Kind], "duplicate affix")
				seen[a.Kind] = true
				assert.Positive(t, a.Value)
			}
			assert.Contains(t, it.Name, rarity.String())
		}
	}
}

func TestLootIsDeterministic(t *testing.T) {
	a := RaidLoot(rand.New(rand.NewPCG(7, 7)), 0.5)
	b := RaidLoot(rand.New(rand.NewPCG(7, 7)), 0.5)
	assert.Equal(t, a, b)
	assert.NotEmpty(t, LadderLoot(rand.New(rand.NewPCG(1, 1)), 3))
}

func TestRollPet(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	n := 0
	for i := 0; i < 10000; i++ {
		if p, ok := RollPet(r, 0.1); ok {
			n++
			assert.Equal(t, Pet, p.Slot)
			assert.Empty(t, p.Affixes)
		}
	}
	assert.InDelta(t, 1000, n, 150)
}

func TestDescribe(t *testing.T) {
	assert.Equal(t, "+12% damage with replies", Affix{AffixReplies, 12}.Describe())
	assert.Equal(t, "Weak to replies", WeakReplies.Describe())
	assert.Empty(t, WeakNone.Describe())
	assert.Equal(t, "Legendary", Legendary.String())
	assert.Equal(t, "Ultimate", Ultimate.String())
}
