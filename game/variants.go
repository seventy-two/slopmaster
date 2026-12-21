package game

// Variant is a tougher form a boss can spawn as, with better drops.
type Variant string

const (
	Normal  Variant = ""
	Mega    Variant = "mega"
	Mecha   Variant = "mecha"
	Nuclear Variant = "nuclear"
	Void    Variant = "void"
)

// VariantInfo is a variant's odds and what it changes.
type VariantInfo struct {
	Variant Variant
	Prefix  string
	Chance  float64 // of a spawn
	HP      float64 // hit points multiplier
	Luck    float64 // extra drop luck
}

// Variants, rarest last.
var Variants = []VariantInfo{
	{Mega, "Mega", 0.15, 1.5, 0.15},
	{Mecha, "Mecha", 0.08, 2, 0.3},
	{Nuclear, "Nuclear", 0.05, 2.5, 0.5},
	{Void, "Void", 0.02, 3, 0.8},
}

func variantInfo(v Variant) (VariantInfo, bool) {
	for _, vi := range Variants {
		if vi.Variant == v {
			return vi, true
		}
	}
	return VariantInfo{}, false
}

// RollVariant picks how a new boss spawns: usually Normal.
func RollVariant(r RNG) Variant {
	u := r.Float64()
	for i := len(Variants) - 1; i >= 0; i-- { // rarest first
		if u < Variants[i].Chance {
			return Variants[i].Variant
		}
		u -= Variants[i].Chance
	}
	return Normal
}

// StrongEvery: every sixth raid boss spawns stronger than Mega, as Mecha,
// Nuclear or Void (16 Dec 2026, the user).
const StrongEvery = 6

// StrongRaid says whether raid boss n (from 0) is one of those.
func StrongRaid(n int) bool { return (n+1)%StrongEvery == 0 }

// RollStrongVariant picks Mecha, Nuclear or Void, by their usual odds against each other.
func RollStrongVariant(r RNG) Variant {
	var total float64
	for _, vi := range Variants {
		if vi.Variant != Mega {
			total += vi.Chance
		}
	}
	u := r.Float64() * total
	for i := len(Variants) - 1; i >= 0; i-- {
		if Variants[i].Variant == Mega {
			continue
		}
		if u < Variants[i].Chance {
			return Variants[i].Variant
		}
		u -= Variants[i].Chance
	}
	return Mecha
}

// With is the boss as a variant: more hit points, better drops, a new name.
func (b Boss) With(v Variant) Boss {
	vi, ok := variantInfo(v)
	if !ok {
		return b
	}
	b.Variant = v
	b.Name = vi.Prefix + "-" + b.Name
	b.HP = roundHP(float64(b.HP) * vi.HP)
	b.Luck = vi.Luck
	return b
}
