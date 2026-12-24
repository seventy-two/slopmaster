package game

import "math"

// Mutators (the Season 2 review, M3, the user's yes): one raid boss in
// MutatorEvery spawns with a UT-style mutator that bends the rules for that
// fight, shown on its card. With six or more raid bosses a day they should
// feel different, and a fight where the dominant build is switched off
// makes other guns matter without nerfing anything. Ladder bosses never
// have one.
type Mutator string

const (
	NoMutator   Mutator = ""
	Instagib    Mutator = "instagib"
	Arena       Mutator = "arena"
	Berserk     Mutator = "berserk"
	LastMan     Mutator = "lastman"
	SuddenDeath Mutator = "sudden"
)

// MutatorInfo is a mutator's name and what it does, for the card and Help.
type MutatorInfo struct {
	ID   Mutator
	Name string
	Desc string
}

// Mutators, each as likely as the others.
var Mutators = []MutatorInfo{
	{Instagib, "Instagib", "Every message crits. Poison and echoes do nothing."},
	{Arena, "Arena", "Power-ups add no damage or healing: only the gun itself, your level, artefacts and the Slop Grid count. She has a quarter of the hit points to match."},
	{Berserk, "Berserk", "You all do 50% more raid damage, and its attacks hit 50% harder."},
	{LastMan, "Last Man Standing", "No Medkits until it's dead. Everyone still standing then gets an extra drop."},
	{SuddenDeath, "Sudden Death", "50% more hit points, but it starts to tire after 2 hours, not 3."},
}

// MutatorChance is a raid boss's chance to spawn with a mutator.
const MutatorChance = 1.0 / 3

// Mutator sizes.
const (
	BerserkMult   = 1.5 // Berserk: x raid damage, and x its attacks
	SuddenDeathHP = 1.5 // Sudden Death: x hit points
	// ArenaHP: Arena, x hit points (24 Dec 2026, the user). A raid boss is
	// sized by what guns do with their power-ups, so with those off the first
	// two got away with 12% and 21% done.
	ArenaHP         = 0.25
	SuddenDeathTire = 2 * 60 * 60 // Sudden Death: tires from this old
)

// MutatorOf is a mutator's details (ok false for none).
func MutatorOf(m Mutator) (MutatorInfo, bool) {
	for _, mi := range Mutators {
		if mi.ID == m {
			return mi, true
		}
	}
	return MutatorInfo{}, false
}

// RollMutator picks a new raid boss's mutator: usually none.
func RollMutator(r RNG) Mutator {
	if r.Float64() >= MutatorChance {
		return NoMutator
	}
	return Mutators[r.IntN(len(Mutators))].ID
}

// Mutated is the boss with a mutator (Sudden Death has more hit points, Arena fewer).
func (b Boss) Mutated(m Mutator) Boss {
	b.Mutator = m
	switch m {
	case SuddenDeath:
		b.HP = roundHP(float64(b.HP) * SuddenDeathHP)
	case Arena:
		b.HP = roundHP(float64(b.HP) * ArenaHP)
	}
	return b
}

// TireFromSecs is how old the boss is when it starts tiring.
func (b Boss) TireFromSecs() int64 {
	if b.Mutator == SuddenDeath {
		return SuddenDeathTire
	}
	return TireFrom
}

// ArenaWeapon is a weapon as Arena counts it: no power-ups.
func ArenaWeapon(w *Weapon) *Weapon {
	if w == nil {
		return nil
	}
	c := *w
	c.PowerUps = nil
	return &c
}

// MutatedSweep is an attack's share of max HP under a mutator (Berserk hits
// harder, never past SweepMax).
func MutatedSweep(share float64, m Mutator) float64 {
	if m == Berserk {
		return math.Min(SweepMax, share*BerserkMult)
	}
	return share
}
