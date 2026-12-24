package store

import (
	"slices"

	"github.com/seventy-two/slopmaster/game"
)

// How the bots pick a gun and spend their coin (24 Dec 2026, the user: their
// average hit was a hundredth of the top players', as they filled a gun with
// whatever dropped first and sold the rare power-ups that came after).

// botKeeps are the power-ups a bot holds on to for its next gun, as many of
// each as one gun takes. The rest are sold once they don't fit.
var botKeeps = []string{"damage5", "damage", "megacritdmg", "megacrit", "supercrit", "critdmg", "crit",
	"megavorpal", "vorpal", "poisonpp", "poisonp", "poison5", "poison",
	"megaecho", "superecho", "echop", "opener", "padding", "secondwind"}

// botFirst go in ahead of anything else: game.Expected doesn't count them.
var botFirst = []string{"megavorpal", "vorpal"}

const (
	// botSwapGain: a new gun has to beat the worn one by this much, both with
	// the best of the bag in, as the worn one's power-ups go with it.
	botSwapGain = 1.05
	// botSpare is the slots a bot leaves for botKeeps: Lucky, Energy and the
	// like would fill a new gun before anything better dropped.
	botSpare = 5
	// botMeltAt is the weapon pot's points a bot melts at: Ancient Crates.
	botMeltAt = 200
	// botPurse is what a bot keeps back for Medkits, kits and keys when it
	// buys botTreat.
	botPurse = 2000
	botTreat = "crate8"
	// botRetune: a gun this many tiers behind is worth a Gold Upgrade Kit.
	botRetune = 5
)

// botFit is a weapon with the best of the loose power-ups in it (those that
// add the most first), what it then does a character, and the power-ups in
// the order they'd go in. w itself isn't changed.
func botFit(w *game.Weapon, loose []string, level int, g game.Grid) (allIn float64, order []string) {
	c := *w
	c.PowerUps = slices.Clone(w.PowerUps)
	left := slices.Clone(loose)
	put := func(i int) {
		c.PowerUps = append(c.PowerUps, left[i])
		order = append(order, left[i])
		left = slices.Delete(left, i, i+1)
	}
	fits := func(id string) bool {
		extra := g.ExtraSlots()
		if !slices.Contains(botKeeps, id) {
			extra -= botSpare
		}
		ok, _ := game.CanSlotWith(&c, id, extra)
		return ok
	}
	for _, id := range botFirst {
		if i := slices.Index(left, id); i >= 0 && fits(id) {
			put(i)
		}
	}
	// Equal gains (the ones Expected doesn't count) go in by botPowerUps.
	slices.SortStableFunc(left, func(a, b string) int { return slices.Index(botPowerUps, a) - slices.Index(botPowerUps, b) })
	for {
		best, bestDoes := -1, 0.0
		seen := map[string]bool{}
		n := len(c.PowerUps)
		for i, id := range left {
			if seen[id] || !fits(id) {
				continue
			}
			seen[id] = true
			c.PowerUps = append(c.PowerUps[:n:n], id)
			if does := c.AllIn(level, g); does > bestDoes {
				best, bestDoes = i, does
			}
			c.PowerUps = c.PowerUps[:n]
		}
		if best < 0 {
			return c.AllIn(level, g), order
		}
		put(best)
	}
}

// botGear is what a bot's bag says to do about its gun: wear another (its
// item ID, or 0), or else the power-up to slot next ("" for none). keep is a
// spare worth holding on to (or 0): a better gun than the worn one with
// nothing in either, which only wants the power-ups saved up for it.
func (s *Store) botGear(id string, me *MeView) (wear int64, slot string, keep int64, err error) {
	all, err := items(s.db, id, `AND kind IN (?, ?)`, game.KindWeapon, game.KindPowerUp)
	if err != nil {
		return 0, "", 0, err
	}
	g, err := gridOf(s.db, id)
	if err != nil {
		return 0, "", 0, err
	}
	level, err := levelOf(s.db, id)
	if err != nil {
		return 0, "", 0, err
	}
	var loose []string
	kit := me.Slopcoin >= game.Price("gold")
	for _, it := range all {
		if it.Kind == game.KindPowerUp {
			loose = append(loose, it.Thing)
		}
	}
	for _, it := range me.Items {
		kit = kit || it.Thing == "gold"
	}
	var bestID, wornID int64
	var best, worn, keepBare, wornBare float64
	for _, it := range all {
		w := it.Weapon
		if it.Kind != game.KindWeapon || w == nil || !w.Identified {
			continue
		}
		if it.Equipped && w.Cursed() {
			return 0, "", 0, nil // stuck with it, and nothing worth putting in it
		}
		if kit && !w.Power && !w.Cursed() { // a Gold Upgrade Kit away from slots
			up := *w
			up.Power, up.Slots = true, 5+w.Level
			w = &up
		}
		does, order := botFit(w, loose, level, g)
		empty := *w
		empty.PowerUps = nil
		bare := empty.AllIn(level, g) * float64(empty.Slots)
		if it.Equipped {
			worn, wornID, wornBare = does, it.ID, bare
			if it.Weapon.Power && len(order) > 0 {
				slot = order[0]
			}
			continue
		}
		if does > best {
			best, bestID = does, it.ID
		}
		if bare > keepBare {
			keepBare, keep = bare, it.ID
		}
	}
	if bestID != 0 && (wornID == 0 || best > worn*botSwapGain) {
		return bestID, "", 0, nil
	}
	if keepBare <= wornBare {
		keep = 0
	}
	return 0, slot, keep, nil
}

// botBuys is what a bot should buy now, "" for nothing: a Medkit when it's
// knocked out, kits for its gun, the key to a chest it has, and with plenty
// over, a crate.
func botBuys(me *MeView, w *game.Weapon, boss int, noMedkits bool) string {
	have := map[string]int{}
	for _, it := range me.Items {
		have[it.Thing]++
	}
	want := func(thing string) bool { return have[thing] == 0 && me.Slopcoin >= game.Price(thing) }
	if me.Out && !noMedkits && want("medkit") {
		return "medkit"
	}
	if w.Cursed() && want("repair") {
		return "repair"
	}
	if w != nil && !w.Cursed() {
		if want("gold") && (!w.Power || boss-max(1, w.Tier) >= botRetune) {
			return "gold"
		}
		if want("upgrade") && w.Power && w.Slots < game.MaxSlots {
			return "upgrade"
		}
	}
	for _, it := range me.Items {
		if key := game.Things[it.Thing].Key; it.Kind == game.KindChest && key != "" && want(key) {
			return key
		}
	}
	if have[botTreat] == 0 && me.Slopcoin >= game.Price(botTreat)+botPurse {
		return botTreat
	}
	return ""
}

// heldWeapon is the weapon a player wears, or nil (botStep has a worn of its own).
func heldWeapon(q querier, user string) (*StoredItem, error) { return worn(q, user, "weapon") }
