package game

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
)

// The Slop Grid (Season 3, 22 Dec 2026, the user's pick after five drafts):
// one shared board in the spirit of FFX's Sphere Grid. A player picks one of
// six starts and walks, a step a level. The layout (grid.json) was drawn once
// by a generator; players' nodes are saved by number, so never re-export it
// during a season.

// GridJSON is the board as the page draws it: nodes, edges, clusters, labels.
//
//go:embed grid.json
var GridJSON []byte

// Kinds of node.
const (
	GridStatNode = "stat"    // a small bonus: a step
	GridAbNode   = "ability" // a named ability: a step
	GridBead     = "bead"    // free to pass
	GridLock     = "lock"    // opened with a Key Sphere, for good
	GridStart    = "start"
)

// GridNode is one node of the board.
type GridNode struct {
	Kind string `json:"k"`
	ID   string `json:"id"`  // the stat, ability or start
	Big  bool   `json:"big"` // a stat worth double
}

// gridNodes is the board and gridAdj its paths; gridStarts the starts' nodes,
// in GridStarts' order.
var gridNodes, gridAdj, gridStarts = loadGrid()

func loadGrid() ([]GridNode, [][]int, []int) {
	var b struct {
		Nodes []GridNode `json:"nodes"`
		Edges []struct{ A, B int }
	}
	if err := json.Unmarshal(GridJSON, &b); err != nil {
		panic(fmt.Errorf("grid.json: %w", err))
	}
	adj := make([][]int, len(b.Nodes))
	for _, e := range b.Edges {
		adj[e.A] = append(adj[e.A], e.B)
		adj[e.B] = append(adj[e.B], e.A)
	}
	starts := make([]int, len(GridStarts))
	for i, s := range GridStarts {
		starts[i] = -1
		for n, node := range b.Nodes {
			if node.Kind == GridStart && node.ID == s.ID {
				starts[i] = n
			}
		}
	}
	return b.Nodes, adj, starts
}

// GridKind is a family of bonuses, by the page's colours.
type GridKind int

const (
	GridArtefacts GridKind = iota
	GridDamage
	GridCrits
	GridPoison
	GridHealth
	GridLoot
	GridCentre
)

// GridStat is what a kind of small node gives.
type GridStat struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Per  float64  `json:"per"` // a node; a big one twice this
	Unit string   `json:"unit"`
	Kind GridKind `json:"kind"`
	add  func(*Grid, float64)
}

// GridStats are the small nodes. The damage ones (damage, crits, echoes and
// poison) are sized so that the whole board, over 500 steps, about doubles a
// good gun's damage before abilities (TestGridBalance).
var GridStats = []GridStat{
	{"bar", "Adrenaline bar", 1, "", GridArtefacts, func(g *Grid, v float64) { g.Bar += v }},
	{"time", "Artefact time", 1, "%", GridArtefacts, func(g *Grid, v float64) { g.Time += v }},
	{"damage", "Gun damage", 0.5, "%", GridDamage, func(g *Grid, v float64) { g.Damage += v }},
	{"critdmg", "Crit damage", 1, "%", GridCrits, func(g *Grid, v float64) { g.CritDmg += v }},
	{"crit", "Crit chance", 0.1, "%", GridCrits, func(g *Grid, v float64) { g.Crit += v }},
	{"echo", "Echo chance", 0.1, "%", GridCrits, func(g *Grid, v float64) { g.Echo += v }},
	{"poison", "Poison damage", 0.5, "%", GridPoison, func(g *Grid, v float64) { g.Poison += v }},
	{"hp", "Max HP", 10, "", GridHealth, func(g *Grid, v float64) { g.HP += v }},
	{"guard", "Damage from attacks", -0.2, "%", GridHealth, func(g *Grid, v float64) { g.Guard -= v }},
	{"regen", "HP regen", 2, "%", GridHealth, func(g *Grid, v float64) { g.Regen += v }},
	{"luck", "Drop luck", 0.5, "%", GridLoot, func(g *Grid, v float64) { g.Luck += v }},
	{"coins", "Slopcoin", 1, "%", GridLoot, func(g *Grid, v float64) { g.Coins += v }},
}

// Ability is a named node's effect.
type Ability string

// The abilities the rules ask about; the rest are bigger helpings of a stat.
const (
	ExtraBarrel  Ability = "extrabarrel"
	FirstStrike  Ability = "firststrike"
	Finisher     Ability = "finisher" // "Coup de Grâce" to players: the Finisher is a raid's last hit
	GiantKiller  Ability = "giantkiller"
	Climber      Ability = "climber"
	LoadedDice   Ability = "loadeddice"
	LoudEcho     Ability = "loudecho"
	VorpalLuck   Ability = "vorpalluck"
	Lingering    Ability = "lingering"
	Outbreak     Ability = "outbreak"
	Barbs        Ability = "barbs"
	Unbroken     Ability = "unbroken"
	Bloodthirst  Ability = "bloodthirst"
	LightSleeper Ability = "lightsleeper"
	FieldMedic   Ability = "fieldmedic"
	DeepPockets  Ability = "deeppockets"
	Haggler      Ability = "haggler"
	Smelter      Ability = "smelter"
	Locksmith    Ability = "locksmith"
	Thrift       Ability = "thrift"
	RallyCry     Ability = "rallycry"
	Hoarder      Ability = "hoarder"
	Slopageddon  Ability = "slopageddon"
)

// Ability sizes.
const (
	FinisherBelow     = 0.20
	FinisherMult      = 1.25
	GiantKillerMult   = 1.15
	ClimberMult       = 1.15
	LoudEchoMult      = 1.15
	VorpalLuckMult    = 1.10
	LingeringMult     = 1.30 // all of its ticks together
	OutbreakShare     = 0.5
	BarbsMult         = 1.25
	BloodthirstMult   = 1.20
	LightSleeperSecs  = 60 * 60
	HagglerPct        = 15
	SmelterMult       = 1.15
	LocksmithChance   = 0.10
	ThriftCost        = 5
	RallyCryPerPlayer = 0.02
	HoarderHours      = 3
	SlopageddonMult   = 2
)

// GridAbility is a named node.
type GridAbility struct {
	ID   Ability  `json:"id"`
	Name string   `json:"name"`
	Text string   `json:"text"`
	Kind GridKind `json:"kind"`
	Big  bool     `json:"big,omitempty"` // behind a lock
	add  func(*Grid)
}

// GridAbilities are the named nodes.
var GridAbilities = []GridAbility{
	{ID: ExtraBarrel, Name: "Extra Barrel", Text: "+1 power-up slot on any Weapon of Power you wear", Kind: GridDamage, Big: true},
	{ID: "heavyrounds", Name: "Heavy Rounds", Text: "+12% gun damage", Kind: GridDamage, add: func(g *Grid) { g.Damage += 12 }},
	{ID: FirstStrike, Name: "First Strike", Text: "Your first message on each raid boss hits twice", Kind: GridDamage},
	{ID: Finisher, Name: "Coup de Grâce", Text: "+25% damage to bosses below 20% HP", Kind: GridDamage},
	{ID: GiantKiller, Name: "Giant Killer", Text: "+15% damage to raid bosses", Kind: GridDamage},
	{ID: Climber, Name: "Climber", Text: "+15% damage to your own boss", Kind: GridDamage},
	{ID: LoadedDice, Name: "Loaded Dice", Text: "Your echoes can crit", Kind: GridCrits, Big: true},
	{ID: "sharpeye", Name: "Sharp Eye", Text: "+4% crit chance", Kind: GridCrits, add: func(g *Grid) { g.Crit += 4 }},
	{ID: "deepcut", Name: "Deep Cut", Text: "+30% crit damage", Kind: GridCrits, add: func(g *Grid) { g.CritDmg += 30 }},
	{ID: LoudEcho, Name: "Loud Echo", Text: "Echoes hit 15% harder", Kind: GridCrits},
	{ID: VorpalLuck, Name: "Vorpal Luck", Text: "Vorpals come up 10% more often", Kind: GridCrits},
	{ID: Lingering, Name: "Lingering", Text: "Your poison lasts twice as long and does 30% more damage in total", Kind: GridPoison, Big: true},
	{ID: "strongbatch", Name: "Strong Batch", Text: "+12% poison damage", Kind: GridPoison, add: func(g *Grid) { g.Poison += 12 }},
	{ID: Outbreak, Name: "Outbreak", Text: "When a raid boss goes, half the poison you had left on her moves to the next", Kind: GridPoison},
	{ID: Barbs, Name: "Barbs", Text: "+25% Thorns damage", Kind: GridPoison},
	{ID: Unbroken, Name: "Unbroken", Text: "Survive one rage from each raid boss", Kind: GridHealth, Big: true},
	{ID: "thickskin", Name: "Thick Skin", Text: "+150 max HP", Kind: GridHealth, add: func(g *Grid) { g.HP += 150 }},
	{ID: "braced", Name: "Braced", Text: "Attacks take 5% less off you", Kind: GridHealth, add: func(g *Grid) { g.Guard += 5 }},
	{ID: Bloodthirst, Name: "Bloodthirst", Text: "+20% Vampire healing", Kind: GridHealth},
	{ID: LightSleeper, Name: "Light Sleeper", Text: "Your knockouts last an hour less", Kind: GridHealth},
	{ID: FieldMedic, Name: "Field Medic", Text: "Using a Medkit on yourself also blocks the next attack on you (not a rage)", Kind: GridHealth},
	{ID: DeepPockets, Name: "Deep Pockets", Text: "One more drop from every boss on your ladder", Kind: GridLoot, Big: true},
	{ID: "magpie", Name: "Magpie", Text: "+8% drop luck", Kind: GridLoot, add: func(g *Grid) { g.Luck += 8 }},
	{ID: Haggler, Name: "Haggler", Text: "Guns sell for 15% more", Kind: GridLoot},
	{ID: Smelter, Name: "Smelter", Text: "What you put in the Melting Pot is worth 15% more points", Kind: GridLoot},
	{ID: Locksmith, Name: "Locksmith", Text: "1 chest in 10 lets you keep its key", Kind: GridLoot},
	{ID: "slowclock", Name: "Slow Clock", Text: "Your artefacts last 50% longer", Kind: GridArtefacts, Big: true, add: func(g *Grid) { g.Time += 50 }},
	{ID: "secondpocket", Name: "Second Pocket", Text: "+12 adrenaline bar", Kind: GridArtefacts, add: func(g *Grid) { g.Bar += 12 }},
	{ID: Thrift, Name: "Thrift", Text: "Artefacts hold 5 less adrenaline", Kind: GridArtefacts},
	{ID: RallyCry, Name: "Rally Cry", Text: "Rally gives you 2% more for each person, up to 60% in all", Kind: GridArtefacts},
	{ID: Hoarder, Name: "Hoarder", Text: "The same artefact can stack to 3 hours, not 2", Kind: GridArtefacts},
	{ID: Slopageddon, Name: "Slopageddon", Text: "Mega Vorpals come up twice as often", Kind: GridCentre, Big: true},
}

// GridClass is a place to start, which the page asks for before it shows the
// board (22 Dec 2026, the user).
type GridClass struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Kind GridKind `json:"kind"`
	Text string   `json:"text"`
}

// GridStarts are the six classes, in the picker's order.
var GridStarts = []GridClass{
	{"gunner", "Gunner", GridDamage, "Hits harder. Gun damage first, with an extra power-up slot to aim for."},
	{"trickster", "Trickster", GridCrits, "Lives on lucky rolls: crits, echoes and Vorpals."},
	{"plague", "Plague", GridPoison, "Lets the poison do the work, and passes it from one raid boss to the next."},
	{"bulwark", "Bulwark", GridHealth, "Hard to put down: more HP, softer attacks and shorter knockouts."},
	{"scavenger", "Scavenger", GridLoot, "In it for the loot: better drops, more slopcoin and dearer guns."},
	{"tactician", "Tactician", GridArtefacts, "Gets the most from artefacts: a bigger bar, and they last longer."},
}

// Grid is what a player's nodes add up to. The zero Grid is nobody's board.
type Grid struct {
	Damage, CritDmg, Crit, Echo, Poison float64 // %
	HP                                  float64
	Guard                               float64 // % less from attacks
	Regen, Luck, Coins, Time            float64 // %
	Bar                                 float64
	abilities                           uint64 // by place in GridAbilities
}

// Has says whether the board includes an ability.
func (g Grid) Has(a Ability) bool { return g.abilities != 0 && g.abilities&abilityBit[a] != 0 }

var abilityBit, abilityAt, statAt = func() (map[Ability]uint64, map[Ability]int, map[string]int) {
	bits, at, stats := map[Ability]uint64{}, map[Ability]int{}, map[string]int{}
	for i, a := range GridAbilities {
		bits[a.ID], at[a.ID] = 1<<i, i
	}
	for i, s := range GridStats {
		stats[s.ID] = i
	}
	return bits, at, stats
}()

// GridOf adds up the nodes a player owns.
func GridOf(nodes []int) Grid {
	var g Grid
	for _, i := range nodes {
		if i < 0 || i >= len(gridNodes) {
			continue
		}
		switch n := gridNodes[i]; n.Kind {
		case GridStatNode:
			s := GridStats[statAt[n.ID]]
			v := s.Per
			if n.Big {
				v *= 2
			}
			s.add(&g, v)
		case GridAbNode:
			a := Ability(n.ID)
			g.abilities |= abilityBit[a]
			if add := GridAbilities[abilityAt[a]].add; add != nil {
				add(&g)
			}
		}
	}
	return g
}

// WithGrid is the loadout with a player's board added.
func (lo Loadout) WithGrid(g Grid) Loadout {
	lo.Grid = g
	lo.EchoPct += g.Echo
	lo.Trophy += g.Luck / 100
	return lo
}

// GridNodeCount is the size of the board.
func GridNodeCount() int { return len(gridNodes) }

// GridNodeAt is a node of the board.
func GridNodeAt(i int) GridNode { return gridNodes[i] }

// GridStartNode is the node class c (its place in GridStarts) starts on.
func GridStartNode(c int) int { return gridStarts[c] }

// GridCost is what a node costs in steps the first time.
func GridCost(i int) int {
	if k := gridNodes[i].Kind; k == GridStatNode || k == GridAbNode {
		return 1
	}
	return 0
}

// GridSpent is the steps a set of nodes took.
func GridSpent(nodes []int) int {
	n := 0
	for _, i := range nodes {
		n += GridCost(i)
	}
	return n
}

// GridRoutes are the cheapest ways to every node from one.
type GridRoutes struct {
	from int
	dist []int // steps*gridHop + nodes on the way; -1: out of reach
	prev []int
}

const gridHop = 10000

// GridWays finds the cheapest route from a node to every other: owned nodes
// and beads are free, and a closed lock can be walked to but not through.
func GridWays(owned map[int]bool, from int) GridRoutes {
	n := len(gridNodes)
	r := GridRoutes{from: from, dist: make([]int, n), prev: make([]int, n)}
	for i := range r.dist {
		r.dist[i], r.prev[i] = -1, -1
	}
	r.dist[from] = 0
	done := make([]bool, n)
	for {
		u := -1
		for i, d := range r.dist {
			if d >= 0 && !done[i] && (u < 0 || d < r.dist[u]) {
				u = i
			}
		}
		if u < 0 {
			return r
		}
		done[u] = true
		if u != from && gridNodes[u].Kind == GridLock && !owned[u] {
			continue
		}
		for _, v := range gridAdj[u] {
			d := r.dist[u] + 1
			if !owned[v] {
				d += GridCost(v) * gridHop
			}
			if r.dist[v] < 0 || d < r.dist[v] {
				r.dist[v], r.prev[v] = d, u
			}
		}
	}
}

// To is the nodes on the way to a node (it last), the steps they cost, and
// whether it can be reached.
func (r GridRoutes) To(to int) (path []int, steps int, ok bool) {
	if to < 0 || to >= len(r.dist) || r.dist[to] < 0 {
		return nil, 0, false
	}
	for i := to; i != r.from; i = r.prev[i] {
		path = append(path, i)
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path, r.dist[to] / gridHop, true
}

// Key Spheres open locks. They come from variant raid bosses that go down:
// one to everyone who fought a Mecha, Nuclear or Void, and MegaSphereChance
// each from a Mega.
const MegaSphereChance = 0.25

// SphereChance is each fighter's chance of a Key Sphere from a raid boss.
func SphereChance(v Variant) float64 {
	switch v {
	case Normal:
		return 0
	case Mega:
		return MegaSphereChance
	}
	return 1
}

// GridResetPrice is what clearing your board costs in slopcoin. The first
// one is free: nobody knows the board when they pick a class.
const GridResetPrice = 5000

// ArtefactSecs is how long an artefact lasts for a player, and the most
// time the same one can stack to.
func (g Grid) ArtefactSecs() (each, most int64) {
	m := 1 + g.Time/100
	most = EffectMaxSeconds
	if g.Has(Hoarder) {
		most = HoarderHours * ArtefactTimeSeconds
	}
	return int64(math.Round(ArtefactTimeSeconds * m)), int64(math.Round(float64(most) * m))
}

// ArtefactCost is the adrenaline an artefact holds for a player.
func (g Grid) ArtefactCost(cost int) int {
	if g.Has(Thrift) {
		return max(0, cost-ThriftCost)
	}
	return cost
}

// Rally is a player's Rally bonus with n others in the fight.
func (g Grid) Rally(n int) float64 {
	r := Rally(n)
	if g.Has(RallyCry) {
		r += RallyCryPerPlayer * math.Min(float64(n), RallyMax/RallyPerPlayer)
	}
	return r
}

// CoinsFor is slopcoin earned with the board's bonus.
func (g Grid) CoinsFor(n int64) int64 { return int64(float64(n) * (1 + g.Coins/100)) }

// SellValue is SellValue with the board's bonuses.
func (g Grid) SellValue(it Item) int64 {
	pct := g.Coins
	if it.Kind == KindWeapon && g.Has(Haggler) {
		pct += HagglerPct
	}
	return int64(float64(SellValue(it)) * (1 + pct/100))
}

// ExtraSlots is how many more power-ups a held weapon takes.
func (g Grid) ExtraSlots() int {
	if g.Has(ExtraBarrel) {
		return 1
	}
	return 0
}

// VorpalOdds is the chance a message rolls a Vorpal; edge is Vorpal Edge's.
func (lo Loadout) VorpalOdds(edge float64) float64 {
	c := VorpalChance*float64(lo.Vorpal) + edge
	if lo.Grid.Has(VorpalLuck) {
		c *= VorpalLuckMult
	}
	return c
}

// MegaOdds is the chance a message rolls a Mega Vorpal with one slotted.
func (lo Loadout) MegaOdds() float64 {
	if lo.Grid.Has(Slopageddon) {
		return MegaVorpalChance * SlopageddonMult
	}
	return MegaVorpalChance
}

// CritDamageMult is what a crit multiplies a hit by, before any weakness.
func (lo Loadout) CritDamageMult() float64 {
	return (float64(BaseCritDamage+lo.CritDmgPct) + lo.Grid.CritDmg) / 100
}

// PoisonMult is what the board does to poison, over all its ticks.
func (lo Loadout) PoisonMult() float64 {
	m := 1 + lo.Grid.Poison/100
	if lo.Grid.Has(Lingering) {
		m *= LingeringMult
	}
	return m
}
