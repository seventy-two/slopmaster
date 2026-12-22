package store

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gridNode finds a node of the board by its stat, ability or start.
func gridNode(t *testing.T, id string) int {
	t.Helper()
	for i := range game.GridNodeCount() {
		if game.GridNodeAt(i).ID == id {
			return i
		}
	}
	t.Fatalf("no node %q", id)
	return -1
}

// ownNodes gives a player nodes outright.
func ownNodes(t *testing.T, s *Store, user string, ids ...string) {
	t.Helper()
	g := gridRow{start: 0, pos: game.GridStartNode(0), nodes: []int{game.GridStartNode(0)}}
	for _, id := range ids {
		g.nodes = append(g.nodes, gridNode(t, id))
	}
	require.NoError(t, g.save(s.db, user))
}

func setLevel(t *testing.T, s *Store, user string, level int) {
	t.Helper()
	require.NoError(t, s.TouchUser(user, user))
	_, err := s.db.Exec(`UPDATE users SET xp = ? WHERE id = ?`, game.LevelXP(level), user)
	require.NoError(t, err)
}

func gridMine(t *testing.T, s *Store, user string) *GridMine {
	t.Helper()
	v, err := s.GridData(user)
	require.NoError(t, err)
	require.NotNil(t, v.Me)
	return v.Me
}

func TestGridWalkAndReset(t *testing.T) {
	s := openTestStore(t)
	setLevel(t, s, "a", 20)
	heavy := gridNode(t, "heavyrounds")
	_, err := s.GridWalk("a", heavy)
	refused(t, err, "Pick a class first")
	_, err = s.GridPick("a", "wizard")
	refused(t, err, "no such class")
	msg, err := s.GridPick("a", "gunner")
	require.NoError(t, err)
	assert.Contains(t, msg, "20 steps")
	_, err = s.GridPick("a", "plague")
	refused(t, err, "already picked")

	// To the nearest stat, then back for nothing.
	ways := game.GridWays(map[int]bool{}, game.GridStartNode(0))
	near := -1
	for i := range game.GridNodeCount() {
		if _, steps, ok := ways.To(i); ok && steps == 1 && game.GridCost(i) == 1 {
			near = i
			break
		}
	}
	_, err = s.GridWalk("a", near)
	require.NoError(t, err)
	assert.Equal(t, 19, gridMine(t, s, "a").Steps)
	_, err = s.GridWalk("a", game.GridStartNode(0))
	require.NoError(t, err)
	assert.Equal(t, 19, gridMine(t, s, "a").Steps, "walking back is free")
	_, err = s.GridWalk("a", gridNode(t, "lingering"))
	refused(t, err, "behind a lock")
	_, err = s.GridWalk("a", 99999)
	refused(t, err, "no such place")

	// The first reset is free, the next is not.
	_, err = s.GridReset("a", t0)
	require.NoError(t, err)
	me := gridMine(t, s, "a")
	assert.Equal(t, "", me.Class)
	assert.Equal(t, 20, me.Steps)
	_, err = s.GridPick("a", "plague")
	require.NoError(t, err)
	_, err = s.GridReset("a", t0)
	refused(t, err, "costs 5,000")
	setCoins(t, s, "a", 6000)
	_, err = s.GridReset("a", t0)
	require.NoError(t, err)
	assert.Equal(t, int64(1000), coins(t, s, "a"))
}

func TestGridTooFar(t *testing.T) {
	s := openTestStore(t)
	setLevel(t, s, "a", 1)
	_, err := s.GridPick("a", "gunner")
	require.NoError(t, err)
	_, err = s.GridWalk("a", gridNode(t, "magpie"))
	refused(t, err, "steps away and you have 1")
}

// TestGridLockAndSphere: a lock takes a Key Sphere, stays open, and a reset
// gives the sphere back.
func TestGridLockAndSphere(t *testing.T) {
	s := openTestStore(t)
	setLevel(t, s, "a", 400)
	_, err := s.GridPick("a", "gunner")
	require.NoError(t, err)
	ways, lock := game.GridWays(map[int]bool{}, game.GridStartNode(0)), -1
	for i := range game.GridNodeCount() {
		if _, _, ok := ways.To(i); ok && game.GridNodeAt(i).Kind == game.GridLock {
			lock = i
			break
		}
	}
	_, err = s.GridWalk("a", lock)
	refused(t, err, "needs a Key Sphere")
	require.NoError(t, addSphere(s.db, "a"))
	_, err = s.GridWalk("a", lock)
	require.NoError(t, err)
	assert.Zero(t, gridMine(t, s, "a").Keys)
	_, err = s.GridReset("a", t0)
	require.NoError(t, err)
	assert.Equal(t, 1, gridMine(t, s, "a").Keys)
}

// TestRaidSpheres: a Void gives everyone who fought one, an ordinary boss
// nobody, and a boss that got away nobody.
func TestRaidSpheres(t *testing.T) {
	for _, c := range []struct {
		v    game.Variant
		want int
	}{{game.Void, 1}, {game.Normal, 0}} {
		s := openTestStore(t)
		_, err := s.db.Exec(`UPDATE raids SET variant = ? WHERE ended IS NULL`, c.v)
		require.NoError(t, err)
		require.NoError(t, s.Apply([]ingest.Hit{hit(1, "b", 1), hit(2, "a", 1)}, ingest.Cursor{}))
		killRaidNow(t, s, "a")
		assert.Equal(t, c.want, gridMine(t, s, "a").Keys, c.v)
		assert.Equal(t, c.want, gridMine(t, s, "b").Keys, "however little they did")
		assert.Len(t, eventsOfKind(t, s, "sphere"), c.want)
	}
}

func TestGridInFights(t *testing.T) {
	// Extra max HP doesn't speed healing up.
	s := openTestStore(t)
	setLevel(t, s, "a", 1)
	ownNodes(t, s, "a", "thickskin", "braced", "unbroken", "lightsleeper", "slowclock", "hoarder", "secondpocket")
	v := vitalsAt(t, s, "a", t0)
	assert.Equal(t, 250, v.max)
	require.NoError(t, setHP(s.db, "a", 10, t0))
	assert.InDelta(t, 60, vitalsAt(t, s, "a", t0.Add(game.RegenSeconds/2*time.Second)).hp, 0.1)
	// Knocked out an hour less.
	require.NoError(t, setHP(s.db, "a", 0, t0))
	assert.True(t, vitalsAt(t, s, "a", t0.Add(3*time.Hour-time.Second)).out)
	assert.False(t, vitalsAt(t, s, "a", t0.Add(3*time.Hour)).out)
	// Artefacts last 90 minutes and stack to 4.5 hours.
	later := t0.Add(5 * time.Hour)
	for range 4 {
		require.NoError(t, startEffect(s.db, "a", game.EffectLuck, later))
	}
	fx, err := effects(s.db, "a", later)
	require.NoError(t, err)
	assert.Equal(t, later.Unix()+16200, fx[game.EffectLuck])
	assert.Equal(t, 112.0, mineAt(t, s, "a", later).MaxAdrenaline)

	// Unbroken: one rage a raid boss.
	require.NoError(t, s.Apply([]ingest.Hit{chatAt(1, "a", 1, later)}, ingest.Cursor{}))
	tx, err := s.db.Begin()
	require.NoError(t, err)
	g, err := gridOf(tx, "a")
	require.NoError(t, err)
	held, err := unbroken(tx, 0, "a", g, later)
	require.NoError(t, err)
	assert.True(t, held)
	held, err = unbroken(tx, 0, "a", g, later)
	require.NoError(t, err)
	assert.False(t, held, "once a raid boss")
	require.NoError(t, tx.Commit())
}

// TestGridDamage: the raid hit with a board against the same hit without.
func TestGridDamage(t *testing.T) {
	dmg := func(chars int, nodes ...string) (raid, ladder []int64) {
		s := openTestStore(t)
		setLevel(t, s, "a", 1)
		if len(nodes) > 0 {
			ownNodes(t, s, "a", nodes...)
		}
		for i := range 2 {
			require.NoError(t, s.Apply([]ingest.Hit{hit(uint64(5+i), "a", chars)}, ingest.Cursor{}))
			r, l, _ := lastHit(t, s, "a")
			raid, ladder = append(raid, r), append(ladder, l)
		}
		return raid, ladder
	}
	r0, l0 := dmg(40)
	r1, l1 := dmg(40, "giantkiller")
	assert.InDelta(t, 1.15*float64(r0[0]), float64(r1[0]), 1)
	assert.Equal(t, l0, l1)
	r1, l1 = dmg(40, "climber")
	assert.Equal(t, r0, r1)
	assert.InDelta(t, 1.15*float64(l0[0]), float64(l1[0]), 1)
	r1, _ = dmg(40, "firststrike")
	assert.Equal(t, 2*r0[0], r1[0], "the first message")
	assert.Equal(t, r0[1], r1[1], "and only that")
}

// TestGridPoison: Lingering doubles the ticks for 30% more in all.
func TestGridPoison(t *testing.T) {
	sum := func(nodes ...string) (n int, raid float64) {
		s := openTestStore(t)
		wearNew(t, s, "a", weapon(5, true, "poisonpp"))
		if len(nodes) > 0 {
			ownNodes(t, s, "a", nodes...)
		}
		require.NoError(t, s.Apply([]ingest.Hit{hit(5, "a", 100)}, ingest.Cursor{}))
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*), SUM(raid) FROM poison`).Scan(&n, &raid))
		return n, raid
	}
	n0, p0 := sum()
	n1, p1 := sum("lingering")
	assert.Equal(t, PoisonTicks, n0)
	assert.Equal(t, 2*PoisonTicks, n1)
	assert.InDelta(t, 1.3*p0, p1, 2)
}

// TestOutbreak: half of what was left on a dead raid boss lands on the next.
func TestOutbreak(t *testing.T) {
	for _, c := range []struct {
		nodes []string
		want  int64
	}{{[]string{"outbreak"}, 50}, {[]string{"braced"}, 0}} {
		s := openTestStore(t)
		setLevel(t, s, "a", 1)
		ownNodes(t, s, "a", c.nodes...)
		_, err := s.db.Exec(`INSERT INTO poison (user, raid, ladder, due, seed, raid_idx) VALUES ('a', 100, 0, ?, 7, 0)`, t0.Unix())
		require.NoError(t, err)
		killRaidNow(t, s, "a")
		before := raidDealt(t, s, 1, "a")
		for range 2 {
			_, err = s.ApplyPoison(t0.Add(time.Minute))
			require.NoError(t, err)
		}
		assert.Equal(t, c.want, raidDealt(t, s, 1, "a")-before)
	}
}

func TestGridBagEffects(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", game.Item{Kind: game.KindWeapon, Rarity: game.Legendary, Weapon: &game.Weapon{Gun: "Shotgun", Identified: true, Power: true, Slots: 1, PowerUps: []string{"damage"}}})
	pu := give(t, s, "a", thing("crit"))
	_, err := s.Use("a", pu, t0)
	refused(t, err, "slots are all full")
	ownNodes(t, s, "a", "extrabarrel", "haggler", "smelter")
	_, err = s.Use("a", pu, t0)
	require.NoError(t, err)

	gun := game.Item{Kind: game.KindWeapon, Rarity: game.Ultimate, Weapon: &game.Weapon{Gun: "Shotgun", Identified: true}}
	id := give(t, s, "a", gun)
	assert.Equal(t, int64(5750), find(mine(t, s, "a"), id).Sell)
	before := coins(t, s, "a")
	_, err = s.Sell("a", id)
	require.NoError(t, err)
	assert.Equal(t, int64(5750), coins(t, s, "a")-before)

	_, err = fillPot(s.db, "a", game.KindPowerUp, 100, 4)
	require.NoError(t, err)
	pts, _, err := pot(s.db, "a", game.KindPowerUp)
	require.NoError(t, err)
	assert.Equal(t, 114, pts)

	// Field Medic: a Medkit blocks one attack.
	ownNodes(t, s, "a", "fieldmedic")
	require.NoError(t, setHP(s.db, "a", 10, t0))
	_, err = s.Use("a", give(t, s, "a", thing("medkit")), t0)
	require.NoError(t, err)
	tx, err := s.db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	ok, err := useMedic(tx, "a")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = useMedic(tx, "a")
	require.NoError(t, err)
	assert.False(t, ok, "one attack")
}

// TestBotGrid: two bots take different classes and spend every step, and
// their spheres on locks.
func TestBotGrid(t *testing.T) {
	s := openTestStore(t)
	starts := map[int]bool{}
	for _, id := range []string{"b1", "b2"} {
		setLevel(t, s, id, 90)
		_, err := s.db.Exec(`UPDATE users SET bot = 1 WHERE id = ?`, id)
		require.NoError(t, err)
		require.NoError(t, addSphere(s.db, id))
		require.NoError(t, s.botGrid(id))
		g, err := loadGridRow(s.db, id)
		require.NoError(t, err)
		assert.Zero(t, g.steps(90))
		assert.Zero(t, g.keys)
		starts[g.start] = true
		abilities := 0
		for _, n := range g.nodes {
			abilities += boolInt(game.GridNodeAt(n).Kind == game.GridAbNode)
		}
		assert.Greater(t, abilities, 4)
	}
	assert.Len(t, starts, 2)
}

// TestGridFullBoard: a player with everything can fight without anything
// going wrong.
func TestGridFullBoard(t *testing.T) {
	s := openTestStore(t)
	wearNew(t, s, "a", weapon(9, true, "megavorpal", "vorpal", "echop", "thorns", "poisonpp", "vampire"))
	g := gridRow{start: 0, pos: 0}
	for i := range game.GridNodeCount() {
		g.nodes = append(g.nodes, i)
	}
	require.NoError(t, g.save(s.db, "a"))
	r := rand.New(rand.NewPCG(1, 1))
	at := t0
	for i := range 60 {
		at = at.Add(20 * time.Second)
		require.NoError(t, s.Apply([]ingest.Hit{chatAt(uint64(100+i), "a", 1+r.IntN(120), at)}, ingest.Cursor{}))
		_, err := s.ApplyPoison(at)
		require.NoError(t, err)
	}
	_, err := s.State("a", at)
	require.NoError(t, err)
}

// TestTryOnCountsTheGrid: Try on names the same DPC as the bag, grid and all.
func TestTryOnCountsTheGrid(t *testing.T) {
	s := openTestStore(t)
	setLevel(t, s, "a", 30)
	ownNodes(t, s, "a", "heavyrounds")
	id := give(t, s, "a", weapon(5, false))
	msg, err := s.TryOn("a", id, t0)
	require.NoError(t, err)
	assert.Contains(t, msg, fmt.Sprintf("(%.1f DPC)", find(mine(t, s, "a"), id).DPC))
}
