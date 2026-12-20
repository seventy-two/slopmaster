package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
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
		return fmt.Sprintf("The %s is a %s. It's cursed! It's stuck in your hand until you use a Repair Kit.", was, it.Name()), nil
	case identified:
		return fmt.Sprintf("The %s is a %s.", was, it.Name()), nil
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
	lo := game.LoadoutOf(w)
	if w != nil && !w.Identified {
		// Its bar isn't known until it's worn: an unknown Energy weapon
		// counts as plain, so the refusal never gives its attribute away.
		lo = game.Loadout{}
	}
	if bar := game.AdrenalineCap(lo); held > bar {
		what := "that weapon's bar is"
		if w == nil {
			what = "with no weapon the bar is"
		}
		return refuse("Your artefacts are holding %d adrenaline; %s %d. Stop one first (the × on it, under your adrenaline) or wait for it to end.", int(held), what, int(bar))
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
	lo, _, err := loadout(tx, user)
	if err != nil {
		return "", err
	}
	for _, c := range game.OpenChest(rng, it.Thing, tier, game.LadderLuck(tier-1)+lo.Trophy) {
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

// activate uses an artefact: it holds its cost of the adrenaline bar while
// it runs (18 Dec 2026; it used to spend adrenaline chat had filled). The
// same effect again adds its time; different effects run side by side.
func activate(tx querier, user string, it StoredItem, now time.Time) (string, error) {
	art := game.Things[it.Thing]
	p, err := loadPlayer(tx, user)
	if err != nil {
		return "", err
	}
	weapon, err := wornWeapon(tx, user)
	if err != nil {
		return "", err
	}
	limit := game.AdrenalineCap(game.LoadoutOf(weapon))
	// Holds that have ended go (B7: they were only cleared by a knockout).
	if _, err := tx.Exec(`DELETE FROM reserves WHERE user = ? AND until <= ?`, user, now.Unix()); err != nil {
		return "", err
	}
	free, err := freeAdrenaline(tx, user, limit, now)
	if err != nil {
		return "", err
	}
	if free < float64(art.Cost) {
		if float64(art.Cost) > limit {
			return "", refuse("%s needs %d adrenaline; your bar holds %d. Energy makes it bigger.", art.Name, art.Cost, int(limit))
		}
		return "", refuse("%s needs %d adrenaline; %d is free. Artefacts running hold the rest until they end.", art.Name, art.Cost, int(free))
	}
	mins := game.ArtefactTimeSeconds / 60
	var msg string
	switch art.Effect {
	case game.EffectDamage:
		// A weaker damage artefact can't replace a stronger one still running.
		cur := p.boostAt(now)
		if cur > art.Boost {
			return "", refuse("Your %d× damage is still running for %d more minutes; %s would weaken it.",
				cur, (p.boostUntil-now.Unix()+59)/60, art.Name)
		}
		until := now.Unix() + game.ArtefactTimeSeconds
		if cur == art.Boost && art.Boost > 1 {
			// The same again adds its hour, up to two (16 Dec 2026, review 3).
			until = min(p.boostUntil+game.ArtefactTimeSeconds, now.Unix()+game.EffectMaxSeconds)
		}
		if _, err := tx.Exec(`UPDATE users SET boost = ?, boost_until = ? WHERE id = ?`, art.Boost, until, user); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("Your messages do %d× damage for the next %d minutes.", art.Boost, (until-now.Unix()+59)/60)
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
		msg = fmt.Sprintf("1 slopcoin for every character for the next %d minutes.", mins)
		if game.MidasCharsPerCoin > 1 {
			msg = fmt.Sprintf("1 slopcoin for every %d characters for the next %d minutes.", game.MidasCharsPerCoin, mins)
		}
	case game.EffectEcho:
		msg = fmt.Sprintf("Your messages can echo for the next %d minutes.", mins)
	case game.EffectFocus:
		msg = fmt.Sprintf("%d× your crit chance for the next %d minutes.", game.FocusMult, mins)
	case game.EffectDeadeye:
		msg = fmt.Sprintf("Every message crits for the next %d minutes.", mins)
	case game.EffectAnalyse:
		msg = fmt.Sprintf("Every boss counts as weak to everything you do for the next %d minutes.", mins)
	case game.EffectTaunt:
		msg = fmt.Sprintf("Raid attacks and rages land on you alone for the next %d minutes, and attacks take half as much.", mins)
	case game.EffectScavenge:
		msg = fmt.Sprintf("Your own boss kills drop an extra for the next %d minutes.", mins)
	case game.EffectHourglass:
		n, err := lengthenAll(tx, user, now)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", refuse("You have no artefacts running for the Hourglass to lengthen.")
		}
		msg = fmt.Sprintf("%d more minutes on your %d artefact%s running.", game.HourglassSeconds/60, n, plural(n))
	default:
		return "", refuse("Nothing happens.")
	}
	if art.Effect != game.EffectDamage && art.Effect != game.EffectHourglass {
		if err := startEffect(tx, user, art.Effect, now); err != nil {
			return "", err
		}
	}
	// Hold its cost until it ends: the effect's end, the boost's, or for an
	// Hourglass the latest thing it lengthened.
	var until int64
	var q string
	switch art.Effect {
	case game.EffectDamage:
		q = `SELECT boost_until FROM users WHERE id = ?`
	case game.EffectHourglass:
		q = `SELECT MAX(until) FROM reserves WHERE user = ?`
	default:
		q = `SELECT until FROM effects WHERE user = ? AND kind = '` + string(art.Effect) + `'`
	}
	if err := tx.QueryRow(q, user).Scan(&until); err != nil {
		return "", err
	}
	if err := reserve(tx, user, string(art.Effect), art.Cost, until); err != nil {
		return "", err
	}
	if err := deleteItem(tx, it.ID); err != nil {
		return "", err
	}
	if err := jobDone(tx, user, game.JobArtefacts, 1, now); err != nil { // a daily job (M6)
		return "", err
	}
	if err := ledger(tx, user, now, "artefacts", 1); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s! %s", art.Name, msg), nil
}

// lengthenAll adds the Hourglass's time to every artefact a player has
// running, the damage boost included, and says how many.
func lengthenAll(tx querier, user string, now time.Time) (int, error) {
	res, err := tx.Exec(`UPDATE effects SET until = until + ? WHERE user = ? AND until > ?`, game.HourglassSeconds, user, now.Unix())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	res, err = tx.Exec(`UPDATE users SET boost_until = boost_until + ? WHERE id = ? AND boost > 1 AND boost_until > ?`, game.HourglassSeconds, user, now.Unix())
	if err != nil {
		return 0, err
	}
	m, _ := res.RowsAffected()
	// What they hold of the adrenaline bar runs on with them.
	if _, err := tx.Exec(`UPDATE reserves SET until = until + ? WHERE user = ? AND until > ?`, game.HourglassSeconds, user, now.Unix()); err != nil {
		return 0, err
	}
	return int(n + m), nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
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
	var level int
	if v, err := loadVitals(tx, user, now); err != nil {
		return "", err
	} else {
		level = v.level
	}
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
			said = append(said, fmt.Sprintf("The %s is a %s. It's cursed! It's stuck in your hand until you use a Repair Kit.", was, got.Name()))
			if err := tx.Commit(); err != nil {
				return "", err
			}
			return strings.Join(said, " "), nil
		case old == nil || w.AllIn(level) > old.Weapon.AllIn(level):
			if err := barHolds(tx, user, w, now); err != nil {
				if why, ok := isRefused(err); ok && old != nil {
					// Better, but its bar can't hold what's running: back it goes.
					old.Equipped = false
					if _, err := wear(tx, user, *old); err != nil {
						return "", err
					}
					said = append(said, fmt.Sprintf("The %s is a %s (%.1f DPC): better, but back in the bag. %s", was, got.Name(), w.DPC(level), why))
					continue
				} else if !ok {
					return "", err
				}
			}
			said = append(said, fmt.Sprintf("The %s is a %s (%.1f DPC): better, so you keep it on.", was, got.Name(), w.DPC(level)))
		default:
			old.Equipped = false
			if _, err := wear(tx, user, *old); err != nil {
				return "", err
			}
			said = append(said, fmt.Sprintf("The %s is a %s (%.1f DPC): not better, back in the bag.", was, got.Name(), w.DPC(level)))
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

// SellUnknown is the bag's rarity-filtered sell: every weapon with no
// power-ups slotted up to a rarity, identified or not (18 Dec 2026, the
// user; it sold only unidentified ones before).
func (s *Store) SellUnknown(user string, upTo game.Rarity) (string, error) {
	return s.sellBare(user, upTo)
}

// SellBare sells every weapon in the bag with no power-ups slotted, whatever
// its rarity or tier, for one total (17 Dec 2026). The worn weapon stays.
func (s *Store) SellBare(user string) (string, error) {
	return s.sellBare(user, game.Ultimate)
}

func (s *Store) sellBare(user string, upTo game.Rarity) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	all, err := items(tx, user, `AND kind = ? AND equipped = 0`, game.KindWeapon)
	if err != nil {
		return "", err
	}
	var n int
	var coins int64
	for _, it := range all {
		if it.Weapon == nil || len(it.Weapon.PowerUps) > 0 || it.Rarity > upTo {
			continue
		}
		if err := deleteItem(tx, it.ID); err != nil {
			return "", err
		}
		n++
		coins += sellValue(it)
	}
	if n == 0 {
		if upTo < game.Ultimate {
			return "", refuse("No weapons without power-ups up to %s to sell.", upTo)
		}
		return "", refuse("No weapons without power-ups to sell.")
	}
	var total int64
	if err := tx.QueryRow(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ? RETURNING slopcoin`, coins, user).Scan(&total); err != nil {
		return "", err
	}
	// Selling takes no time from the caller; the ledger's day is today's.
	if err := ledger(tx, user, time.Now(), "coins:earned", coins); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Sold %d weapon%s for %s slopcoin (%s in all).", n, plural(n), commas(coins), commas(total)), nil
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
	// Selling takes no time from the caller; the ledger's day is today's.
	if err := ledger(tx, user, time.Now(), "coins:earned", coins); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Sold the %s for %s slopcoin (%s in all).", it.Name(), commas(coins), commas(total)), nil
}

// isRefused says whether an error is a rule saying no, and why.
func isRefused(err error) (string, bool) {
	var r ErrRefused
	if errors.As(err, &r) {
		return r.Why, true
	}
	return "", false
}
