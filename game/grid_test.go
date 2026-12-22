package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func allNodes() []int {
	all := make([]int, GridNodeCount())
	for i := range all {
		all[i] = i
	}
	return all
}

func nodeOf(t *testing.T, id string) int {
	t.Helper()
	for i := range gridNodes {
		if gridNodes[i].ID == id {
			return i
		}
	}
	t.Fatalf("no node %q", id)
	return -1
}

// TestGridBoard: the board file and the tables agree, and all of it can be
// reached from every start.
func TestGridBoard(t *testing.T) {
	seen := map[string]int{}
	owned := map[int]bool{}
	for i, n := range gridNodes {
		seen[n.Kind+":"+n.ID]++
		owned[i] = n.Kind == GridLock
		switch n.Kind {
		case GridStatNode:
			require.Contains(t, statAt, n.ID)
		case GridAbNode:
			require.Contains(t, abilityAt, Ability(n.ID))
		}
	}
	for _, a := range GridAbilities {
		assert.Equal(t, 1, seen["ability:"+string(a.ID)], a.Name)
	}
	for i, s := range GridStarts {
		require.GreaterOrEqual(t, GridStartNode(i), 0, s.Name)
		ways := GridWays(owned, GridStartNode(i))
		for n := range gridNodes {
			_, _, ok := ways.To(n)
			require.True(t, ok, "%s to %d", s.Name, n)
		}
	}
}

// TestGridLocks: every big ability is behind a lock.
func TestGridLocks(t *testing.T) {
	ways := GridWays(map[int]bool{}, GridStartNode(0))
	for _, a := range GridAbilities {
		_, steps, ok := ways.To(nodeOf(t, string(a.ID)))
		assert.Equal(t, !a.Big, ok, a.Name)
		if ok {
			assert.Positive(t, steps)
		}
	}
}

func TestGridWays(t *testing.T) {
	from := GridStartNode(0)
	to := nodeOf(t, "heavyrounds")
	path, steps, ok := GridWays(map[int]bool{from: true}, from).To(to)
	require.True(t, ok)
	assert.Equal(t, to, path[len(path)-1])
	assert.Equal(t, steps, GridSpent(path))
	owned := map[int]bool{from: true}
	for _, i := range path {
		owned[i] = true
	}
	_, back, ok := GridWays(owned, to).To(from)
	assert.True(t, ok)
	assert.Zero(t, back, "walking back is free")
}

// TestGridBalance: the damage nodes together about double a good gun, before
// abilities, and a level 93 player's share of them is a tenth or so.
func TestGridBalance(t *testing.T) {
	gun := &Weapon{Identified: true, Power: true, Level: 9, Slots: 14, PowerUps: []string{
		"damage5", "damage5", "damage", "damage", "poison5", "poisonp", "poisonpp", "crit", "crit", "supercrit", "critdmg", "echop", "echop", "vorpal"}}
	var stats []int
	for i, n := range gridNodes {
		if n.Kind == GridStatNode {
			stats = append(stats, i)
		}
	}
	ratio := gun.AllIn(93, GridOf(stats)) / gun.AllIn(93)
	t.Logf("all stat nodes: x%.2f; with abilities x%.2f", ratio, gun.AllIn(93, GridOf(allNodes()))/gun.AllIn(93))
	assert.InDelta(t, 2, ratio, 0.25)
}

func TestGridEffects(t *testing.T) {
	g := GridOf([]int{nodeOf(t, "heavyrounds"), nodeOf(t, "thickskin"), nodeOf(t, "secondpocket"), nodeOf(t, "slowclock")})
	assert.Equal(t, 12.0, g.Damage)
	assert.Equal(t, 150.0, g.HP)
	assert.InDelta(t, 1.12, Loadout{}.WithGrid(g).GunMult(), 1e-9)
	assert.Equal(t, 112.0, AdrenalineCap(Loadout{}.WithGrid(g)))
	each, most := g.ArtefactSecs()
	assert.Equal(t, int64(5400), each)
	assert.Equal(t, int64(10800), most)
	assert.False(t, g.Has(Hoarder))

	full := GridOf(allNodes())
	for _, a := range GridAbilities {
		assert.True(t, full.Has(a.ID), a.Name)
	}
	assert.Less(t, full.Guard, 25.0)
	assert.Equal(t, 45, full.ArtefactCost(50))
	assert.InDelta(t, 0.6, full.Rally(9), 1e-9)
	assert.InDelta(t, 2*MegaVorpalChance, Loadout{}.WithGrid(full).MegaOdds(), 1e-9)
	w := &Weapon{Power: true, Identified: true, Slots: 1, PowerUps: []string{"damage"}}
	ok, _ := CanSlotWith(w, "crit", full.ExtraSlots())
	assert.True(t, ok)
	assert.Equal(t, 1.0, SphereChance(Void))
	assert.Zero(t, SphereChance(Normal))
	for _, s := range Shop {
		it := Item{Kind: Things[s.Thing].Kind, Thing: s.Thing}
		assert.Greater(t, s.Price, full.SellValue(it), s.Thing)
	}
}
