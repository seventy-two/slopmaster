package game

import (
	"fmt"
	"math"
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

func TestLadderGrows(t *testing.T) {
	prev := int64(0)
	for n := 0; n < 30; n++ {
		b := Ladder(n, WallStart)
		assert.Greater(t, b.HP, prev, "boss %d", n)
		assert.NotEmpty(t, b.Name)
		prev = b.HP
	}
	assert.Equal(t, "Boss 11", Ladder(10, WallStart).Name)
	assert.Equal(t, int64(200), Ladder(0, WallStart).HP, "boss 1")
	assert.Equal(t, int64(273), Ladder(9, WallStart).HP, "boss 10: the wall")
	assert.Equal(t, int64(2380), Ladder(19, WallStart).HP, "boss 20: ten past the wall")
	assert.Equal(t, int64(385), Ladder(19, Wall(5)).HP, "boss 20 after five raid kills")
}

func TestRaidNames(t *testing.T) {
	assert.Equal(t, "Raid boss 3", Raid(2).Name)
}

func TestRoster(t *testing.T) {
	defer SetRoster(DefaultRoster)
	assert.Error(t, SetRoster(Roster{}))
	require.NoError(t, SetRoster(Roster{
		Ladder: []BossDef{{ID: "a", Name: "Alpha", Blurb: "first"}, {ID: "b", Name: "Beta"}},
		Raid:   []BossDef{{ID: "x", Name: "Xerxes"}, {ID: "y", Name: "Ymir"}},
	}))
	assert.Equal(t, Boss{ID: "a", Name: "Alpha", HP: 200, Blurb: "first"}, Ladder(0, WallStart))
	assert.Equal(t, "Beta", Ladder(1, WallStart).Name)
	assert.Equal(t, "Alpha", Ladder(2, WallStart).Name, "no round number when the ladder comes back round")
	assert.Equal(t, LadderHP(3, WallStart), Ladder(2, WallStart).HP, "HP follows the place, not the boss")
	assert.Equal(t, "Ymir", Raid(1).Name)
	assert.Equal(t, "Xerxes", Raid(2).Name)
	assert.Equal(t, int64(RaidBaseHP), Raid(0).HP)
}

func TestVariants(t *testing.T) {
	b := Ladder(3, WallStart).With(Mecha)
	assert.Equal(t, "Mecha-Boss 4", b.Name)
	assert.InDelta(t, 2*Ladder(3, WallStart).HP, b.HP, 10)
	assert.Equal(t, Mecha, b.Variant)
	assert.InDelta(t, 0.3, b.Luck, 1e-9)
	assert.Equal(t, Ladder(3, WallStart), Ladder(3, WallStart).With(Normal))

	r := rand.New(rand.NewPCG(4, 2))
	got := map[Variant]int{}
	for i := 0; i < 100000; i++ {
		got[RollVariant(r)]++
	}
	assert.InDelta(t, 15000, got[Mega], 600)
	assert.InDelta(t, 8000, got[Mecha], 500)
	assert.InDelta(t, 5000, got[Nuclear], 400)
	assert.InDelta(t, 2000, got[Void], 250)
	assert.InDelta(t, 70000, got[Normal], 800)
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
	assert.Equal(t, "#e65a5a", Mythic.Color())
	assert.False(t, Eternal.Notable())
	assert.True(t, Mythic.Notable())
	assert.True(t, Ultimate.Notable())
	assert.Equal(t, "Unknown", Rarity(99).String())
}

func TestLoadoutOf(t *testing.T) {
	assert.Equal(t, Loadout{}, LoadoutOf(nil))
	assert.Equal(t, 60, LoadoutOf(&Weapon{Level: 3}).DamagePct, "+20% a level")
	assert.Equal(t, -20, LoadoutOf(&Weapon{Level: -2}).DamagePct, "curses stay -10% a level")
	assert.Equal(t, 30, LoadoutOf(&Weapon{Level: 3, Attr: AttrEnergy}).EnergyPct, "+10 bar a level (T3)")
	assert.InDelta(t, 190, AdrenalineCap(LoadoutOf(&Weapon{Level: 9, Attr: AttrEnergy})), 1e-9, "a Legendary Energy +9")
	assert.Equal(t, 60, LoadoutOf(&Weapon{Level: 3, Attr: AttrEnergy}).DamagePct, "and damage, like a plain weapon")
	assert.InDelta(t, 2.0, LoadoutOf(&Weapon{Level: 4, Attr: AttrLucky}).FindPct, 1e-9)
	assert.Equal(t, 25, LoadoutOf(&Weapon{Level: 5, Attr: AttrPoison}).PoisonPct)
	for _, a := range []Attr{AttrEnergy, AttrLucky, AttrPoison, AttrVampire} {
		assert.Equal(t, 60, LoadoutOf(&Weapon{Level: 3, Attr: a}).DamagePct, "%s: the level is damage too", a)
	}

	lo := LoadoutOf(&Weapon{Level: 6, Power: true, Slots: 11, PowerUps: []string{
		"damage", "damage", "damage5", "poison", "poison5", "vorpal", "lucky", "superlucky", "energy", "trophy"}})
	assert.Equal(t, 120, lo.DamagePct, "the level")
	assert.Equal(t, 10+10+50, lo.PowerDamagePct, "Damage power-ups multiply on top (R11)")
	assert.InDelta(t, 2.2*1.7, lo.GunMult(), 1e-9)
	assert.Equal(t, 60, lo.PoisonPct)
	assert.Equal(t, 1, lo.Vorpal)
	assert.InDelta(t, 4.0, lo.FindPct, 1e-9)
	assert.True(t, lo.SuperLucky)
	assert.Equal(t, 20, lo.EnergyPct)
	assert.InDelta(t, 0.25, lo.Trophy, 1e-9)
}

func TestAdrenaline(t *testing.T) {
	assert.InDelta(t, 100, AdrenalineCap(Loadout{}), 1e-9)
	assert.InDelta(t, 150, AdrenalineCap(Loadout{EnergyPct: 50}), 1e-9)
}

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

func TestNames(t *testing.T) {
	w := Item{Kind: KindWeapon, Rarity: Fabled, Weapon: &Weapon{Gun: "Minigun", Level: 3, Attr: AttrLucky}}
	assert.Equal(t, "Fabled Minigun", w.Name())
	assert.Contains(t, w.Lines()[0], "Unidentified")
	w.Weapon.Identified = true
	assert.Equal(t, "Lucky Minigun +3", w.Name())
	assert.Equal(t, []string{"+60% damage", "+1.5% chance a message to find something"}, w.Lines()[:2])

	c := Item{Kind: KindWeapon, Weapon: &Weapon{Gun: "Flak Cannon", Level: -2, Identified: true}}
	assert.Equal(t, "Flak Cannon -2", c.Name())
	assert.Equal(t, []string{"-20% damage", "Cursed: stuck in your hand until you use a Repair Kit"}, c.Lines())

	p := Item{Kind: KindWeapon, Rarity: Mythic, Weapon: &Weapon{Gun: "Railgun", Level: 5, Power: true, Slots: 10, PowerUps: []string{"damage"}, Identified: true}}
	assert.Equal(t, "Railgun of Power +5", p.Name())
	assert.Contains(t, p.Lines(), "Power-up slots: 1 of 10 used")
	assert.True(t, p.Notable())

	assert.Equal(t, "Red Key", Item{Kind: KindKey, Thing: "redkey"}.Name())
	assert.Equal(t, "Legendary pet", Item{Kind: KindPet, Rarity: Legendary}.Name())
	assert.True(t, Item{Kind: KindPet, Rarity: Junk}.Notable(), "every pet is news")
	assert.False(t, Item{Kind: KindPowerUp, Thing: "damage5", Rarity: Ultimate}.Notable())
	assert.Equal(t, "weapon", w.Slot())
	assert.Equal(t, "", Item{Kind: KindKit}.Slot())
}

func TestThings(t *testing.T) {
	for id, th := range Things {
		assert.NotEmpty(t, th.Name, id)
		assert.NotEmpty(t, th.Desc, id)
		switch th.Kind {
		case KindPowerUp:
			assert.Positive(t, th.Cap, id)
		case KindChest:
			_, rich := RichChests[id]
			if _, tiered := TieredCrates[id]; id != "welcome" && !tiered && !rich { // the Welcome Pack and tiered crates need no key
				assert.Equal(t, KindKey, Things[th.Key].Kind, id)
			}
		case KindArtefact:
			assert.Positive(t, th.Cost, id)
			assert.LessOrEqual(t, float64(th.Cost), 2.0*MaxAdrenaline, id) // the most five Energy power-ups hold
			assert.NotEmpty(t, th.Effect, id)
			if th.Effect == EffectDamage {
				assert.Greater(t, th.Boost, 1, id)
			}
		}
	}
	for _, table := range [][]weighted{powerUpTable, extraTable, artefactTable} {
		for _, e := range table {
			if e.id != "powerup" && e.id != "artefact" {
				_, ok := Things[e.id]
				assert.True(t, ok, e.id)
			}
		}
	}
}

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

func TestOpenChest(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	a := OpenChest(r, "artchest", 1, 0)
	require.Len(t, a, 1)
	assert.Equal(t, KindArtefact, a[0].Kind)
	assert.Len(t, OpenChest(r, "pupchest", 1, 0), 3)
	c := OpenChest(r, "crate", 1, 0)
	require.Len(t, c, 1)
	assert.False(t, c[0].Weapon.Cursed())
	assert.True(t, c[0].Weapon.Identified)
	assert.Nil(t, OpenChest(r, "nothing", 1, 0))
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
	assert.Equal(t, []string{"Still looking", "Cosmetic. Only its owner drops it, and hardly ever."}, p.Lines())
	assert.Equal(t, "Legendary pet", Item{Kind: KindPet, Rarity: Legendary}.Name(), "pets from before")
}

func TestDescribe(t *testing.T) {
	assert.Equal(t, "Legendary", Legendary.String())
	assert.Equal(t, "Ultimate", Ultimate.String())
}

func TestSellValue(t *testing.T) {
	assert.Equal(t, int64(1), SellValue(Item{Kind: KindWeapon, Rarity: Junk, Weapon: &Weapon{}}))
	assert.Equal(t, int64(200+30), SellValue(Item{Kind: KindWeapon, Rarity: Mythic,
		Weapon: &Weapon{Power: true, Identified: true, Slots: 10, PowerUps: []string{"damage", "damage", "lucky"}}}))
	assert.Equal(t, int64(5000), SellValue(Item{Kind: KindWeapon, Rarity: Ultimate, Weapon: &Weapon{Identified: true}}))
	assert.Equal(t, int64(3750), SellValue(Item{Kind: KindWeapon, Rarity: Ultimate, Weapon: &Weapon{}}), "unidentified: a quarter off")
	assert.Zero(t, SellValue(Item{Kind: KindPet, Rarity: Ultimate}), "pets aren't for sale")
	for id := range Things {
		assert.Positive(t, SellValue(Item{Kind: Things[id].Kind, Thing: id}), id)
	}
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

func TestRaidSize(t *testing.T) {
	for n := range 20 {
		assert.Equal(t, int64(RaidBaseHP), Raid(n).HP, "every raid boss starts from the base")
	}
	assert.Equal(t, int64(2*RaidBaseHP), Raid(0).Scaled(2).HP)
	assert.Equal(t, Raid(0).HP, Raid(0).Scaled(0).HP)
	h := int64(3600)
	// T5's table (with T7's 1.1 on target).
	assert.Equal(t, RaidSizeMax, NextRaidSize(60, 1), "dead in a minute: x2 (R3)")
	assert.Equal(t, RaidSizeMax, NextRaidSize(30*60, 1), "dead in half an hour: x2")
	assert.Equal(t, RaidSizeMax, NextRaidSize(90*60, 1), "x2.57 is held to x2")
	assert.InDelta(t, 1.1*3.5/2.5, NextRaidSize(2*h+h/2, 1), 1e-9)
	assert.InDelta(t, 1.1*1.5*3.5/3.5, NextRaidSize(3*h+h/2, 1.5), 1e-9, "a Mega killed on target: its damage counts 1.5 plain bosses (R3)")
	assert.Equal(t, RaidSizeMax, NextRaidSize(3*h+h/2, 2), "a Mecha killed on target: x2.2, held to x2")
	assert.InDelta(t, 1.1, NextRaidSize(3*h+h/2, 1), 1e-9, "on target")
	assert.InDelta(t, 1.1*0.8, NextRaidSize(3*h+h/2, 0.8), 1e-9, "on target but 80% done: it shrinks (B4)")
	assert.InDelta(t, 1.1*0.6*3.5/4, NextRaidSize(5*h, 0.6), 1e-9, "tired out: four hours at most")
	assert.Equal(t, RaidSizeMin, NextRaidSize(5*h, 0.28), "tired out 28% done: x0.27 is held to x0.5")
	assert.Equal(t, RaidSizeMin, NextRaidSize(10*h, 0), "nobody played: a half (R3)")
	assert.Equal(t, 0.5, RaidSizeMin)
	assert.Equal(t, 2.0, RaidSizeMax)
	assert.Equal(t, RaidSizeMax, NextRaidSize(-5, 1), "a clock skew counts as quick")
}

// TestFatigue: a raid boss keeps all its HP to 3 hours old, loses it evenly
// to 4, then has none (at least 1 HP).
func TestFatigue(t *testing.T) {
	h := int64(3600)
	assert.Equal(t, 1.0, Fatigue(0))
	assert.Equal(t, 1.0, Fatigue(3*h))
	assert.InDelta(t, 0.5, Fatigue(3*h+h/2), 1e-9)
	assert.Equal(t, 0.0, Fatigue(4*h))
	assert.Equal(t, 0.0, Fatigue(40*h))
	b := Boss{HP: 1000}
	assert.Equal(t, int64(1000), b.Tired(h).HP)
	assert.Equal(t, int64(500), b.Tired(3*h+h/2).HP)
	assert.Equal(t, int64(1), b.Tired(5*h).HP)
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

func TestStrongerPoison(t *testing.T) {
	lo := LoadoutOf(&Weapon{Power: true, Slots: 10, PowerUps: []string{"poison", "poison5", "poisonp", "poisonpp"}})
	assert.Equal(t, 10+50+100+200, lo.PoisonPct)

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

// TestWall: up to the wall each ladder boss is LadderRate tougher than the
// last, past it WallRate times that; raid kills move the wall.
func TestWall(t *testing.T) {
	assert.Equal(t, WallStart, Wall(0))
	assert.Equal(t, WallStart+3*WallPerRaid, Wall(3))
	assert.Equal(t, int64(LadderBaseHP), LadderHP(1, Wall(0)))
	for b := 2; b <= 60; b++ {
		ratio := float64(LadderHP(b, 10)) / float64(LadderHP(b-1, 10))
		want := LadderRate
		if b > 10 {
			want *= WallRate
		}
		assert.InDelta(t, want, ratio, 0.01, "boss %d", b)
	}
	assert.Less(t, LadderHP(30, Wall(5)), LadderHP(30, Wall(0)), "a moved wall makes bosses cheaper")
	assert.Equal(t, LadderHP(12, 10), Ladder(11, 10).HP)
	assert.Equal(t, int64(HPCap), LadderHP(100000, 10), "capped")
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

// TestCrits: the crit set (15 Dec 2026) raises the chance and the size.
func TestCrits(t *testing.T) {
	m := Msg{Chars: 100}
	assert.Equal(t, 5.0, CritChance(Loadout{}))
	w := &Weapon{Power: true, Level: 5, Attr: AttrKeen, Identified: true,
		PowerUps: []string{"crit", "crit", "critdmg", "supercrit", "megacrit", "megacritdmg"},
		Uniques:  []string{"overkill"}}
	lo := LoadoutOf(w)
	assert.Equal(t, 5+10+8+10+20, int(CritChance(lo)), "base + Keen +5 + 2 Crit (+4% each, R11) + Super + Mega")
	assert.Equal(t, 50+100+200+OverkillPct, lo.CritDmgPct)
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

// Review 3 (16 Dec 2026).
func TestLuckPastFull(t *testing.T) {
	mythicPlus := func(luck float64) float64 {
		c := RarityChances(luck)
		return c[Mythic] + c[Ancient] + c[Legendary] + c[Ultimate]
	}
	assert.InDelta(t, 0.0375, mythicPlus(1), 1e-9)
	assert.InDelta(t, 0.0375*1.1, mythicPlus(1.25), 1e-9, "a Trophy past 100%: 10% likelier")
	assert.InDelta(t, 0.0375*1.42, mythicPlus(2.05), 1e-9, "a Void boss and a Trophy")
}

func TestTraitsForLoadouts(t *testing.T) {
	tr := Traits{Weak: []Trait{TraitPoison}, Resist: []Trait{TraitCrit}}
	assert.Equal(t, 0.5, tr.MultFor(TraitCrit, Loadout{}))
	assert.Equal(t, 1.0, tr.MultFor(TraitCrit, Loadout{Opportunist: true}))
	assert.Equal(t, 2.0, tr.MultFor(TraitPoison, Loadout{Opportunist: true}))
	assert.Equal(t, 2.0, tr.MultFor(TraitCrit, Loadout{Analyser: true}))
	assert.Equal(t, 3.0, tr.MultFor(TraitEcho, Loadout{Analyser: true, Weakspot: true}))
}

func TestExpected(t *testing.T) {
	plain := Loadout{}
	assert.InDelta(t, 0.95+0.05*2, Expected(plain), 1e-9, "base crits only")
	poison := Loadout{PoisonPct: 100}
	assert.InDelta(t, 2*Expected(plain), Expected(poison), 1e-9)
	mega := Loadout{EchoPct: 50, MegaEcho: true}
	some := Loadout{EchoPct: 50}
	assert.Greater(t, Expected(mega), Expected(some))
	chain := Loadout{ChainCrit: true}
	assert.InDelta(t, 0.95+0.05*2*2.5, Expected(chain), 1e-9)
	w := &Weapon{Level: 2, Identified: true}
	assert.InDelta(t, w.DPC(11)*1.05, w.AllIn(11), 1e-9)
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

// TestPool: with a pool, the ladder and the raids each meet every boss once
// a pass, in a fixed shuffled order, never the same boss twice running.
func TestPool(t *testing.T) {
	defer SetRoster(DefaultRoster)
	var pool []BossDef
	for i := range 7 {
		pool = append(pool, BossDef{ID: fmt.Sprint(i), Name: fmt.Sprint("B", i)})
	}
	require.NoError(t, SetRoster(Roster{Pool: pool}))
	for pass := range 5 {
		seen := map[string]bool{}
		for i := range 7 {
			seen[Ladder(pass*7+i, WallStart).ID] = true
		}
		assert.Len(t, seen, 7, "every boss once a pass")
	}
	for n := 1; n < 70; n++ {
		assert.NotEqual(t, Ladder(n-1, WallStart).ID, Ladder(n, WallStart).ID)
		assert.NotEqual(t, Raid(n-1).ID, Raid(n).ID)
	}
	assert.Equal(t, Ladder(12, WallStart), Ladder(12, WallStart), "fixed")
	same := 0
	for n := range 70 {
		if Ladder(n, WallStart).ID == Raid(n).ID {
			same++
		}
	}
	assert.Less(t, same, 30, "the ladder and the raids are shuffled apart")
}

// TestStrongRaids: every sixth raid boss is Mecha or better.
func TestStrongRaids(t *testing.T) {
	assert.False(t, StrongRaid(0))
	assert.True(t, StrongRaid(5))
	assert.True(t, StrongRaid(11))
	r := rand.New(rand.NewPCG(1, 2))
	for range 1000 {
		v := RollStrongVariant(r)
		assert.Contains(t, []Variant{Mecha, Nuclear, Void}, v)
	}
}

func TestRaidOutcomes(t *testing.T) {
	assert.Equal(t, Killed, OutcomeOf(1))
	assert.Equal(t, Killed, OutcomeOf(0.6))
	assert.Equal(t, Wounded, OutcomeOf(0.59))
	assert.Equal(t, Wounded, OutcomeOf(0.3))
	assert.Equal(t, Escaped, OutcomeOf(0.29))
	assert.Equal(t, int64(1250), Killed.XP(1250, 0.7))
	assert.Equal(t, int64(625), Wounded.XP(1250, 0.4))
	assert.Equal(t, int64(125), Escaped.XP(1250, 0.1))
	assert.Equal(t, int64(0), Escaped.XP(1250, 0))
	assert.Equal(t, 2, Killed.WallMove())
	assert.Equal(t, 1, Wounded.WallMove())
	assert.Equal(t, 0, Escaped.WallMove())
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
