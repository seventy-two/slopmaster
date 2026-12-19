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
	{Instagib, "Instagib", "Every message crits; poison and echoes do nothing."},
	{Arena, "Arena", "Power-ups do nothing: only your gun's rarity, level, attribute, special effects and tier count (and your level)."},
	{Berserk, "Berserk", "Everyone does +50% raid damage, and its attacks take 50% more."},
	{LastMan, "Last Man Standing", "No Medkits or revives until it dies; everyone still standing at the kill gets an extra drop."},
	{SuddenDeath, "Sudden Death", "50% more hit points, but it starts tiring at 2 hours, not 3."},
}

// MutatorChance is a raid boss's chance to spawn with a mutator.
const MutatorChance = 1.0 / 3

// Mutator sizes.
const (
	BerserkMult     = 1.5         // Berserk: x raid damage, and x its attacks
	SuddenDeathHP   = 1.5         // Sudden Death: x hit points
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

// Mutated is the boss with a mutator (Sudden Death: more hit points).
func (b Boss) Mutated(m Mutator) Boss {
	b.Mutator = m
	if m == SuddenDeath {
		b.HP = roundHP(float64(b.HP) * SuddenDeathHP)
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
