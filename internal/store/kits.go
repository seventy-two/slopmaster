package store

import (
	"fmt"

	"github.com/seventy-two/slopmaster/game"
)

// useKit uses a kit on the worn weapon.
func useKit(tx querier, user string, it StoredItem) (string, error) {
	w, err := worn(tx, user, "weapon")
	if err != nil {
		return "", err
	}
	if w == nil {
		return "", refuse("Wear a weapon to use a kit on it.")
	}
	was := w.Name()
	switch it.Thing {
	case "repair":
		if !w.Weapon.Cursed() {
			return "", refuse("Your %s isn't cursed.", was)
		}
		w.Weapon.Level = 0
	case "upgrade":
		if !w.Weapon.Power {
			return "", refuse("An Upgrade Kit only works on a Weapon of Power.")
		}
		if w.Weapon.Slots >= game.MaxSlots {
			return "", refuse("Your %s already has the most slots a weapon can have (%d).", was, game.MaxSlots)
		}
		w.Weapon.Slots++
	case "extractor":
		return "", refuse("Pick the power-up to take out.")
	case "gold":
		switch {
		case w.Weapon.Power:
			// Retune (M4): a Weapon of Power gains tiers, up to your boss.
			boss, err := tierOf(tx, user)
			if err != nil {
				return "", err
			}
			old := max(1, w.Weapon.Tier)
			to := game.Retune(old, boss)
			if to == old {
				return "", refuse("Your %s is tier %d, as high as the boss you're on (%d) allows.", was, old, boss)
			}
			w.Weapon.Tier = to
			if err := saveItem(tx, w.Item); err != nil {
				return "", err
			}
			if err := deleteItem(tx, it.ID); err != nil {
				return "", err
			}
			return fmt.Sprintf("Your %s goes from tier %d to tier %d.", w.Name(), old, to), nil
		case w.Weapon.Cursed():
			return "", refuse("A Gold Upgrade Kit won't work on a cursed weapon. Repair it first.")
		}
		w.Weapon.Power = true
		w.Weapon.Slots = 5 + w.Weapon.Level
	default:
		return "", refuse("Nothing happens.")
	}
	if err := saveItem(tx, w.Item); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	switch it.Thing {
	case "repair":
		return fmt.Sprintf("The curse lifts: your %s is now %s.", was, game.A(w.Name())), nil
	case "upgrade":
		return fmt.Sprintf("Your %s now has %d power-up slots.", w.Name(), w.Weapon.Slots), nil
	}
	return fmt.Sprintf("Your %s is now %s with %d power-up slots.", was, game.A(w.Name()), w.Weapon.Slots), nil
}
