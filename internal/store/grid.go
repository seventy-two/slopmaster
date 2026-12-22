package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
)

// The Slop Grid (game/grid.go has the board and its rules): table grid holds
// each player's class, where their piece stands, the nodes they own and the
// Key Spheres in hand. Steps aren't stored: they're the player's level less
// what their nodes cost.

// gridRow is a player's board. Start is their class's place in
// game.GridStarts, -1 before they've picked.
type gridRow struct {
	start, pos, keys, resets int
	nodes                    []int
}

func loadGridRow(q querier, user string) (gridRow, error) {
	g := gridRow{start: -1, pos: -1}
	var nodes string
	err := q.QueryRow(`SELECT start, pos, nodes, keys, resets FROM grid WHERE user = ?`, user).Scan(&g.start, &g.pos, &nodes, &g.keys, &g.resets)
	if errors.Is(err, sql.ErrNoRows) {
		return g, nil
	}
	if err != nil {
		return g, err
	}
	return g, json.Unmarshal([]byte(nodes), &g.nodes)
}

func (g gridRow) save(q querier, user string) error {
	if g.nodes == nil {
		g.nodes = []int{}
	}
	b, _ := json.Marshal(g.nodes)
	_, err := q.Exec(`INSERT INTO grid (user, start, pos, nodes, keys, resets) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (user) DO UPDATE SET start = excluded.start, pos = excluded.pos, nodes = excluded.nodes, keys = excluded.keys, resets = excluded.resets`,
		user, g.start, g.pos, string(b), g.keys, g.resets)
	return err
}

func (g gridRow) owned() map[int]bool {
	m := make(map[int]bool, len(g.nodes))
	for _, i := range g.nodes {
		m[i] = true
	}
	return m
}

// steps is what a player of a level has left to walk.
func (g gridRow) steps(level int) int { return max(0, level-game.GridSpent(g.nodes)) }

// resetPrice is what clearing the board costs: the first time is free.
func (g gridRow) resetPrice() int64 {
	if g.resets == 0 {
		return 0
	}
	return game.GridResetPrice
}

// gridOf is what a player's board adds up to.
func gridOf(q querier, user string) (game.Grid, error) {
	g, err := loadGridRow(q, user)
	return game.GridOf(g.nodes), err
}

// levelOf is a player's level.
func levelOf(q querier, user string) (int, error) {
	var xp int64
	err := q.QueryRow(`SELECT xp FROM users WHERE id = ?`, user).Scan(&xp)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, refuse("Say something in chat first, then pick a class.")
	}
	return game.Level(xp), err
}

// gridAction runs f on a player's board in a transaction and saves it.
func (s *Store) gridAction(user string, f func(tx *sql.Tx, g *gridRow, level int) (string, error)) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	level, err := levelOf(tx, user)
	if err != nil {
		return "", err
	}
	g, err := loadGridRow(tx, user)
	if err != nil {
		return "", err
	}
	msg, err := f(tx, &g, level)
	if err != nil {
		return "", err
	}
	if err := g.save(tx, user); err != nil {
		return "", err
	}
	return msg, tx.Commit()
}

// GridPick starts a player on the board as a class.
func (s *Store) GridPick(user, class string) (string, error) {
	i := slices.IndexFunc(game.GridStarts, func(c game.GridClass) bool { return c.ID == class })
	if i < 0 {
		return "", refuse("There's no such class.")
	}
	return s.gridAction(user, func(_ *sql.Tx, g *gridRow, level int) (string, error) {
		if g.start >= 0 {
			return "", refuse("You've already picked a class. Reset your grid to pick another.")
		}
		g.start, g.pos = i, game.GridStartNode(i)
		g.nodes = []int{g.pos}
		return fmt.Sprintf("You start as a %s, with %d step%s to walk.", game.GridStarts[i].Name, g.steps(level), plural(g.steps(level))), nil
	})
}

// GridWalk moves a player's piece to a node by the cheapest way, taking the
// nodes on it. A lock is opened by walking to it with a Key Sphere.
func (s *Store) GridWalk(user string, to int) (string, error) {
	return s.gridAction(user, func(_ *sql.Tx, g *gridRow, level int) (string, error) {
		if g.start < 0 {
			return "", refuse("Pick a class first.")
		}
		if to < 0 || to >= game.GridNodeCount() {
			return "", refuse("There's no such place on the grid.")
		}
		owned := g.owned()
		path, steps, ok := game.GridWays(owned, g.pos).To(to)
		if !ok {
			return "", refuse("That's behind a lock.")
		}
		if left := g.steps(level); steps > left {
			return "", refuse("That's %d steps away and you have %d. You get one a level.", steps, left)
		}
		n := game.GridNodeAt(to)
		lock := n.Kind == game.GridLock && !owned[to]
		if lock {
			if g.keys < 1 {
				return "", refuse("That lock needs a Key Sphere. Mecha, Nuclear and Void raid bosses give one to everyone who hit them, and Megas sometimes do.")
			}
			g.keys--
		}
		for _, i := range path {
			if !owned[i] {
				g.nodes = append(g.nodes, i)
			}
		}
		g.pos = to
		left := g.steps(level)
		switch {
		case lock:
			return "The lock opens, for good.", nil
		case n.Kind == game.GridAbNode && !owned[to]:
			for _, a := range game.GridAbilities {
				if string(a.ID) == n.ID {
					return fmt.Sprintf("%s! %s.", a.Name, a.Text), nil
				}
			}
		case steps == 0:
			return "You walk over.", nil
		}
		return fmt.Sprintf("%d step%s taken, %d left.", steps, plural(steps), left), nil
	})
}

// GridReset clears a player's board, giving back every step and Key Sphere,
// to pick a class again.
func (s *Store) GridReset(user string, now time.Time) (string, error) {
	return s.gridAction(user, func(tx *sql.Tx, g *gridRow, _ int) (string, error) {
		if g.start < 0 {
			return "", refuse("Your grid is already clear.")
		}
		price := g.resetPrice()
		if price > 0 {
			res, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin - ? WHERE id = ? AND slopcoin >= ?`, price, user, price)
			if err != nil {
				return "", err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return "", refuse("Resetting costs %s slopcoin.", help.Commas(price))
			}
			if err := ledger(tx, user, now, "coins:spent", price); err != nil {
				return "", err
			}
		}
		for _, i := range g.nodes {
			if game.GridNodeAt(i).Kind == game.GridLock {
				g.keys++
			}
		}
		g.start, g.pos, g.nodes = -1, -1, nil
		g.resets++
		return "Your grid is clear. Every step and Key Sphere is back: pick a class.", nil
	})
}

// addSphere gives a player a Key Sphere.
func addSphere(q querier, user string) error {
	_, err := q.Exec(`INSERT INTO grid (user, keys) VALUES (?, 1) ON CONFLICT (user) DO UPDATE SET keys = keys + 1`, user)
	return err
}

// raidSpheres hands out the Key Spheres for a raid boss that went down.
// Its dice are its own, so the kill's other rolls stay as they were.
func raidSpheres(q querier, idx int, boss string, v game.Variant, ids, names []string, at time.Time) error {
	chance := game.SphereChance(v)
	if chance <= 0 {
		return nil
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "sphere:%d:%d", idx, at.UnixNano())
	rng := rand.New(rand.NewPCG(h.Sum64(), rngSalt))
	var got, who []string
	for i, id := range ids {
		if rng.Float64() >= chance {
			continue
		}
		if err := addSphere(q, id); err != nil {
			return err
		}
		got, who = append(got, names[i]), append(who, id)
	}
	if len(got) == 0 {
		return nil
	}
	each := ""
	if len(got) > 1 {
		each = " each"
	}
	text := fmt.Sprintf("%s got a Key Sphere%s from %s", andList(got), each, boss)
	return addEventShort(q, "sphere", "🔮 "+text+".", "🔮 "+text, false, at, who...)
}

// GridView is GET /api/grid: a player's board and everyone's pieces.
type GridView struct {
	Me     *GridMine   `json:"me"` // nil logged out
	Pieces []GridPiece `json:"pieces"`
}

// GridMine is the viewer's own board.
type GridMine struct {
	Class      string `json:"class"` // "" before picking
	Pos        int    `json:"pos"`
	Nodes      []int  `json:"nodes"`
	Level      int    `json:"level"`
	Steps      int    `json:"steps"`
	Keys       int    `json:"keys"`
	ResetPrice int64  `json:"reset_price"`
	Slopcoin   int64  `json:"slopcoin"`
}

// GridPiece is someone else's piece on the board.
type GridPiece struct {
	Name  string `json:"name"`
	Class string `json:"class"`
	Pos   int    `json:"pos"`
	Taken int    `json:"taken"` // steps walked
	Bot   bool   `json:"bot,omitempty"`
}

// GridData is the board as a viewer ("" logged out) sees it.
func (s *Store) GridData(user string) (*GridView, error) {
	v := &GridView{Pieces: []GridPiece{}}
	rows, err := s.db.Query(`SELECT u.id, u.name, u.bot, g.start, g.pos, g.nodes FROM grid g JOIN users u ON u.id = g.user WHERE g.start >= 0 ORDER BY u.name`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, nodes string
		var start int
		var p GridPiece
		if err := rows.Scan(&id, &p.Name, &p.Bot, &start, &p.Pos, &nodes); err != nil {
			rows.Close()
			return nil, err
		}
		var own []int
		if err := json.Unmarshal([]byte(nodes), &own); err != nil {
			rows.Close()
			return nil, err
		}
		if id != user {
			p.Class, p.Taken = game.GridStarts[start].ID, game.GridSpent(own)
			v.Pieces = append(v.Pieces, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || user == "" {
		return v, err
	}
	var xp, coins int64
	err = s.db.QueryRow(`SELECT xp, slopcoin FROM users WHERE id = ?`, user).Scan(&xp, &coins)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	} else if err != nil {
		return nil, err
	}
	g, err := loadGridRow(s.db, user)
	if err != nil {
		return nil, err
	}
	m := &GridMine{Pos: g.pos, Nodes: g.nodes, Level: game.Level(xp), Keys: g.keys, ResetPrice: g.resetPrice(), Slopcoin: coins}
	m.Steps = g.steps(m.Level)
	if m.Nodes == nil {
		m.Nodes = []int{}
	}
	if g.start >= 0 {
		m.Class = game.GridStarts[g.start].ID
	}
	v.Me = m
	return v, nil
}

// botGrid walks a bot's board: it picks a class by its name, then spends its
// steps on the way to whichever ability suits it, opening locks when it can.
// The choice is the bot's own (its ID is in the dice) but always the same,
// so a walk cut short by a lack of steps carries on next time.
func (s *Store) botGrid(id string) error {
	g, err := loadGridRow(s.db, id)
	if err != nil {
		return err
	}
	level, err := levelOf(s.db, id)
	if err != nil {
		return err
	}
	if g.start < 0 {
		// Not a class another bot has, so they don't walk together.
		taken := map[int]bool{}
		rows, err := s.db.Query(`SELECT g.start FROM grid g JOIN users u ON u.id = g.user WHERE u.bot = 1 AND g.start >= 0`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var n int
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			taken[n] = true
		}
		rows.Close()
		c := int(botWhim(id, 1<<20) * float64(len(game.GridStarts)))
		for range game.GridStarts {
			if !taken[c] {
				break
			}
			c = (c + 1) % len(game.GridStarts)
		}
		if _, err := s.GridPick(id, game.GridStarts[c].ID); err != nil {
			return err
		}
	}
	for range botMaxActions {
		if g, err = loadGridRow(s.db, id); err != nil {
			return err
		}
		to := botTarget(id, g, g.steps(level))
		if to < 0 {
			return nil
		}
		if _, err := s.GridWalk(id, to); err != nil {
			return err
		}
	}
	return nil
}

// botTarget is where a bot's piece goes next with left steps, or -1.
func botTarget(id string, g gridRow, left int) int {
	owned := g.owned()
	ways := game.GridWays(owned, g.pos)
	best, bestScore := -1, 0.0
	consider := func(i int, weight float64) {
		_, steps, ok := ways.To(i)
		if !ok {
			return
		}
		if score := (float64(steps) + 0.5) * weight; best < 0 || score < bestScore {
			best, bestScore = i, score
		}
	}
	for i := range game.GridNodeCount() {
		if owned[i] {
			continue
		}
		switch n := game.GridNodeAt(i); {
		case n.Kind == game.GridAbNode:
			consider(i, 0.6+0.8*botWhim(id, i))
		case n.Kind == game.GridLock && g.keys > 0:
			consider(i, 0.3)
		}
	}
	if best < 0 { // no abilities left to reach: whatever is nearest
		for i := range game.GridNodeCount() {
			if !owned[i] && game.GridCost(i) > 0 {
				consider(i, 1)
			}
		}
	}
	if best < 0 {
		return -1
	}
	path, steps, _ := ways.To(best)
	if steps <= left {
		return best
	}
	// Too far for now: as far along as the steps go.
	to := -1
	for _, i := range path {
		if !owned[i] {
			if left -= game.GridCost(i); left < 0 {
				break
			}
			if game.GridCost(i) > 0 {
				to = i
			}
		}
	}
	return to
}

// botWhim is a bot's fixed fancy for a node, 0 to 1.
func botWhim(id string, node int) float64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "grid:%s:%d", id, node)
	return rand.New(rand.NewPCG(h.Sum64(), rngSalt)).Float64()
}
