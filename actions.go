package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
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
		return fmt.Sprintf("The %s is a %s. It's cursed! It's stuck in your hand until you use a Repair Kit.", was, it.Name()), nil
	case identified:
		return fmt.Sprintf("The %s is a %s.", was, it.Name()), nil
	}
	return fmt.Sprintf("You wield the %s.", it.Name()), nil
}

// Unequip takes off whatever is worn in a slot, unless it's cursed.
func (s *Store) Unequip(user, slot string) (string, error) {
	cur, err := worn(s.db, user, slot)
	if err != nil {
		return "", err
	}
	if cur == nil {
		return "", refuse("You aren't wearing anything there.")
	}
	if cur.Weapon.Cursed() {
		return "", refuse("Your %s is cursed: you can't let go of it until you use a Repair Kit.", cur.Name())
	}
	if _, err := s.db.Exec(`UPDATE items SET equipped = 0 WHERE id = ?`, cur.ID); err != nil {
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
	if ok, why := game.CanSlot(weapon, it.Thing); !ok {
		return "", ErrRefused{why}
	}
	w.Weapon.PowerUps = append(w.Weapon.PowerUps, it.Thing)
	if err := saveItem(tx, w.Item); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s slotted into your %s (%d of %d slots).", it.Name(), w.Name(), len(w.Weapon.PowerUps), w.Weapon.Slots), nil
}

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
	case "gold":
		switch {
		case w.Weapon.Power:
			return "", refuse("Your %s is already a Weapon of Power.", was)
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
		return fmt.Sprintf("The curse lifts: your %s is now a %s.", was, w.Name()), nil
	case "upgrade":
		return fmt.Sprintf("Your %s now has %d power-up slots.", w.Name(), w.Weapon.Slots), nil
	}
	return fmt.Sprintf("Your %s is now a %s with %d power-up slots.", was, w.Name(), w.Weapon.Slots), nil
}

// openChest opens a chest with its key, using both up. A chest with no Key
// (the Welcome Pack) just opens.
func openChest(tx querier, user string, it StoredItem, now time.Time) (string, error) {
	chest := game.Things[it.Thing]
	used := []int64{it.ID}
	if chest.Key != "" {
		keys, err := items(tx, user, `AND kind = ? AND json_extract(data, '$.thing') = ?`, game.KindKey, chest.Key)
		if err != nil {
			return "", err
		}
		if len(keys) == 0 {
			return "", refuse("You need a %s to open the %s.", game.Things[chest.Key].Name, chest.Name)
		}
		used = append(used, keys[len(keys)-1].ID)
	}
	rng := rand.New(rand.NewPCG(uint64(it.ID), rngSalt^0xc4e57))
	var got []string
	tier, err := tierOf(tx, user)
	if err != nil {
		return "", err
	}
	for _, c := range game.OpenChest(rng, it.Thing, tier) {
		if _, err := addItem(tx, user, c, "a "+chest.Name, now); err != nil {
			return "", err
		}
		got = append(got, c.Name())
	}
	for _, id := range used {
		if err := deleteItem(tx, id); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("The %s held: %s.", chest.Name, strings.Join(got, ", ")), nil
}

// activate spends adrenaline on an artefact. A new one replaces any still
// running with the same effect; different effects run side by side.
func activate(tx querier, user string, it StoredItem, now time.Time) (string, error) {
	art := game.Things[it.Thing]
	p, err := loadPlayer(tx, user)
	if err != nil {
		return "", err
	}
	if p.adrenaline < float64(art.Cost) {
		return "", refuse("%s needs %d adrenaline; you have %d. Keep chatting.", art.Name, art.Cost, int(p.adrenaline))
	}
	mins := game.ArtefactTimeSeconds / 60
	var msg string
	switch art.Effect {
	case game.EffectDamage:
		// A weaker damage artefact can't replace a stronger one still running.
		if cur := p.boostAt(now); cur > art.Boost {
			return "", refuse("Your %d× damage is still running for %d more minutes; %s would weaken it.",
				cur, (p.boostUntil-now.Unix()+59)/60, art.Name)
		}
		until := now.Add(game.ArtefactTimeSeconds * time.Second).Unix()
		if _, err := tx.Exec(`UPDATE users SET boost = ?, boost_until = ? WHERE id = ?`, art.Boost, until, user); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("Your messages do %d× damage for the next %d minutes.", art.Boost, mins)
	case game.EffectRegen:
		v, err := loadVitals(tx, user, now)
		if err != nil {
			return "", err
		}
		if v.out {
			return "", refuse("You're knocked out: a Booster can't get you up, a Medkit can.")
		}
		if err := setHP(tx, user, float64(v.max), now); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("Back to full HP, and healing %d× as fast for the next %d minutes.", game.RegenMult, mins)
	case game.EffectShield:
		msg = fmt.Sprintf("Raid boss attacks and rages on you are blocked for the next %d minutes.", mins)
	case game.EffectLuck:
		msg = fmt.Sprintf("%d× the chance to find things for the next %d minutes.", game.CharmMult, mins)
	case game.EffectVenom:
		msg = fmt.Sprintf("%d× poison for the next %d minutes.", game.VenomMult, mins)
	case game.EffectVorpal:
		msg = fmt.Sprintf("+%g%% Vorpal chance a message for the next %d minutes.", game.VorpalEdgeChance*100, mins)
	case game.EffectMidas:
		msg = fmt.Sprintf("1 slopcoin for every %d characters for the next %d minutes.", game.MidasCharsPerCoin, mins)
	case game.EffectEcho:
		msg = fmt.Sprintf("Your messages can echo for the next %d minutes.", mins)
	case game.EffectFocus:
		msg = fmt.Sprintf("%d× your crit chance for the next %d minutes.", game.FocusMult, mins)
	case game.EffectDeadeye:
		msg = fmt.Sprintf("Every message crits for the next %d minutes.", mins)
	default:
		return "", refuse("Nothing happens.")
	}
	if art.Effect != game.EffectDamage {
		if err := startEffect(tx, user, art.Effect, now); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(`UPDATE users SET adrenaline = adrenaline - ? WHERE id = ?`, art.Cost, user); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s! %s", art.Name, msg), nil
}

// Sell sells an item from the bag for slopcoin.
func (s *Store) Sell(user string, itemID int64) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	it, err := item(tx, user, itemID)
	if err != nil {
		return "", err
	}
	if it.Equipped {
		return "", refuse("Take the %s off before selling it.", it.Name())
	}
	coins := sellValue(it)
	if coins <= 0 && it.Source != ExchangeSource {
		return "", refuse("Pets aren't for sale.")
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	var total int64
	if err := tx.QueryRow(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ? RETURNING slopcoin`, coins, user).Scan(&total); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	if coins == 0 {
		return fmt.Sprintf("Got rid of the %s: bought on the Slop Exchange, it's worth nothing to the game.", it.Name()), nil
	}
	return fmt.Sprintf("Sold the %s for %d slopcoin (%d in all).", it.Name(), coins, total), nil
}

// isRefused says whether an error is a rule saying no, and why.
func isRefused(err error) (string, bool) {
	var r ErrRefused
	if errors.As(err, &r) {
		return r.Why, true
	}
	return "", false
}
