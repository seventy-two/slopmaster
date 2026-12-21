package game

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// PetDef is a boss's pet: a cosmetic only that boss drops, very rarely.
type PetDef struct {
	ID    string `json:"id"` // names its sprite
	Name  string `json:"name"`
	Blurb string `json:"blurb,omitempty"`
}

// BossDef is a roster entry: who a boss is. Hit points come from where it
// stands on the ladder or in the raids, not from the roster.
type BossDef struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`              // "%d" is replaced with the boss's number
	Blurb   string  `json:"blurb,omitempty"`   // flavour text, shown on the boss card
	History string  `json:"history,omitempty"` // why they're evil, shown on hover
	Pet     *PetDef `json:"pet,omitempty"`
	Look
}

// Roster is who the bosses are: everyone's own line in order (repeating
// after the end, harder each time round), and the raid bosses in rotation.
//
// Pool, if set, replaces both (16 Dec 2026, the user): ladder and raid
// bosses alike are drawn from every boss in a shuffled order, a fresh
// shuffle each time round (see poolPick).
type Roster struct {
	Ladder []BossDef `json:"ladder,omitempty"`
	Raid   []BossDef `json:"raid,omitempty"`
	Pool   []BossDef `json:"pool,omitempty"`
}

// poolPick is the pool boss at place n of a line (salt tells the ladder and
// the raids apart). Each pass through the pool is its own fixed shuffle, so
// boss n is always the same one; a pass never starts with the boss the last
// one ended on.
func poolPick(pool []BossDef, salt uint64, n int) BossDef {
	l := len(pool)
	perm := func(cycle int) []int {
		p := rand.New(rand.NewPCG(salt, uint64(cycle))).Perm(l)
		return p
	}
	cycle, i := n/l, n%l
	p := perm(cycle)
	if cycle > 0 && l > 1 && p[0] == perm(cycle - 1)[l-1] {
		p[0], p[1] = p[1], p[0]
	}
	return pool[p[i]]
}

// Season is the season being played. It's mixed into the boss order, so
// each season deals the pool afresh (Season 2, S12), and it labels the
// Season tab.
const Season = 3

const (
	ladderSalt = 0x51a0d1ad + Season
	raidSalt   = 0x7a1d + Season
)

// DefaultRoster is placeholder bosses. A real roster is loaded at start
// (see SetRoster) and kept out of the repository.
var DefaultRoster = Roster{
	Ladder: []BossDef{
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
		{ID: "boss", Name: "Boss %d"}, {ID: "boss", Name: "Boss %d"},
	},
	Raid: []BossDef{
		{ID: "raid", Name: "Raid boss %d"}, {ID: "raid", Name: "Raid boss %d"},
		{ID: "raid", Name: "Raid boss %d"}, {ID: "raid", Name: "Raid boss %d"},
	},
}

var roster = DefaultRoster

// SetRoster replaces who the bosses are.
func SetRoster(r Roster) error {
	if len(r.Pool) == 0 && (len(r.Ladder) == 0 || len(r.Raid) == 0) {
		return fmt.Errorf("a roster needs a pool, or ladder and raid bosses")
	}
	for _, d := range append(append(append([]BossDef{}, r.Ladder...), r.Raid...), r.Pool...) {
		if d.ID == "" || d.Name == "" {
			return fmt.Errorf("every boss needs an id and a name")
		}
	}
	roster = r
	return nil
}

// Cast is every boss in the roster once, in roster order (the pool, or the
// ladder then the raid bosses), for the bestiary.
func Cast() []BossDef {
	var out []BossDef
	seen := map[string]bool{}
	for _, d := range append(append(append([]BossDef{}, roster.Pool...), roster.Ladder...), roster.Raid...) {
		if !seen[d.ID+"|"+d.Name] {
			seen[d.ID+"|"+d.Name] = true
			out = append(out, d)
		}
	}
	return out
}

// named is boss n's name: the roster's, numbered if it asks for it ("Boss
// %d"). A boss met again further round keeps its plain name (the user's
// choice, 11 Dec 2026: no "(round 2)").
func named(d BossDef, n int) string {
	if strings.Contains(d.Name, "%d") {
		return fmt.Sprintf(d.Name, n+1)
	}
	return d.Name
}
