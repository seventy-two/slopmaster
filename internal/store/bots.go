package store

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// Bots that play (Evelyn and Rosamund, 15 Dec 2026, the user's design) chat
// like anyone else, but can't use the page, so their gear runs on autopilot:
// RunBots plays each bot's bag through the same actions a player has, so
// every rule still applies. They melt spare weapons, keep the power-ups their
// next gun could use, and put rare ones past that (game.RarePowerUp) on the
// Exchange (19 Dec 2026, the user: only rare ones, or it floods). Choosing a
// gun and spending coin are in bots_gear.go.

// BotAutopilotEvery is how often the bots look at their bags.
const BotAutopilotEvery = 2 * time.Minute

// botMaxActions caps one bot's actions a run, in case two rules ever undo
// each other.
const botMaxActions = 60

// botPowerUps is the order a bot slots power-ups: damage first.
var botPowerUps = []string{"damage5", "damage", "megacritdmg", "megacrit", "supercrit", "critdmg", "crit",
	"megavorpal", "poisonpp", "poisonp", "poison5", "poison", "vorpal",
	"megaecho", "superecho", "echop", "opener", "padding", "secondwind", "thorns", "vampire", "trophy",
	"megalucky", "superlucky", "lucky", "energy"}

// botArtefacts is the order a bot activates artefacts: the strongest damage
// first (a weaker one is refused while it runs), then the rest.
var botArtefacts = []string{"qd", "td", "dd", "deadeye", "analyser", "focus", "echo", "vedge", "venom", "scavenger", "midas", "charm"}

// botListMult is a bot's price on the Exchange: the game's price times this,
// halved each time it came back unsold (never below the game's price).
const botListMult = 5

// RunBots runs the autopilot for every bot that plays. It returns how many
// things the bots did.
func (s *Store) RunBots(now time.Time) (int, error) {
	if _, err := s.db.Exec(`UPDATE users SET joined = 1 WHERE bot = 1 AND joined = 0`); err != nil {
		return 0, err
	}
	// Bots, and (16 Dec 2026, review 3) people who have never opened the
	// page: for them the autopilot only wears their best safe weapon, until
	// their first visit.
	rows, err := s.db.Query(`SELECT id, bot FROM users WHERE bot = 1 OR (joined = 0 AND messages > 0)`)
	if err != nil {
		return 0, err
	}
	type pilot struct {
		id  string
		bot bool
	}
	var bots []pilot
	for rows.Next() {
		var p pilot
		if err := rows.Scan(&p.id, &p.bot); err != nil {
			rows.Close()
			return 0, err
		}
		bots = append(bots, p)
	}
	rows.Close()
	total := 0
	for _, b := range bots {
		id := b.id
		n, err := s.runBot(id, b.bot, now)
		total += n
		if err != nil {
			return total, fmt.Errorf("bot %s: %w", id, err)
		}
	}
	return total, nil
}

// runBot takes one action at a time, rereading the bag after each, until
// there's nothing left worth doing.
func (s *Store) runBot(id string, bot bool, now time.Time) (int, error) {
	if bot {
		if err := s.botGrid(id); err != nil {
			if _, ok := IsRefused(err); !ok {
				return 0, err
			}
		}
	}
	n := 0
	for ; n < botMaxActions; n++ {
		st, err := s.State(id, now)
		if err != nil {
			return n, err
		}
		var did bool
		if bot {
			did, err = s.botStep(id, st, now)
		} else {
			did, err = s.autopilotStep(id, st, now)
		}
		if err != nil {
			if _, ok := IsRefused(err); ok {
				return n, nil // a rule said no: try again next run
			}
			return n, err
		}
		if !did {
			return n, nil
		}
	}
	return n, nil
}

// botStep does the most useful thing in the bot's bag, if there is one.
func (s *Store) botStep(id string, st *State, now time.Time) (bool, error) {
	me := st.Me
	if me == nil {
		return false, nil
	}
	use := func(it ItemView) (bool, error) {
		_, err := s.Use(id, it.ID, now)
		return err == nil, err
	}
	loose := func(kind game.Kind) []ItemView {
		var out []ItemView
		for _, it := range me.Items {
			if it.Kind == kind && !it.Equipped {
				out = append(out, it)
			}
		}
		return out
	}
	var worn, pet *ItemView
	for i, it := range me.Items {
		if it.Equipped && it.Kind == game.KindWeapon {
			worn = &me.Items[i]
		}
		if it.Equipped && it.Kind == game.KindPet {
			pet = &me.Items[i]
		}
	}

	// Knocked out: a Medkit.
	if me.Out {
		for _, it := range loose(game.KindKit) {
			if it.Thing == "medkit" && it.Why == "" {
				return use(it)
			}
		}
	}

	// Kits on the worn weapon: lift a curse, make it a Weapon of Power, add slots.
	for _, kit := range []string{"repair", "gold", "upgrade"} {
		for _, it := range loose(game.KindKit) {
			if it.Thing == kit && it.Why == "" {
				return use(it)
			}
		}
	}

	// Weapons: try on anything unidentified (wearing it is the only way to
	// see it), then wear the best.
	weapons := loose(game.KindWeapon)
	repairKit := false
	for _, it := range loose(game.KindKit) {
		repairKit = repairKit || it.Thing == "repair"
	}
	if worn == nil || !worn.Cursed {
		// Only one that can't be cursed, or with a Repair Kit in hand.
		for _, it := range weapons {
			if it.DPC == 0 && it.Why == "" && (game.CursedChance(it.Rarity) == 0 || repairKit) {
				return use(it)
			}
		}
	}
	wear, slot, keep, err := s.botGear(id, me)
	if err != nil {
		return false, err
	}
	if wear != 0 {
		_, err := s.Use(id, wear, now)
		return err == nil, err
	}
	if pet == nil {
		pets := loose(game.KindPet)
		slices.SortFunc(pets, func(a, b ItemView) int { return int(b.Rarity) - int(a.Rarity) })
		for _, it := range pets {
			if it.Why == "" {
				return use(it)
			}
		}
	}

	// Power-ups into the worn weapon, the most use first.
	pus := loose(game.KindPowerUp)
	for _, it := range pus {
		if it.Thing == slot && it.Why == "" {
			return use(it)
		}
	}

	// Chests it has the key for.
	for _, it := range loose(game.KindChest) {
		if it.Why == "" {
			return use(it)
		}
	}

	// Artefacts, when there's adrenaline: a Shield or Booster when hurt,
	// otherwise the strongest damage, then the rest. Never one already running.
	running := map[string]bool{}
	for _, e := range me.Effects {
		running[string(e.Effect)] = true
	}
	arts := loose(game.KindArtefact)
	try := func(thing string) (bool, error) {
		eff := game.Things[thing].Effect
		if eff == game.EffectDamage && me.BoostLeft > 0 || eff != game.EffectDamage && running[string(eff)] {
			return false, nil
		}
		for _, it := range arts {
			if it.Thing == thing && it.Why == "" {
				return use(it)
			}
		}
		return false, nil
	}
	if !me.Out && me.HP*2 < me.MaxHP {
		for _, thing := range []string{"shield", "booster"} {
			if did, err := try(thing); did || err != nil {
				return did, err
			}
		}
	}
	for _, thing := range botArtefacts {
		if did, err := try(thing); did || err != nil {
			return did, err
		}
	}

	// Spare weapons are melted, or sold if they came out of the pot. All but
	// the one being saved up for.
	for _, it := range weapons {
		if it.ID == keep {
			continue
		}
		if it.DPC == 0 && it.Why != "" && !strings.HasPrefix(it.Why, "Your weapon is cursed") {
			continue // not wearable for some other reason: keep
		}
		if worn != nil && worn.Cursed && it.DPC > 0 {
			continue // something to wear once the curse lifts
		}
		if it.Pot > 0 {
			_, err := s.PotWeapons(id, it.ID, 0)
			return err == nil, err
		}
		if it.Sell > 0 {
			_, err := s.Sell(id, it.ID)
			return err == nil, err
		}
	}
	if pts, _, err := pot(s.db, id, game.KindWeapon); err != nil {
		return false, err
	} else if pts >= botMeltAt {
		_, err := s.PotMelt(id, game.KindWeapon, now)
		return err == nil, err
	}

	// Something from the shop.
	noMedkits, err := lastManUp(s.db)
	if err != nil {
		return false, err
	}
	boss, err := tierOf(s.db, id)
	if err != nil {
		return false, err
	}
	var gun *game.Weapon
	if w, err := heldWeapon(s.db, id); err != nil {
		return false, err
	} else if w != nil {
		gun = w.Weapon
	}
	if thing := botBuys(me, gun, boss, noMedkits); thing != "" {
		_, err := s.Buy(id, thing, now)
		return err == nil, err
	}

	// Power-ups the worn Weapon of Power has no room for (slots full, or at
	// that power-up's cap). Without a Weapon of Power they're kept: a Gold
	// Upgrade Kit may turn up. Ones a next gun could use are kept, as many as
	// it could take. Of the others, rare ones go on the Exchange (when there's a
	// free listing) and the rest are sold.
	open, err := s.openListings(id)
	if err != nil {
		return false, err
	}
	kept := map[string]int{}
	for _, it := range pus {
		if kept[it.Thing] < game.Things[it.Thing].Cap && slices.Contains(botKeeps, it.Thing) {
			kept[it.Thing]++
			continue
		}
		if !strings.Contains(it.Why, "slots are all full") && !strings.Contains(it.Why, "as many") {
			continue
		}
		if game.RarePowerUp(it.Thing) && it.Listable {
			if open >= game.MaxListings {
				continue // wait for a free listing
			}
			price := max(it.Sell, 1, it.Sell*botListMult>>min(it.Relists, 30))
			_, err := s.List(id, it.ID, price, 24, now)
			return err == nil, err
		}
		if it.Sell > 0 {
			_, err := s.Sell(id, it.ID)
			return err == nil, err
		}
	}
	return false, nil
}

// autopilotStep is the autopilot for someone who has never opened the page:
// wear their best weapon that can't be cursed (identified and not cursed,
// or Mythic and better), and nothing else.
func (s *Store) autopilotStep(id string, st *State, now time.Time) (bool, error) {
	me := st.Me
	if me == nil {
		return false, nil
	}
	var worn *ItemView
	var weapons []ItemView
	for i, it := range me.Items {
		if it.Kind != game.KindWeapon {
			continue
		}
		if it.Equipped {
			worn = &me.Items[i]
		} else {
			weapons = append(weapons, it)
		}
	}
	if worn != nil && worn.Cursed {
		return false, nil
	}
	for _, it := range weapons {
		if it.DPC == 0 && it.Why == "" && game.CursedChance(it.Rarity) == 0 {
			_, err := s.Use(id, it.ID, now) // identifies it; can't be cursed
			return err == nil, err
		}
	}
	best := worn
	for i, it := range weapons {
		if it.Why == "" && it.DPC > 0 && !it.Cursed && (best == nil || it.AllIn > best.AllIn) {
			best = &weapons[i]
		}
	}
	if best != nil && best != worn {
		_, err := s.Use(id, best.ID, now)
		return err == nil, err
	}
	return false, nil
}

// openListings is how many auctions a player has running.
func (s *Store) openListings(user string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM listings WHERE seller = ? AND status = 'open'`, user).Scan(&n)
	return n, err
}
