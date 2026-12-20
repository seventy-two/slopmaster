package main

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// BossView is a boss and how hurt it is.
type BossView struct {
	Idx        int          `json:"idx"`
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	HP         int64        `json:"hp"`
	Dmg        int64        `json:"dmg"`
	WeakText   string       `json:"weak_text"`
	ResistText string       `json:"resist_text"`
	Blurb      string       `json:"blurb,omitempty"`   // flavour, on the card
	History    string       `json:"history,omitempty"` // on hover
	Variant    game.Variant `json:"variant,omitempty"`
	Sprite     string       `json:"sprite,omitempty"` // "" for the placeholder
	// Mutator is a raid boss's mutator (M3): its name and what it does.
	Mutator     game.Mutator `json:"mutator,omitempty"`
	MutatorName string       `json:"mutator_name,omitempty"`
	MutatorDesc string       `json:"mutator_desc,omitempty"`
	// Weak and Resist are the traits behind WeakText and ResistText, one
	// chip each on the card (U11).
	Weak   []game.Trait `json:"weak,omitempty"`
	Resist []game.Trait `json:"resist,omitempty"`
	// Title, Colour and Lines are from the roster (Season 3): her title over
	// the name, her portrait's colour, and what she says when she hits back.
	Title  string   `json:"title,omitempty"`
	Colour string   `json:"colour,omitempty"`
	Lines  []string `json:"lines,omitempty"`
}

// BossSprite says where a boss's picture is ("" for none); main sets it
// from the roster's sprite folder.
var BossSprite = func(id string, v game.Variant) string { return "" }

// PetSprite says where a pet's picture is ("" for none); pets' pictures sit
// with the bosses' (<pet id>.png).
var PetSprite = func(id string) string { return "" }

func bossView(idx int, b game.Boss, dmg int64) BossView {
	v := BossView{Idx: idx, ID: b.ID, Name: b.Name, HP: b.HP, Dmg: dmg, WeakText: b.Traits.WeakText(), ResistText: b.Traits.ResistText(),
		Blurb: b.Blurb, History: b.History, Variant: b.Variant, Sprite: BossSprite(b.ID, b.Variant),
		Weak: b.Traits.Weak, Resist: b.Traits.Resist, Title: b.Look.Title, Colour: b.Look.Colour, Lines: b.Look.Lines}
	if mi, ok := game.MutatorOf(b.Mutator); ok {
		v.Mutator, v.MutatorName, v.MutatorDesc = mi.ID, mi.Name, mi.Desc
	}
	return v
}

// PowerUpView is a power-up slotted into a weapon.
type PowerUpView struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Desc  string `json:"desc"` // what it does, shown on hover
}

// ItemView is an item as the page shows it, with what tapping it does.
type ItemView struct {
	ID         int64         `json:"id"`
	Kind       game.Kind     `json:"kind"`
	Thing      string        `json:"thing,omitempty"`
	Rarity     game.Rarity   `json:"rarity"`
	RarityName string        `json:"rarity_name,omitempty"`
	Name       string        `json:"name"`
	Gun        string        `json:"gun,omitempty"`    // weapons: the gun type, for its sprite
	Sprite     string        `json:"sprite,omitempty"` // pets: their picture, if there is one
	Color      string        `json:"color,omitempty"`  // power-ups: their own colour
	Lines      []string      `json:"lines"`
	Equipped   bool          `json:"equipped"`
	Source     string        `json:"source,omitempty"`
	Cursed     bool          `json:"cursed,omitempty"`
	PowerUps   []PowerUpView `json:"powerups,omitempty"`
	// Action is the button: Wear, Unequip, Slot in, Use, Open, Activate.
	Action string `json:"action,omitempty"`
	// Why says why the action can't be done now ("" if it can).
	Why string `json:"why,omitempty"`
	// Sell is what it sells for in slopcoin (0: it can't be sold now).
	Sell int64 `json:"sell,omitempty"`
	// Listable: Sell offers the Slop Exchange as well (a power-up).
	Listable bool `json:"listable,omitempty"`
	// DPC is an identified weapon's damage per character (game.Weapon.DPC).
	DPC float64 `json:"dpc,omitempty"`
	// AllIn is its average per character with its own crits, echoes and
	// poison counted (game.Weapon.AllIn), for comparing weapons.
	AllIn float64 `json:"all_in,omitempty"`
	// Relists is how often it came back from the Exchange unsold.
	Relists int `json:"relists,omitempty"`
	// VorpalDry is, on a worn weapon with Vorpal, the wearer's messages
	// since their last Vorpal; VorpalChance its odds a message.
	VorpalDry    *int64  `json:"vorpal_dry,omitempty"`
	VorpalChance float64 `json:"vorpal_chance,omitempty"`
	// Tier is a weapon's tier: the ladder boss it dropped from (shown again
	// from 16 Dec 2026, the user; 0 counts as 1).
	Tier int `json:"tier,omitempty"`
}

// withVorpalDry adds the wearer's Vorpal dry streak to a worn weapon that has Vorpal.
func (v *ItemView) withVorpalDry(w *game.Weapon, dry int64) {
	if w == nil || !w.Identified {
		return
	}
	if n := game.LoadoutOf(w).Vorpal; n > 0 {
		v.VorpalDry, v.VorpalChance = &dry, game.VorpalChance*float64(n)
	}
}

// itemView is an item for the page; a weapon's DPC is for a player of the
// given level (its wearer, or whoever is looking).
func itemView(it StoredItem, level int) ItemView {
	v := ItemView{ID: it.ID, Kind: it.Kind, Thing: it.Thing, Rarity: it.Rarity, Name: it.Name(),
		Lines: it.Lines(), Equipped: it.Equipped, Source: it.Source}
	if v.Lines == nil {
		v.Lines = []string{}
	}
	if w := it.Weapon; it.Kind == game.KindWeapon && w != nil && w.Identified {
		v.DPC = w.DPC(level)
		v.AllIn = w.AllIn(level)
	}
	if w := it.Weapon; it.Kind == game.KindWeapon && w != nil {
		v.Tier = max(1, w.Tier)
	}
	v.Relists = it.Relists
	if it.Kind == game.KindWeapon || it.Kind == game.KindPet {
		v.RarityName = it.Rarity.String()
	}
	if t, ok := game.Things[it.Thing]; ok {
		v.Color = t.Color
	}
	if it.Kind == game.KindPet {
		v.Sprite = PetSprite(it.Thing)
	}
	if it.Weapon != nil {
		v.Gun = it.Weapon.Gun
	}
	if w := it.Weapon; w != nil && w.Identified {
		v.Cursed = w.Cursed()
		for _, p := range w.PowerUps {
			t := game.Things[p]
			v.PowerUps = append(v.PowerUps, PowerUpView{t.Name, t.Color, t.Desc})
		}
	}
	return v
}

// EffectView is an artefact effect running: its artefact's name and the
// seconds left.
type EffectView struct {
	Effect game.Effect `json:"effect"`
	Name   string      `json:"name"`
	Left   int64       `json:"left"`
}

// effectNames names each effect by its artefact.
var effectNames = func() map[game.Effect]string {
	m := map[game.Effect]string{}
	for _, t := range game.Things {
		if t.Kind == game.KindArtefact && t.Effect != game.EffectDamage {
			m[t.Effect] = t.Name
		}
	}
	return m
}()

// PlayerView is one player in the side bar: what they wield and their damage.
type PlayerView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Dealt   int64     `json:"dealt"`    // all their damage to raid bosses
	Boss    string    `json:"boss"`     // their ladder boss now
	BossNum int       `json:"boss_num"` // its number on the ladder (1 = the first)
	Joined  bool      `json:"joined"`   // has opened their page (the side bar shows their boss only then); bots count as joined
	Weapon  *ItemView `json:"weapon"`
	Pet     *ItemView `json:"pet"`
	Boosted int       `json:"boosted,omitempty"` // an artefact's multiplier, while it runs
	Level   int       `json:"level"`
	HP      int       `json:"hp"`
	MaxHP   int       `json:"max_hp"`
	Out     bool      `json:"out,omitempty"` // knocked out of the raid
	Bot     bool      `json:"bot,omitempty"` // a bot playing on autopilot
}

// MeView is the logged-in player.
type MeView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Boss       BossView `json:"boss"`
	Dealt      int64    `json:"dealt"`
	Messages   int64    `json:"messages"`
	Crits      int64    `json:"crits"`
	Adrenaline float64  `json:"adrenaline"`
	// Adrenaline is how much of the bar is free; MaxAdrenaline is the bar
	// (more with Energy).
	MaxAdrenaline float64 `json:"max_adrenaline"`
	// Effects are their artefacts running other than a damage boost.
	Effects   []EffectView `json:"effects"`
	Slopcoin  int64        `json:"slopcoin"`
	Boost     int          `json:"boost"`      // 1 when no artefact is running
	BoostLeft int64        `json:"boost_left"` // seconds
	Items     []ItemView   `json:"items"`
	Level     int          `json:"level"`
	XP        int64        `json:"xp"`       // all damage to raid bosses
	LevelXP   int64        `json:"level_xp"` // XP this level started at
	NextXP    int64        `json:"next_xp"`  // XP the next level starts at
	HP        int          `json:"hp"`
	MaxHP     int          `json:"max_hp"`
	Out       bool         `json:"out,omitempty"` // knocked out of the raid
	FullIn    int64        `json:"full_in"`       // seconds until full HP (0: full, or out)
	BackIn    int64        `json:"back_in"`       // knocked out: seconds until it wears off
	// Finds are the player's lucky finds in the last findsShown, newest first.
	Finds []FindView `json:"finds"`
	// DealBought: they've had today's daily deal.
	DealBought bool `json:"deal_bought,omitempty"`
	// Medkits is how many they hold (a knocked-out friend can have one).
	Medkits int `json:"medkits"`
	// LadderHP and Ladder10HP are their ladder boss's HP (before any
	// variant) and that of the boss ten further on, for the Help page.
	LadderHP   int64 `json:"ladder_hp"`
	Ladder10HP int64 `json:"ladder10_hp"`
	// SecondWind: "ready" or "spent" when their weapon has one.
	SecondWind string `json:"second_wind,omitempty"`
	// Jobs are today's daily jobs with your progress (M6).
	Jobs []JobView `json:"jobs"`
	// RaidKills is how many raid bosses this player hit that died this
	// season: the page's "next step" tips (U20) stop after ten.
	RaidKills int `json:"raid_kills"`
	// Heat is their Overheat on the raid boss up now (R4).
	Heat HeatView `json:"heat"`
}

// HeatView is a player's Overheat on the raid boss (R4): the raid damage
// they've done in the window open now, the most it lets through, and when
// the window closes (unix seconds; 0 with no window open).
type HeatView struct {
	Dealt int64 `json:"dealt"`
	Cap   int64 `json:"cap"`
	Cools int64 `json:"cools,omitempty"`
}

// heatOf is a player's Overheat on the raid boss up now.
func heatOf(q querier, user string, now time.Time) (HeatView, error) {
	idx, _, full, err := currentRaid(q)
	if err != nil {
		return HeatView{}, err
	}
	hv := HeatView{Cap: game.OverheatCap(full.HP)}
	if !overheatOn {
		return hv, nil
	}
	var heat, heatAt int64
	err = q.QueryRow(`SELECT heat, heat_at FROM raid_dmg WHERE raid = ? AND user = ?`, idx, user).Scan(&heat, &heatAt)
	if errors.Is(err, sql.ErrNoRows) {
		return hv, nil
	} else if err != nil {
		return hv, err
	}
	if now.Unix()-heatAt < game.OverheatSecs {
		hv.Dealt, hv.Cools = heat, heatAt+game.OverheatSecs
	}
	return hv, nil
}

// ForgeView is a Forge recipe for its chooser (U13): what goes in, the chest
// whose odds it rolls on, and the chance of a rare power-up (one of the
// weight-4-or-less ones, game.RarePowerUp) next to a normal drop's.
type ForgeView struct {
	game.ForgeRecipe
	Rare     float64 `json:"rare"`
	RareBase float64 `json:"rare_base"`
}

// rareShare is the chance of a rare power-up (or with powerUps false, a
// rare artefact) on its table flattened by exp.
func rareShare(powerUps bool, exp float64) float64 {
	rare := game.RarePowerUp
	if !powerUps {
		rare = game.RareArtefact
	}
	p := 0.0
	for _, o := range game.FlatOdds(powerUps, exp) {
		if rare(o.ID) {
			p += o.P
		}
	}
	return p
}

// forgeViews is the power-up Forge's recipes, or with powerUps false the
// Artefact Forge's (R10).
func forgeViews(powerUps bool) []ForgeView {
	recipes := game.ForgeRecipes
	if !powerUps {
		recipes = game.ArtefactForgeRecipes
	}
	var out []ForgeView
	for _, f := range recipes {
		out = append(out, ForgeView{ForgeRecipe: f, Rare: rareShare(powerUps, f.Exp), RareBase: rareShare(powerUps, 1)})
	}
	return out
}

// ShopView is something the shop sells.
type ShopView struct {
	Thing string    `json:"thing"`
	Name  string    `json:"name"`
	Desc  string    `json:"desc"`
	Price int64     `json:"price"`
	Kind  game.Kind `json:"kind,omitempty"`
	// Deal: today's daily deal, one each a day (16 Dec 2026, review 3).
	Deal bool `json:"deal,omitempty"`
}

// RaidThreat is how the raid boss hits back: its next attack and how hard.
type RaidThreat struct {
	NextPct int  `json:"next_pct"` // attacks when its HP drops to this % (0: no more)
	Share   int  `json:"share"`    // percent of each player's max HP it takes
	Rage    bool `json:"rage"`     // a variant: it can fly into a rage
	// TireFrom and TireTo are when the boss starts tiring and when it has
	// no HP left (unix seconds; Season 2, S4), if chat carries on. Its clock
	// runs on chat time (R1): ClockStops is when it stops if nobody else
	// chats (0: it runs on the wall clock), and At is the server's time
	// they were worked out at.
	TireFrom   int64 `json:"tire_from"`
	TireTo     int64 `json:"tire_to"`
	ClockStops int64 `json:"clock_stops,omitempty"`
	At         int64 `json:"at"`
	// Rally is who raises the viewer's raid damage (everyone rallying, logged
	// out) and the bonus (0.3 = +30%).
	Rally      []string `json:"rally"`
	RallyBonus float64  `json:"rally_bonus"`
	// Arrives is when a new raid boss arrives (unix seconds; 0 when it's
	// here): a minute after the last died, the Season 2 review (T6).
	Arrives int64 `json:"arrives,omitempty"`
	// Wall is the last easy ladder boss (from 1; Season 2, S10), and
	// WallPerRaid how far each raid kill moves it.
	Wall        int `json:"wall"`
	WallPerRaid int `json:"wall_per_raid"`
}

// HitView is one message's damage (or a poison tick), for the feed and
// the hit effects.
type HitView struct {
	ID     int64  `json:"id"`
	User   string `json:"user"`
	Name   string `json:"name"`
	Kind   string `json:"kind"` // hit, poison or voice
	Raid   int64  `json:"raid"`
	Ladder int64  `json:"ladder"`
	Crit   bool   `json:"crit"`
	Vorpal bool   `json:"vorpal"`
	Found  string `json:"found,omitempty"`
	// Special is the unique effects that fired: double, thunder, execute.
	Special []string `json:"special,omitempty"`
	At      int64    `json:"at"`
}

// KillView is a boss kill and what it dropped.
type KillView struct {
	ID      int64     `json:"id"`
	Kind    string    `json:"kind"`
	BossIdx int       `json:"boss_idx"`
	Boss    string    `json:"boss"`
	User    string    `json:"user,omitempty"`
	Top     []TopHit  `json:"top"`
	Drops   []Drop    `json:"drops"`
	Next    *BossView `json:"next,omitempty"` // raid kills: the boss that came next
	// Finisher landed a raid kill's killing blow (an extra drop); "" for a
	// bot or someone on autopilot.
	Finisher string `json:"finisher,omitempty"`
	// Awards are a raid kill's named awards (M2), an extra drop each.
	Awards []Award `json:"awards,omitempty"`
	// Outcome is how a raid boss ended (R2): "killed", "wounded" (it got
	// away with 30-60% done) or "escaped" (under 30%); "" for ladder kills
	// and raid kills from before Season 3. Done is the share players did.
	Outcome game.RaidOutcome `json:"outcome,omitempty"`
	Done    float64          `json:"done,omitempty"`
	At      int64            `json:"at"`
}

// ChannelName is the game's Discord channel as the page shows it (main sets it).
var ChannelName = "#bot-garbage"

// State is everything the page shows.
type State struct {
	Channel string       `json:"channel"`
	Raid    BossView     `json:"raid"`
	RaidTop []TopHit     `json:"raid_top"`
	Players []PlayerView `json:"players"`
	Me      *MeView      `json:"me"`
	Hits    []HitView    `json:"hits"`
	Kills   []KillView   `json:"kills"`
	Threat  RaidThreat   `json:"threat"`
	Events  []EventView  `json:"events"`
	Shop    []ShopView   `json:"shop"`
	// Forge is what the Forge takes (M5), cheapest first, and ForgeArt the
	// Artefact Forge (R10).
	Forge    []ForgeView `json:"forge"`
	ForgeArt []ForgeView `json:"forge_art"`
	// Exchange is the Slop Exchange's running auctions.
	Exchange []ListingView `json:"exchange"`
	// ExchangeNews is the newest sales and unsold auctions, for the Exchange
	// panel (not the listings: those are for Discord, and the panel shows them).
	ExchangeNews []EventView `json:"exchange_news"`
}

// State reads the game for the page; user is the logged-in player or "".
func (s *Store) State(user string, now time.Time) (*State, error) {
	st := &State{Channel: ChannelName, RaidTop: []TopHit{}, Hits: []HitView{}, Kills: []KillView{}}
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
		st.Threat.Share = int(math.Round(100 * game.MutatedSweep(game.SweepShare(step, raid.Variant, sweepKills(idx)), raid.Mutator)))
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
		st.Threat.RallyBonus = game.Rally(len(st.Threat.Rally))
	}
	if st.Events, err = s.events(`WHERE kind != 'exchange' ORDER BY id DESC LIMIT 12`); err != nil {
		return nil, err
	}
	if st.Exchange, err = s.exchange(user, now); err != nil {
		return nil, err
	}
	if st.ExchangeNews, err = s.events(`WHERE kind = 'exchange' AND post = 0 ORDER BY id DESC LIMIT 4`); err != nil {
		return nil, err
	}
	st.Forge, st.ForgeArt = forgeViews(true), forgeViews(false)
	for _, sh := range game.Shop {
		t := game.Things[sh.Thing]
		st.Shop = append(st.Shop, ShopView{Thing: sh.Thing, Name: t.Name, Desc: t.Desc, Price: sh.Price, Kind: t.Kind})
	}
	if thing, price := game.DailyDeal(dealDay(now)); thing != "" {
		t := game.Things[thing]
		st.Shop = append(st.Shop, ShopView{Thing: thing, Name: t.Name, Desc: t.Desc, Price: price, Kind: t.Kind, Deal: true})
	}

	rows, err := s.db.Query(`SELECT u.name, r.dmg FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? AND r.dmg > 0 ORDER BY r.dmg DESC, u.name LIMIT 10`, idx)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t TopHit
		if err := rows.Scan(&t.Name, &t.Dmg); err != nil {
			rows.Close()
			return nil, err
		}
		st.RaidTop = append(st.RaidTop, t)
	}
	rows.Close()

	if st.Players, err = s.players(now); err != nil {
		return nil, err
	}

	rows, err = s.db.Query(`SELECT id, user, name, kind, raid, ladder, crit, vorpal, found, special, at FROM hits ORDER BY id DESC LIMIT 100`)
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

	if st.Kills, err = s.kills(`ORDER BY k.id DESC LIMIT 30`); err != nil {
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
	rows, err := s.db.Query(`SELECT id, name, raid_dealt, xp, ladder, ladder_variant, boost, boost_until, joined, hp, hp_at, out, vorpal_dry, bot,
		COALESCE((SELECT until FROM effects WHERE user = users.id AND kind = ?), 0) FROM users
		WHERE messages > 0 ORDER BY raid_dealt DESC, name`, game.EffectRegen)
	if err != nil {
		return nil, err
	}
	out := []PlayerView{}
	dry := map[string]int64{}
	for rows.Next() {
		var p PlayerView
		var ladder, boost int
		var until int64
		var v game.Variant
		var hp float64
		var hpAt, vd, boostTo, xp int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Dealt, &xp, &ladder, &v, &boost, &until, &p.Joined, &hp, &hpAt, &p.Out, &vd, &p.Bot, &boostTo); err != nil {
			rows.Close()
			return nil, err
		}
		dry[p.ID] = vd
		vit := vitalsOf(xp, hp, hpAt, p.Out, boostTo, now)
		p.Level, p.HP, p.MaxHP, p.Out = vit.level, int(vit.hp), vit.max, vit.out
		p.Boss = game.Ladder(ladder, wall).With(v).Name
		p.BossNum = ladder + 1
		if now.Unix() < until && boost > 1 {
			p.Boosted = boost
		}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		for _, slot := range []string{"weapon", "pet"} {
			it, err := worn(s.db, out[i].ID, slot)
			if err != nil {
				return nil, err
			}
			if it == nil {
				continue
			}
			v := itemView(*it, out[i].Level)
			v.Source = ""
			if slot == "weapon" {
				v.withVorpalDry(it.Weapon, dry[out[i].ID])
				out[i].Weapon = &v
			} else {
				out[i].Pet = &v
			}
		}
	}
	return out, nil
}

func (s *Store) me(user string, now time.Time) (*MeView, error) {
	m := &MeView{ID: user, Items: []ItemView{}, Effects: []EffectView{}}
	var ladder int
	var ladderDmg, until, vorpalDry int64
	var v game.Variant
	var traits string
	var dealDayBought string
	var swUsed bool
	err := s.db.QueryRow(`SELECT name, ladder, ladder_variant, ladder_traits, ladder_dmg, raid_dealt, xp, messages, crits, adrenaline, slopcoin, boost, boost_until, vorpal_dry, deal_day, second_wind FROM users WHERE id = ?`, user).
		Scan(&m.Name, &ladder, &v, &traits, &ladderDmg, &m.Dealt, &m.XP, &m.Messages, &m.Crits, &m.Adrenaline, &m.Slopcoin, &m.Boost, &until, &vorpalDry, &dealDayBought, &swUsed)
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
		m.FullIn = int64(math.Ceil((float64(vit.max) - vit.hp) / float64(vit.max) * game.RegenSeconds))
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
	m.MaxAdrenaline = game.AdrenalineCap(game.LoadoutOf(weapon))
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
		v := itemView(it, vit.level)
		if it.Equipped && it.Kind == game.KindWeapon {
			v.withVorpalDry(it.Weapon, vorpalDry)
		}
		v.Action, v.Why = action(it, weapon, keys, m.Adrenaline, vit, noMedkits, ladder+1)
		if !it.Equipped {
			v.Sell = sellValue(it)
			v.Listable = Listable(it) == ""
		}
		m.Items = append(m.Items, v)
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
		if ok, why := game.CanSlot(weapon, it.Thing); !ok {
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
			return "Use", "Your weapon's tier is already your boss's"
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
			return "Open", "Needs a " + game.Things[key].Name
		}
		return "Open", ""
	case game.KindArtefact:
		cost := game.Things[it.Thing].Cost
		// Over the cap or not yet saved up: the same short reason (the user).
		if adrenaline < float64(cost) || float64(cost) > game.AdrenalineCap(game.LoadoutOf(weapon)) {
			return "Activate", "Not enough adrenaline"
		}
		return "Activate", ""
	}
	return "", ""
}

// RaidNow is the raid boss up now, for Evelyn's intro post.
func (s *Store) RaidNow() (BossView, error) {
	idx, dmg, b, err := currentRaid(s.db)
	if err != nil {
		return BossView{}, err
	}
	return bossView(idx, b, dmg), nil
}

// Announcements are the kills Evelyn should post, after kill id `after`.
func (s *Store) Announcements(after int64) ([]KillView, error) {
	return s.kills(`WHERE k.announce = 1 AND k.id > ? ORDER BY k.id LIMIT 20`, after)
}

func (s *Store) kills(tail string, args ...any) ([]KillView, error) {
	rows, err := s.db.Query(`SELECT k.id, k.kind, k.boss_idx, k.boss, COALESCE(u.name, ''), k.top, k.drops,
		k.next_idx, k.next_variant, COALESCE(r.power, 1), COALESCE(r.mutator, ''), k.finisher, k.awards, k.outcome, k.done, k.at
		FROM kills k LEFT JOIN users u ON u.id = k.user LEFT JOIN raids r ON r.idx = k.next_idx `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KillView{}
	for rows.Next() {
		var k KillView
		var top, drops, awards string
		var nextIdx int
		var nextVariant game.Variant
		var nextPower float64
		var nextMut game.Mutator
		if err := rows.Scan(&k.ID, &k.Kind, &k.BossIdx, &k.Boss, &k.User, &top, &drops, &nextIdx, &nextVariant, &nextPower, &nextMut, &k.Finisher, &awards, &k.Outcome, &k.Done, &k.At); err != nil {
			return nil, err
		}
		if nextIdx >= 0 {
			next := bossView(nextIdx, game.Raid(nextIdx).With(nextVariant).Scaled(nextPower).Mutated(nextMut), 0)
			k.Next = &next
		}
		if err := json.Unmarshal([]byte(top), &k.Top); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(drops), &k.Drops); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(awards), &k.Awards); err != nil {
			return nil, err
		}
		for i := range k.Drops {
			d := &k.Drops[i]
			d.RarityName, d.Color = d.Rarity.String(), d.Rarity.Color()
			// Kills from before item kinds count by rarity alone.
			d.Notable = d.Rarity.Notable() && (d.Kind == "" || d.Kind == game.KindWeapon || d.Kind == game.KindPet)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// FindView is a lucky find: what it was (kind and thing name its sprite) and when.
type FindView struct {
	Kind  game.Kind `json:"kind"`
	Thing string    `json:"thing"`
	Name  string    `json:"name"`
	At    int64     `json:"at"`
}

// finds is a player's lucky finds in the last findsShown, newest first.
func (s *Store) finds(user string, now time.Time) ([]FindView, error) {
	rows, err := s.db.Query(`SELECT kind, thing, name, at FROM finds WHERE user = ? AND at >= ? ORDER BY at DESC, id DESC LIMIT 20`,
		user, now.Add(-findsShown).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FindView{}
	for rows.Next() {
		var f FindView
		if err := rows.Scan(&f.Kind, &f.Thing, &f.Name, &f.At); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
