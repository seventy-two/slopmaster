package game

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRollExtra(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	kinds := map[Kind]int{}
	for i := 0; i < 10000; i++ {
		kinds[RollExtra(r, false, false).Kind]++
	}
	assert.Zero(t, kinds[KindChest], "no chests without Super Lucky")
	assert.Greater(t, kinds[KindPowerUp], 5000)
	assert.Positive(t, kinds[KindKit])
	assert.Positive(t, kinds[KindKey])
	kinds = map[Kind]int{}
	for i := 0; i < 10000; i++ {
		kinds[RollExtra(r, true, false).Kind]++
	}
	assert.InDelta(t, 1850, kinds[KindChest], 200) // (100+60+40)/1081 since R8
}

func TestRepairKitsWhenCursed(t *testing.T) {
	share := func(cursed bool) float64 {
		r := rand.New(rand.NewPCG(2, 3))
		n := 0
		for i := 0; i < 100000; i++ {
			if RollExtra(r, true, cursed).Thing == "repair" {
				n++
			}
		}
		return float64(n) / 100000
	}
	assert.InDelta(t, 20.0/1081, share(false), 0.003, "about 2% (T11 halved it, R8 cut it to 20)")
	assert.InDelta(t, 80.0/1141, share(true), 0.006, "about 7% while cursed")

	// Per kill of your own boss (one extra, then 50%, 25%... about 1.63 extras).
	kills := func(cursed bool) float64 {
		r := rand.New(rand.NewPCG(9, 1))
		n := 0
		for i := 0; i < 100000; i++ {
			for _, it := range LadderLoot(r, 0, 0, Ladder(0, WallStart), cursed, 0) {
				if it.Thing == "repair" {
					n++
				}
			}
		}
		return float64(n) / 100000
	}
	// 14 Dec 2026: more Artefact Chests and loose artefacts made the table bigger.
	// 16 Dec 2026: a guaranteed extra and a halving chain of more.
	// Season 3 (R8): Repair Kits 75 -> 20.
	assert.InDelta(t, 0.030, kills(false), 0.006, "about 1 in 33")
	assert.InDelta(t, 0.114, kills(true), 0.012, "about one kill in nine while cursed")
}

func TestLoot(t *testing.T) {
	a := RaidLoot(rand.New(rand.NewPCG(7, 7)), 0.5, 0, Raid(0), false, 1)
	b := RaidLoot(rand.New(rand.NewPCG(7, 7)), 0.5, 0, Raid(0), false, 1)
	assert.Equal(t, a, b, "deterministic")
	assert.Equal(t, KindWeapon, a[0].Kind)
	l := LadderLoot(rand.New(rand.NewPCG(1, 1)), 3, 0, Ladder(3, WallStart), false, 0)
	assert.Equal(t, KindWeapon, l[0].Kind)
}

func TestPets(t *testing.T) {
	count := func(boss Boss) int {
		r := rand.New(rand.NewPCG(5, 6))
		n := 0
		for i := 0; i < 200000; i++ {
			for _, it := range LadderLoot(r, 0, 0, boss, false, 0) {
				if it.Kind == KindPet {
					n++
					assert.Equal(t, "Bush's WMD", it.Name())
					assert.Equal(t, "pet-bush", it.Thing)
					assert.True(t, it.Notable())
				}
			}
		}
		return n
	}
	assert.Zero(t, count(Ladder(0, WallStart)), "placeholder bosses have no pets")
	bush := Ladder(0, WallStart)
	bush.Pet = &PetDef{ID: "pet-bush", Name: "Bush's WMD", Blurb: "Still looking"}
	assert.InDelta(t, 500, count(bush), 80, "1 in 400")
	assert.InDelta(t, 1300, count(bush.With(Void)), 150, "Void: x2.6")

	p := PetOf(bush.Pet)
	assert.Equal(t, []string{"Still looking", "Just for show. Only its own boss drops it, and hardly ever."}, p.Lines())
	assert.Equal(t, "Legendary pet", Item{Kind: KindPet, Rarity: Legendary}.Name(), "pets from before")
}

func TestHelpOddsMatchRolls(t *testing.T) {
	for _, luck := range []float64{0, 0.5, 1} {
		ch := RarityChances(luck)
		sum := 0.0
		for _, p := range ch {
			sum += p
		}
		assert.InDelta(t, 1, sum, 1e-9)
		r := rand.New(rand.NewPCG(3, 4))
		counts := make([]float64, len(ch))
		const n = 400000
		for range n {
			counts[RollRarity(r, luck)]++
		}
		for i := range ch {
			assert.InDelta(t, ch[i], counts[i]/n, 0.003, "luck %v rarity %d", luck, i)
		}
	}
	assert.InDelta(t, 0.45, RarityChances(0)[Junk], 1e-9)
	assert.InDelta(t, 0.0025, RarityChances(1)[Ultimate], 1e-9, "luck 1 is 2.5x")

	sum := 0.0
	for _, o := range ExtraOdds(true) {
		sum += o.P
	}
	assert.InDelta(t, 1, sum, 1e-9)
	assert.Greater(t, ExtraOdds(true)[1].P, ExtraOdds(false)[1].P, "Repair Kits while cursed")
}

// TestRaidLootBoost: raid weapons are RaidRarityBoost times likelier to be
// rare (never below Superior) and raids always drop 2-4 extras, more with
// luck.
func TestRaidLootBoost(t *testing.T) {
	ch := RarityChancesBoosted(0, RaidRarityBoost)
	assert.Zero(t, ch[Junk])
	assert.Zero(t, ch[Common])
	assert.InDelta(t, 0.06, ch[Mythic]+ch[Ancient]+ch[Legendary]+ch[Ultimate], 1e-9)
	full := RarityChancesBoosted(1, RaidRarityBoost)
	assert.InDelta(t, 0.15, full[Mythic]+full[Ancient]+full[Legendary]+full[Ultimate], 1e-9)

	r := rand.New(rand.NewPCG(3, 4))
	counts := map[int]int{}
	sum := func(luck float64) float64 {
		total := 0
		for range 20000 {
			loot := RaidLoot(r, luck, 0, Raid(0), false, 1)
			require.GreaterOrEqual(t, loot[0].Rarity, Superior)
			extras := 0
			for _, it := range loot[1:] {
				if it.Kind != KindPet {
					extras++
				}
			}
			counts[extras]++
			total += extras
		}
		return float64(total) / 20000
	}
	low, high := sum(0), sum(1)
	assert.InDelta(t, 2.35, low, 0.03)
	assert.InDelta(t, 3.25, high, 0.03)
	for n := range counts {
		assert.True(t, n >= 2 && n <= 4, "extras %d", n)
	}
}

func TestExtractorIsMegaRare(t *testing.T) {
	var ex, mega float64
	for _, o := range ExtraOdds(false) {
		if o.ID == "extractor" {
			ex = o.P
		}
		if o.ID == "powerup" {
			for _, p := range PowerUpOdds() {
				if p.ID == "megavorpal" {
					mega = o.P * p.P
				}
			}
		}
	}
	assert.InEpsilon(t, mega, ex, 0.2, "about as rare in an extra as a Mega power-up")
}

// TestLadderExtrasHalve: one extra always, then 50%, 25%, ... until a miss.
func TestLadderExtrasHalve(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	counts := map[int]int{}
	const n = 20000
	for range n {
		x := 0
		for _, it := range LadderLoot(r, 0, 0, Ladder(0, WallStart), false, 0) {
			if it.Kind != KindWeapon && it.Kind != KindPet {
				x++
			}
		}
		require.GreaterOrEqual(t, x, 1, "always at least one")
		counts[x]++
	}
	assert.InDelta(t, 0.5, float64(counts[1])/n, 0.02, "half stop at one")
	assert.InDelta(t, 0.375, float64(counts[2])/n, 0.02, "then 50% x 75%")
}

// TestFewerKits (R8): Repair Kits and Medkits drop less, and Medkits cost
// more in the shop.
func TestFewerKits(t *testing.T) {
	odds := map[string]float64{}
	for _, o := range ExtraOdds(false) {
		odds[o.ID] = o.P
	}
	assert.InDelta(t, 20.0/1081, odds["repair"], 1e-9)
	assert.InDelta(t, 30.0/1081, odds["medkit"], 1e-9)
	assert.Equal(t, int64(250), Price("medkit"))
	assert.Equal(t, int64(60), Price("repair"))
	n := 0
	for _, id := range WelcomePack {
		if id == "medkit" {
			n++
		}
	}
	assert.Equal(t, 5, n, "the Welcome Pack keeps its five")
}
