package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// ErrRefused is an action the rules don't allow; its message says why.
type ErrRefused struct{ Why string }

func (e ErrRefused) Error() string { return e.Why }

func refuse(format string, args ...any) error { return ErrRefused{fmt.Sprintf(format, args...)} }

// Use does the obvious thing with an item and says what happened: wears a
// weapon or pet, slots a power-up into the worn weapon, uses a kit on it,
// opens a chest with its key, or activates an artefact.
func (s *Store) Use(user string, itemID int64, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	it, err := item(tx, user, itemID)
	if err != nil {
		return "", err
	}
	msg, err := use(tx, user, it, now)
	if err != nil {
		return "", err
	}
	return msg, tx.Commit()
}

func use(tx querier, user string, it StoredItem, now time.Time) (string, error) {
	switch it.Kind {
	case game.KindWeapon, game.KindPet:
		if it.Kind == game.KindWeapon && !it.Equipped {
			if err := barHolds(tx, user, it.Weapon, now); err != nil {
				return "", err
			}
		}
		return wear(tx, user, it)
	case game.KindPowerUp:
		return slotIn(tx, user, it)
	case game.KindKit:
		if it.Thing == "medkit" {
			return useMedkit(tx, user, it, now)
		}
		return useKit(tx, user, it)
	case game.KindKey:
		return "", refuse("Keys are used by opening the chest they fit.")
	case game.KindChest:
		return openChest(tx, user, it, now)
	case game.KindArtefact:
		return activate(tx, user, it, now)
	}
	return "", refuse("Nothing happens.")
}

// wear puts on a weapon (identifying it) or a pet. A cursed weapon in hand
// can't be swapped.
func wear(tx querier, user string, it StoredItem) (string, error) {
	slot := it.Slot()
	if it.Equipped {
		return "", refuse("You're already wearing that.")
	}
	cur, err := worn(tx, user, slot)
	if err != nil {
		return "", err
	}
	if cur != nil && cur.Weapon.Cursed() {
		return "", refuse("Your %s is cursed: you can't let go of it until you use a Repair Kit.", cur.Name())
	}
	if _, err := tx.Exec(`UPDATE items SET equipped = 0 WHERE user = ? AND slot = ?`, user, slot); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE items SET equipped = 1 WHERE id = ?`, it.ID); err != nil {
		return "", err
	}
	if it.Kind != game.KindWeapon {
		return fmt.Sprintf("You take the %s along.", it.Name()), nil
	}
	was := it.Name()
	identified := !it.Weapon.Identified
	it.Weapon.Identified = true
	if err := saveItem(tx, it.Item); err != nil {
		return "", err
	}
	switch {
	case it.Weapon.Cursed():
		return fmt.Sprintf("The %s is %s. It's cursed! It's stuck in your hand until you use a Repair Kit.", was, game.A(it.Name())), nil
	case identified:
		return fmt.Sprintf("The %s is %s.", was, game.A(it.Name())), nil
	}
	return fmt.Sprintf("You wield the %s.", it.Name()), nil
}

// barHolds refuses a weapon swap that would leave running artefacts holding
// more adrenaline than the new weapon's bar (B2, 19 Dec 2026: the bar was
// only checked when an artefact started, so an Energy gun could start them
// and a damage gun carry them). w nil is no weapon at all.
func barHolds(q querier, user string, w *game.Weapon, now time.Time) error {
	held, err := reserved(q, user, now)
	if err != nil {
		return err
	}
	g, err := gridOf(q, user)
	if err != nil {
		return err
	}
	lo := game.LoadoutOf(w)
	if w != nil && !w.Identified {
		// Its bar isn't known until it's worn: an unknown Energy weapon
		// counts as plain, so the refusal never gives its attribute away.
		lo = game.Loadout{}
	}
	if bar := game.AdrenalineCap(lo.WithGrid(g)); held > bar {
		what := "that weapon's bar is"
		if w == nil {
			what = "with no weapon the bar is"
		}
		return refuse("Your artefacts are holding %d adrenaline, but %s %d. Wait for one to end, or stop it with the × on it, under your adrenaline.", int(held), what, int(bar))
	}
	return nil
}

// Unequip takes off whatever is worn in a slot, unless it's cursed (or,
// for a weapon, the bare bar can't hold the artefacts running).
// It reads, checks and writes in one transaction (B7), like every other
// bag action, so a message landing in between can't slip past the checks.
func (s *Store) Unequip(user, slot string, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	cur, err := worn(tx, user, slot)
	if err != nil {
		return "", err
	}
	if cur == nil {
		return "", refuse("You aren't wearing anything there.")
	}
	if cur.Weapon.Cursed() {
		return "", refuse("Your %s is cursed: you can't let go of it until you use a Repair Kit.", cur.Name())
	}
	if slot == "weapon" {
		if err := barHolds(tx, user, nil, now); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(`UPDATE items SET equipped = 0 WHERE id = ?`, cur.ID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("You put the %s away.", cur.Name()), nil
}

// slotIn puts a power-up into the worn Weapon of Power, for good.
func slotIn(tx querier, user string, it StoredItem) (string, error) {
	w, err := worn(tx, user, "weapon")
	if err != nil {
		return "", err
	}
	var weapon *game.Weapon
	if w != nil {
		weapon = w.Weapon
	}
	g, err := gridOf(tx, user)
	if err != nil {
		return "", err
	}
	if ok, why := game.CanSlotWith(weapon, it.Thing, g.ExtraSlots()); !ok {
		return "", ErrRefused{why}
	}
	w.Weapon.PowerUps = append(w.Weapon.PowerUps, it.Thing)
	if err := saveItem(tx, w.Item); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s slotted into your %s (%d of %d slots).", it.Name(), w.Name(), len(w.Weapon.PowerUps), w.Weapon.Slots+g.ExtraSlots()), nil
}

// Extract uses an Extractor on the worn Weapon of Power: the power-up in
// slot (from 0) comes out and goes back in the bag (16 Dec 2026, review 3).
func (s *Store) Extract(user string, itemID int64, slot int, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	it, err := item(tx, user, itemID)
	if err != nil {
		return "", err
	}
	if it.Kind != game.KindKit || it.Thing != "extractor" {
		return "", refuse("That isn't an Extractor.")
	}
	w, err := worn(tx, user, "weapon")
	if err != nil {
		return "", err
	}
	if w == nil || !w.Weapon.Power || len(w.Weapon.PowerUps) == 0 {
		return "", refuse("Wear a Weapon of Power with a power-up in it.")
	}
	if slot < 0 || slot >= len(w.Weapon.PowerUps) {
		return "", refuse("Pick a power-up to take out.")
	}
	pu := w.Weapon.PowerUps[slot]
	w.Weapon.PowerUps = append(w.Weapon.PowerUps[:slot:slot], w.Weapon.PowerUps[slot+1:]...)
	if err := saveItem(tx, w.Item); err != nil {
		return "", err
	}
	if _, err := addItem(tx, user, game.Item{Kind: game.KindPowerUp, Thing: pu}, "an Extractor", now); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("The %s comes out of your %s and goes in your bag.", game.Things[pu].Name, w.Name()), nil
}

// TryOn wears unidentified weapons to identify them (one, or with itemID 0
// all of them) and puts the worn one back on unless the new one is better
// (by the all-in figure) or cursed. A cursed one sticks, and ends a "try
// on all" (16 Dec 2026, review 3).
func (s *Store) TryOn(user string, itemID int64, now time.Time) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var try []StoredItem
	if itemID != 0 {
		it, err := item(tx, user, itemID)
		if err != nil {
			return "", err
		}
		if it.Kind != game.KindWeapon || it.Weapon.Identified {
			return "", refuse("Only unidentified weapons can be tried on.")
		}
		try = append(try, it)
	} else {
		all, err := items(tx, user, `AND kind = ? AND equipped = 0 AND json_extract(data, '$.weapon.identified') IS NOT 1`, game.KindWeapon)
		if err != nil {
			return "", err
		}
		slices.Reverse(all) // oldest first
		try = all
	}
	if len(try) == 0 {
		return "", refuse("You have no unidentified weapons.")
	}
	v, err := loadVitals(tx, user, now)
	if err != nil {
		return "", err
	}
	level, grid := v.level, v.grid
	var said []string
	for _, it := range try {
		old, err := worn(tx, user, "weapon")
		if err != nil {
			return "", err
		}
		if old != nil && old.Weapon.Cursed() {
			return "", refuse("Your %s is cursed: you can't let go of it until you use a Repair Kit.", old.Name())
		}
		was := it.Name()
		if _, err := wear(tx, user, it); err != nil {
			return "", err
		}
		got, err := item(tx, user, it.ID)
		if err != nil {
			return "", err
		}
		w := got.Weapon
		switch {
		case w.Cursed():
			said = append(said, fmt.Sprintf("The %s is %s. It's cursed! It's stuck in your hand until you use a Repair Kit.", was, game.A(got.Name())))
			if err := tx.Commit(); err != nil {
				return "", err
			}
			return strings.Join(said, " "), nil
		case old == nil || w.AllIn(level, grid) > old.Weapon.AllIn(level, grid):
			if err := barHolds(tx, user, w, now); err != nil {
				if why, ok := IsRefused(err); ok && old != nil {
					// Better, but its bar can't hold what's running: back it goes.
					old.Equipped = false
					if _, err := wear(tx, user, *old); err != nil {
						return "", err
					}
					said = append(said, fmt.Sprintf("The %s is %s (%.1f DPC): better, but back in the bag. %s", was, game.A(got.Name()), w.DPC(level, grid), why))
					continue
				} else if !ok {
					return "", err
				}
			}
			said = append(said, fmt.Sprintf("The %s is %s (%.1f DPC): better, so you keep it on.", was, game.A(got.Name()), w.DPC(level, grid)))
		default:
			old.Equipped = false
			if _, err := wear(tx, user, *old); err != nil {
				return "", err
			}
			said = append(said, fmt.Sprintf("The %s is %s (%.1f DPC): not better, back in the bag.", was, game.A(got.Name()), w.DPC(level, grid)))
		}
	}
	if len(said) > 4 {
		said = append(said[:3], fmt.Sprintf("…and %d more.", len(said)-3))
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return strings.Join(said, " "), nil
}

// IsRefused says whether an error is a rule saying no, and why.
func IsRefused(err error) (string, bool) {
	var r ErrRefused
	if errors.As(err, &r) {
		return r.Why, true
	}
	return "", false
}
