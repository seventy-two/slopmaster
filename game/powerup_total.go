package game

import (
	"fmt"
	"strconv"
)

// PowerUpTotal says in a few words what n of one power-up add up to on a
// weapon ("+80%" for eight Damage), for the slot list on weapon cards. The
// numbers come from LoadoutOf, so they are the ones the game plays by.
func PowerUpTotal(id string, n int) string {
	w := &Weapon{Identified: true, Power: true, Slots: n}
	for range n {
		w.PowerUps = append(w.PowerUps, id)
	}
	lo := LoadoutOf(w)
	switch id {
	case "damage", "damage5":
		return fmt.Sprintf("+%d%%", lo.PowerDamagePct)
	case "poison", "poison5", "poisonp", "poisonpp":
		return fmt.Sprintf("%d%% poison", lo.PoisonPct)
	case "vorpal":
		return fmt.Sprintf("1 in %.0f", 1/VorpalChance)
	case "megavorpal":
		return fmt.Sprintf("1 in %.0f", 1/MegaVorpalChance)
	case "lucky", "superlucky":
		return "+" + strconv.FormatFloat(lo.FindPct, 'f', -1, 64) + "% finds"
	case "energy":
		return fmt.Sprintf("+%d bar", lo.EnergyPct)
	case "trophy":
		return fmt.Sprintf("+%.0f%% luck", lo.Trophy*100)
	case "vampire":
		return fmt.Sprintf("heals %d%%", lo.LifestealPct)
	case "echop", "superecho":
		return fmt.Sprintf("+%.0f%% echo", lo.EchoPct)
	case "megaecho":
		return "full echoes"
	case "padding":
		return fmt.Sprintf("%d chars min", lo.MinChars)
	case "crit", "megacrit":
		return fmt.Sprintf("+%d%% chance", lo.CritPct)
	case "critdmg", "megacritdmg":
		return fmt.Sprintf("+%d%%", lo.CritDmgPct)
	case "supercrit":
		return fmt.Sprintf("+%d%%, +%d%% dmg", lo.CritPct, lo.CritDmgPct)
	case "secondwind":
		return "saves you once"
	case "opener":
		return fmt.Sprintf("%d× first hit", OpenerMult)
	case "thorns":
		s := strconv.Itoa(ThornsChars * lo.Thorns)
		if len(s) > 3 {
			s = s[:len(s)-3] + "," + s[len(s)-3:]
		}
		return s + " chars back"
	case "megalucky":
		return "2× finds"
	}
	return ""
}
