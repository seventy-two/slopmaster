package store

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// ChannelName is the game's Discord channel as the page shows it (main sets it).
var ChannelName = "#bot-garbage"

// State is everything the page shows.
type State struct {
	Channel string       `json:"channel"`
	Raid    BossView     `json:"raid"`
	RaidTop []RaidHitter `json:"raid_top"`
	Players []PlayerView `json:"players"`
	Me      *MeView      `json:"me"`
	Hits    []HitView    `json:"hits"`
	Kills   []KillView   `json:"kills"`
	Threat  RaidThreat   `json:"threat"`
	Events  []EventView  `json:"events"`
	Shop    []ShopView   `json:"shop"`
	// Pots is the player's two Melting Pots, power-ups first (none logged out).
	Pots []PotView `json:"pots"`
	// Exchange is the Slop Exchange's running auctions.
	Exchange []ListingView `json:"exchange"`
	// ExchangeNews is the newest sales and unsold auctions, for the Exchange
	// panel (not the listings: those are for Discord, and the panel shows them).
	ExchangeNews []EventView `json:"exchange_news"`
}

// State reads the game for the page; user is the logged-in player or "".
func (s *Store) State(user string, now time.Time) (*State, error) {
	st := &State{Channel: ChannelName, RaidTop: []RaidHitter{}, Hits: []HitView{}, Kills: []KillView{}}
	idx, dmg, raid, err := raidAt(s.db, now)
	if err != nil {
		return nil, err
	}
	st.Raid = bossView(idx, raid, dmg)
	st.Threat = RaidThreat{Rage: raid.CanRage(), WallPerRaid: game.WallPerRaid}
	if st.Threat.Wall, err = wallAt(s.db, idx); err != nil {
		return nil, err
	}
	if step := game.Step(raid.HP, dmg) + 1; step < 100/game.AttackEvery {
		st.Threat.NextPct = game.StepPct(step)
		share := game.MutatedSweep(game.SweepShare(step, raid.Variant, sweepKills(idx)), raid.Mutator)
		st.Threat.Share = int(math.Round(100 * share))
		if st.Threat.Level, err = raidLevel(s.db, idx); err != nil {
			return nil, err
		}
		if l := st.Threat.Level; l > 0 {
			st.Threat.HP = int(math.Round(game.AttackHP(share, l, l)))
		}
		if user != "" {
			switch v, err := loadVitals(s.db, user, now); {
			case err == nil:
				st.Threat.Yours = int(math.Ceil(game.AttackHP(share, st.Threat.Level, v.level) * (1 - v.grid.Guard/100)))
			case !errors.Is(err, sql.ErrNoRows): // no row: not a player yet
				return nil, err
			}
		}
	}
	var started int64
	if err := s.db.QueryRow(`SELECT started FROM raids WHERE idx = ?`, idx).Scan(&started); err != nil {
		return nil, err
	}
	age, err := raidAge(s.db, idx, now)
	if err != nil {
		return nil, err
	}
	st.Threat.At = now.Unix()
	st.Threat.TireFrom, st.Threat.TireTo = now.Unix()+raid.TireFromSecs()-age, now.Unix()+game.TireTo-age
	if chatTime {
		_, last, err := chatClock(s.db, now)
		if err != nil {
			return nil, err
		}
		st.Threat.ClockStops = last + game.ChatGapSecs
	}
	if started > now.Unix() {
		st.Threat.Arrives = started
	}
	ralliers, err := rallying(s.db, idx, user, now)
	if err != nil {
		return nil, err
	}
	st.Threat.Rally = []string{}
	for _, r := range ralliers {
		st.Threat.Rally = append(st.Threat.Rally, r.name)
	}
	if user != "" {
		g, err := gridOf(s.db, user)
		if err != nil {
			return nil, err
		}
		st.Threat.RallyBonus = g.Rally(len(st.Threat.Rally))
	}
	if st.Events, err = s.events(`WHERE kind != 'exchange' ORDER BY id DESC LIMIT 30`); err != nil {
		return nil, err
	}
	for i := range st.Events {
		st.Events[i].Mine = user != "" && strings.Contains(st.Events[i].who, ","+user+",")
	}
	if st.Exchange, err = s.exchange(user, now); err != nil {
		return nil, err
	}
	if st.ExchangeNews, err = s.events(`WHERE kind = 'exchange' AND post = 0 ORDER BY id DESC LIMIT 4`); err != nil {
		return nil, err
	}
	if user != "" {
		if st.Pots, err = potViews(s.db, user); err != nil {
			return nil, err
		}
	}
	for _, sh := range game.Shop {
		t := game.Things[sh.Thing]
		st.Shop = append(st.Shop, ShopView{Thing: sh.Thing, Name: t.Name, Desc: t.Desc, Price: sh.Price, Kind: t.Kind})
	}
	if thing, price := game.DailyDeal(dealDay(now)); thing != "" {
		t := game.Things[thing]
		st.Shop = append(st.Shop, ShopView{Thing: thing, Name: t.Name, Desc: t.Desc, Price: price, Kind: t.Kind, Deal: true})
	}

	if st.RaidTop, err = s.raidTop(idx); err != nil {
		return nil, err
	}
	if st.Players, err = s.players(now); err != nil {
		return nil, err
	}

	rows, err := s.db.Query(`SELECT id, user, name, kind, raid, ladder, crit, vorpal, found, special, at FROM hits ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h HitView
		var special string
		if err := rows.Scan(&h.ID, &h.User, &h.Name, &h.Kind, &h.Raid, &h.Ladder, &h.Crit, &h.Vorpal, &h.Found, &special, &h.At); err != nil {
			rows.Close()
			return nil, err
		}
		if special != "" {
			h.Special = strings.Split(special, ",")
		}
		st.Hits = append(st.Hits, h)
	}
	rows.Close()

	if st.Kills, err = s.kills(`ORDER BY k.id DESC LIMIT 60`); err != nil {
		return nil, err
	}
	if user != "" {
		if st.Me, err = s.me(user, now); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// players is everyone who has chatted, most damage first, with their gear.
func (s *Store) players(now time.Time) ([]PlayerView, error) {
	wall, err := wallOf(s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id, name, raid_dealt, xp, ladder, ladder_variant, boost, boost_until, joined, hp, hp_at, out, vorpal_dry, mega_dry, bot,
		COALESCE((SELECT until FROM effects WHERE user = users.id AND kind = ?), 0) FROM users
		WHERE messages > 0 ORDER BY raid_dealt DESC, name`, game.EffectRegen)
	if err != nil {
		return nil, err
	}
	out := []PlayerView{}
	dry := map[string][2]int64{}
	type stored struct {
		xp, hpAt, boostTo int64
		hp                float64
		out               bool
	}
	was := map[string]stored{}
	for rows.Next() {
		var p PlayerView
		var ladder, boost int
		var until int64
		var v game.Variant
		var hp float64
		var hpAt, vd, md, boostTo, xp int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Dealt, &xp, &ladder, &v, &boost, &until, &p.Joined, &hp, &hpAt, &p.Out, &vd, &md, &p.Bot, &boostTo); err != nil {
			rows.Close()
			return nil, err
		}
		dry[p.ID] = [2]int64{vd, md}
		was[p.ID] = stored{xp, hpAt, boostTo, hp, p.Out}
		p.Boss = game.Ladder(ladder, wall).With(v).Name
		p.BossNum = ladder + 1
		if now.Unix() < until && boost > 1 {
			p.Boosted = boost
			if id := boostThings[boost]; id != "" {
				p.Artefacts = append(p.Artefacts, ArtefactView{id, game.Things[id].Name, until})
			}
		}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	arts, err := s.runningArtefacts(now)
	if err != nil {
		return nil, err
	}
	for i := range out {
		g, err := gridOf(s.db, out[i].ID)
		if err != nil {
			return nil, err
		}
		w := was[out[i].ID]
		vit := vitalsOf(w.xp, w.hp, w.hpAt, w.out, w.boostTo, g, now)
		out[i].Level, out[i].HP, out[i].MaxHP, out[i].Out = vit.level, int(vit.hp), vit.max, vit.out
		out[i].Artefacts = append(out[i].Artefacts, arts[out[i].ID]...)
		for _, slot := range []string{"weapon", "pet"} {
			it, err := worn(s.db, out[i].ID, slot)
			if err != nil {
				return nil, err
			}
			if it == nil {
				continue
			}
			v := itemView(*it, out[i].Level, g)
			v.Source = ""
			if slot == "weapon" {
				d := dry[out[i].ID]
				v.withVorpalDry(it.Weapon, g, d[0], d[1])
				out[i].Weapon = &v
			} else {
				out[i].Pet = &v
			}
		}
	}
	return out, nil
}

// runningArtefacts is every player's running artefacts by player ID, by
// name, other than damage ones (those are users.boost).
func (s *Store) runningArtefacts(now time.Time) (map[string][]ArtefactView, error) {
	rows, err := s.db.Query(`SELECT user, kind, until FROM effects WHERE until > ?`, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]ArtefactView{}
	for rows.Next() {
		var user string
		var e game.Effect
		var until int64
		if err := rows.Scan(&user, &e, &until); err != nil {
			return nil, err
		}
		if id := effectThings[e]; id != "" {
			out[user] = append(out[user], ArtefactView{id, game.Things[id].Name, until})
		}
	}
	for _, a := range out {
		slices.SortFunc(a, func(x, y ArtefactView) int { return cmp.Compare(x.Name, y.Name) })
	}
	return out, rows.Err()
}

func (s *Store) me(user string, now time.Time) (*MeView, error) {
	m := &MeView{ID: user, Items: []ItemView{}, Effects: []EffectView{}}
	var ladder int
	var ladderDmg, until, vorpalDry, megaDry int64
	var v game.Variant
	var traits string
	var dealDayBought string
	var swUsed bool
	err := s.db.QueryRow(`SELECT name, ladder, ladder_variant, ladder_traits, ladder_dmg, raid_dealt, xp, messages, crits, adrenaline, slopcoin, boost, boost_until, vorpal_dry, mega_dry, deal_day, second_wind FROM users WHERE id = ?`, user).
		Scan(&m.Name, &ladder, &v, &traits, &ladderDmg, &m.Dealt, &m.XP, &m.Messages, &m.Crits, &m.Adrenaline, &m.Slopcoin, &m.Boost, &until, &vorpalDry, &megaDry, &dealDayBought, &swUsed)
	m.DealBought = dealDayBought == dealDay(now)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	wall, err := wallOf(s.db)
	if err != nil {
		return nil, err
	}
	lb := game.Ladder(ladder, wall).With(v)
	lb.Traits = game.ParseTraits(traits)
	m.Boss = bossView(ladder, lb, ladderDmg)
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM raid_dmg r JOIN raids ON raids.idx = r.raid WHERE r.user = ? AND r.dmg > 0 AND raids.ended IS NOT NULL`, user).Scan(&m.RaidKills); err != nil {
		return nil, err
	}
	m.LadderHP, m.Ladder10HP = game.Ladder(ladder, wall).HP, game.Ladder(ladder+10, wall).HP
	if m.Heat, err = heatOf(s.db, user, now); err != nil {
		return nil, err
	}
	vit, err := loadVitals(s.db, user, now)
	if err != nil {
		return nil, err
	}
	m.Level, m.HP, m.MaxHP, m.Out, m.BackIn = vit.level, int(vit.hp), vit.max, vit.out, vit.backIn
	m.LevelXP, m.NextXP = game.LevelXP(vit.level), game.LevelXP(vit.level+1)
	if !vit.out && vit.hp < float64(vit.max) {
		m.FullIn = int64(math.Ceil((float64(vit.max) - vit.hp) / vit.perSec))
	}
	if left := until - now.Unix(); left > 0 && m.Boost > 1 {
		m.BoostLeft = left
	} else {
		m.Boost = 1
	}

	its, err := items(s.db, user, ``)
	if err != nil {
		return nil, err
	}
	var weapon *game.Weapon
	keys := map[string]int{}
	for _, it := range its {
		if it.Equipped && it.Kind == game.KindWeapon {
			weapon = it.Weapon
		}
		if it.Kind == game.KindKey {
			keys[it.Thing]++
		}
		if it.Thing == "medkit" {
			m.Medkits++
		}
	}
	if weapon != nil && game.LoadoutOf(weapon).SecondWind {
		m.SecondWind = "ready"
		if swUsed {
			m.SecondWind = "spent"
		}
	}
	board, err := loadGridRow(s.db, user)
	if err != nil {
		return nil, err
	}
	m.Grid = GridNudge{Steps: board.steps(vit.level), Keys: board.keys}
	if board.start >= 0 {
		m.Grid.Class = game.GridStarts[board.start].ID
	}
	m.MaxAdrenaline = game.AdrenalineCap(game.LoadoutOf(weapon).WithGrid(vit.grid))
	// Adrenaline is what's free: the bar less what running artefacts hold.
	if m.Adrenaline, err = freeAdrenaline(s.db, user, m.MaxAdrenaline, now); err != nil {
		return nil, err
	}
	fx, err := effects(s.db, user, now)
	if err != nil {
		return nil, err
	}
	for e, until := range fx {
		m.Effects = append(m.Effects, EffectView{e, effectNames[e], until - now.Unix()})
	}
	slices.SortFunc(m.Effects, func(a, b EffectView) int { return cmp.Compare(a.Name, b.Name) })
	if m.Jobs, err = jobViews(s.db, user, now); err != nil {
		return nil, err
	}
	noMedkits, err := lastManUp(s.db)
	if err != nil {
		return nil, err
	}
	for _, it := range its {
		v := itemView(it, vit.level, vit.grid)
		if it.Equipped && it.Kind == game.KindWeapon {
			v.withVorpalDry(it.Weapon, vit.grid, vorpalDry, megaDry)
			v.withRetune(it.Weapon, ladder+1)
		}
		v.Action, v.Why = action(it, weapon, keys, m.Adrenaline, vit, noMedkits, ladder+1)
		if !it.Equipped {
			v.Sell = sellValue(it, vit.grid)
			v.Listable = Listable(it) == ""
			v.Pot = game.PotPointsOf(it.Item)
			v.FromPot = it.NoPot
		}
		m.Items = append(m.Items, v)
	}
	if m.BossSources, err = s.bossSources(user, now); err != nil {
		return nil, err
	}
	if m.Finds, err = s.finds(user, now); err != nil {
		return nil, err
	}
	return m, nil
}

// action is what tapping an item does, and why it can't now ("" if it can).
func action(it StoredItem, weapon *game.Weapon, keys map[string]int, adrenaline float64, vit vitals, noMedkits bool, boss int) (string, string) {
	switch it.Kind {
	case game.KindWeapon, game.KindPet:
		if it.Equipped {
			if it.Weapon.Cursed() {
				return "Unequip", "Cursed: use a Repair Kit"
			}
			return "Unequip", ""
		}
		if it.Kind == game.KindWeapon && weapon.Cursed() {
			return "Wear", "Your weapon is cursed"
		}
		return "Wear", ""
	case game.KindPowerUp:
		if ok, why := game.CanSlotWith(weapon, it.Thing, vit.grid.ExtraSlots()); !ok {
			return "Slot in", why
		}
		return "Slot in", ""
	case game.KindKit:
		switch {
		case it.Thing == "medkit":
			if noMedkits {
				return "Use", "Last Man Standing: no Medkits"
			}
			if !vit.out && vit.hp >= float64(vit.max) {
				return "Use", "You're at full health"
			}
		case weapon == nil:
			return "Use", "Wear a weapon first"
		case it.Thing == "repair" && !weapon.Cursed():
			return "Use", "Your weapon isn't cursed"
		case it.Thing == "upgrade" && !weapon.Power:
			return "Use", "Needs a Weapon of Power"
		case it.Thing == "upgrade" && weapon.Slots >= game.MaxSlots:
			return "Use", fmt.Sprintf("Your weapon has the most slots (%d)", game.MaxSlots)
		case it.Thing == "gold" && weapon.Power && game.Retune(weapon.Tier, boss) == max(1, weapon.Tier):
			return "Use", "Your weapon's tier is already as high as your boss"
		case it.Thing == "gold" && weapon.Cursed():
			return "Use", "Needs a weapon +0 or better"
		case it.Thing == "extractor" && (!weapon.Power || len(weapon.PowerUps) == 0):
			return "Use", "Needs a Weapon of Power with a power-up in it"
		}
		return "Use", ""
	case game.KindKey:
		return "", "Open the chest it fits"
	case game.KindChest:
		key := game.Things[it.Thing].Key
		if key != "" && keys[key] == 0 {
			return "Open", "Needs " + game.A(game.Things[key].Name)
		}
		return "Open", ""
	case game.KindArtefact:
		cost := vit.grid.ArtefactCost(game.Things[it.Thing].Cost)
		// Over the cap or not yet saved up: the same short reason (the user).
		if adrenaline < float64(cost) || float64(cost) > game.AdrenalineCap(game.LoadoutOf(weapon).WithGrid(vit.grid)) {
			return "Activate", "Not enough adrenaline"
		}
		return "Activate", ""
	}
	return "", ""
}
