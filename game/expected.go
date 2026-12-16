package game

import "math"

// Expected is what a loadout does per character on average, "all-in" (16 Dec
// 2026, review 3): DPC with its own crits, Chain Crit, Double Tap,
// Executioner, echoes, Critical Echo and poison counted. Not counted: Vorpal,
// Thunderclap, Opener, artefacts and the boss's weaknesses, which depend on
// the moment.
func Expected(lo Loadout) float64 {
	d := float64(max(10, 100+lo.DamagePct)) / 100
	if lo.LevelMult > 0 {
		d *= lo.LevelMult
	}
	if lo.TierMult > 0 {
		d *= lo.TierMult
	}
	p := CritChance(lo) / 100
	critHit := 1 + float64(BaseCritDamage+lo.CritDmgPct-100)/100
	if lo.ChainCrit {
		// Each further crit doubles, ChainCritOdds each, up to ChainCritMax.
		e, stay := 0.0, 1.0
		for i := 0; i < ChainCritMax; i++ {
			e += stay * (1 - ChainCritOdds) * math.Pow(2, float64(i))
			stay *= ChainCritOdds
		}
		critHit *= e + stay*math.Pow(2, ChainCritMax)
	}
	tap := 1.0
	if lo.DoubleTap {
		tap = 1 + DoubleTapChance
	}
	exec := 1.0
	if lo.Executioner {
		exec = 1 + ExecuteBelow*ExecutePct/100 // the last quarter of each boss
	}
	line := d * ((1 - p) + p*critHit) * tap * exec
	total := line
	if c := math.Min(EchoChanceMax, lo.EchoPct/100); c > 0 {
		share := 0.505 // 1-100% of the line
		if lo.MegaEcho {
			share = 1
		}
		n := 0.0
		for i := 1; i <= EchoMax; i++ {
			n += math.Pow(c, float64(i))
		}
		total += line * share * n
	}
	if lo.CritEcho {
		total += d * p * critHit * tap * exec
	}
	return total * (1 + float64(lo.PoisonPct)/100)
}

// AllIn is Expected for a weapon in the hands of a player of a level.
func (w *Weapon) AllIn(level int) float64 {
	lo := LoadoutOf(w)
	lo.LevelMult = LevelMult(level)
	return Expected(lo)
}
