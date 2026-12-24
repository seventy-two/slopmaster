package game

import (
	"strings"
)

// Trait is something a boss can be weak to or resist (15 Dec 2026, the
// user's design; they replaced the old reply/short/long weaknesses).
type Trait string

const (
	TraitPoison Trait = "poison"
	TraitCrit   Trait = "crit"
	TraitEcho   Trait = "echo"
	TraitVorpal Trait = "vorpal"
)

// AllTraits is every trait, in roll order.
var AllTraits = []Trait{TraitPoison, TraitCrit, TraitEcho, TraitVorpal}

// Weakness and resistance sizes: a weakness doubles (triples with the
// Weakspot unique), a resistance halves. For crits it's the extra a crit
// adds; for Vorpal it's the chance.
const (
	WeakMult     = 2.0
	WeakspotMult = 3.0
	ResistMult   = 0.5
)

// Traits is what a boss is weak to and resists. Each new boss rolls its own.
type Traits struct {
	Weak   []Trait `json:"weak,omitempty"`
	Resist []Trait `json:"resist,omitempty"`
}

// Mult is how much a trait's effect is multiplied against this boss.
func (t Traits) Mult(x Trait, weakspot bool) float64 {
	for _, w := range t.Weak {
		if w == x {
			if weakspot {
				return WeakspotMult
			}
			return WeakMult
		}
	}
	for _, r := range t.Resist {
		if r == x {
			return ResistMult
		}
	}
	return 1
}

// MultFor is Mult for a loadout: the Analyser artefact makes every trait a
// weakness (always the plain ×2: with Weakspot too it was worth ×10 on a top
// gun, 24 Dec 2026), and Opportunist ignores resistances.
func (t Traits) MultFor(x Trait, lo Loadout) float64 {
	if lo.Analyser {
		return WeakMult
	}
	m := t.Mult(x, lo.Weakspot)
	if lo.Opportunist && m < 1 {
		return 1
	}
	return m
}

// traitCounts: 0, 1 or 2 weaknesses (25/50/25%), the same for resistances.
func traitCount(r RNG) int {
	switch n := r.Float64(); {
	case n < 0.25:
		return 0
	case n < 0.75:
		return 1
	}
	return 2
}

// RollTraits rolls a new boss's weaknesses and resistances: 0-2 of each,
// never the same trait both ways.
func RollTraits(r RNG) Traits {
	pool := append([]Trait(nil), AllTraits...)
	take := func(n int) []Trait {
		var out []Trait
		for range n {
			i := r.IntN(len(pool))
			out = append(out, pool[i])
			pool = append(pool[:i], pool[i+1:]...)
		}
		return out
	}
	var t Traits
	t.Weak = take(traitCount(r))
	t.Resist = take(traitCount(r))
	return t
}

// Encode stores traits as "w:poison,crit|r:echo". An empty roll is "|",
// so "" can mean "not rolled yet".
func (t Traits) Encode() string {
	j := func(ts []Trait) string {
		s := make([]string, len(ts))
		for i, x := range ts {
			s[i] = string(x)
		}
		return strings.Join(s, ",")
	}
	out := "|"
	if len(t.Weak) > 0 {
		out = "w:" + j(t.Weak) + out
	}
	if len(t.Resist) > 0 {
		out += "r:" + j(t.Resist)
	}
	return out
}

// ParseTraits reads Encode's form.
func ParseTraits(s string) Traits {
	var t Traits
	weak, resist, _ := strings.Cut(s, "|")
	split := func(part, prefix string) []Trait {
		part = strings.TrimPrefix(part, prefix)
		if part == "" {
			return nil
		}
		var out []Trait
		for _, x := range strings.Split(part, ",") {
			out = append(out, Trait(x))
		}
		return out
	}
	t.Weak = split(weak, "w:")
	t.Resist = split(resist, "r:")
	return t
}

// traitWords are the traits in words, plural where it reads better.
var traitWords = map[Trait]string{TraitPoison: "poison", TraitCrit: "crits", TraitEcho: "echoes", TraitVorpal: "Vorpal"}

func listTraits(ts []Trait) string {
	w := make([]string, len(ts))
	for i, x := range ts {
		w[i] = traitWords[x]
	}
	switch len(w) {
	case 0:
		return ""
	case 1:
		return w[0]
	}
	return strings.Join(w[:len(w)-1], ", ") + " and " + w[len(w)-1]
}

// WeakText is "Weak to poison and crits", or "".
func (t Traits) WeakText() string {
	if len(t.Weak) == 0 {
		return ""
	}
	return "Weak to " + listTraits(t.Weak)
}

// ResistText is "Resists echoes", or "".
func (t Traits) ResistText() string {
	if len(t.Resist) == 0 {
		return ""
	}
	return "Resists " + listTraits(t.Resist)
}
