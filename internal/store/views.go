package store

import (
	"database/sql"
	"errors"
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
	// Anim is where her animation sheets are, less "-<clip>.webp" ("" for none).
	Anim string `json:"anim,omitempty"`
	// Scene is the backdrop painted for her ("" for none, and for variants).
	Scene string `json:"scene,omitempty"`
}

// BossSprite says where a boss's picture is ("" for none); main sets it
// from the roster's sprite folder.
var BossSprite = func(id string, v game.Variant) string { return "" }

// BossAnim says where a boss's animation sheets are ("" for none): a path to
// add "-<clip>.webp" to, with a version after a "?". main sets it.
var BossAnim = func(id string, v game.Variant) string { return "" }

// BossScene says where a boss's own backdrop is ("" for none). main sets it.
var BossScene = func(id string, v game.Variant) string { return "" }

// PetSprite says where a pet's picture is ("" for none); pets' pictures sit
// with the bosses' (<pet id>.png).
var PetSprite = func(id string) string { return "" }

func bossView(idx int, b game.Boss, dmg int64) BossView {
	v := BossView{Idx: idx, ID: b.ID, Name: b.Name, HP: b.HP, Dmg: dmg, WeakText: b.Traits.WeakText(), ResistText: b.Traits.ResistText(),
		Blurb: b.Blurb, History: b.History, Variant: b.Variant, Sprite: BossSprite(b.ID, b.Variant),
		Weak: b.Traits.Weak, Resist: b.Traits.Resist, Title: b.Look.Title, Colour: b.Look.Colour, Lines: b.Look.Lines, Anim: BossAnim(b.ID, b.Variant),
		Scene: BossScene(b.ID, b.Variant)}
	if mi, ok := game.MutatorOf(b.Mutator); ok {
		v.Mutator, v.MutatorName, v.MutatorDesc = mi.ID, mi.Name, mi.Desc
	}
	return v
}

// PowerUpView is a power-up slotted into a weapon.
type PowerUpView struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Desc  string `json:"desc"`  // what it does, shown on hover
	Total string `json:"total"` // what all of this kind on the weapon add up to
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
	// Pot is what one goes into the Melting Pot for (0: it doesn't).
	Pot int `json:"pot,omitempty"`
	// FromPot: it came out of the pot, so can't go back in.
	FromPot bool `json:"from_pot,omitempty"`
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
	// MegaDry and MegaChance are the same for Mega Vorpal.
	MegaDry    *int64  `json:"mega_dry,omitempty"`
	MegaChance float64 `json:"mega_chance,omitempty"`
	// Tier is a weapon's tier: the ladder boss it dropped from (shown again
	// from 16 Dec 2026, the user; 0 counts as 1).
	Tier int `json:"tier,omitempty"`
	// Retune is what a Gold Upgrade Kit would do for the worn weapon, when
	// it would do anything.
	Retune *RetuneView `json:"retune,omitempty"`
}

// RetuneView is how far the worn weapon's tier is behind its wearer's ladder
// boss, and what the next Gold Upgrade Kit does about it (22 Dec 2026, the
// user: people with old guns didn't know a kit raises their tier).
type RetuneView struct {
	Boss int `json:"boss"`
	To   int `json:"to"`
	Gain int `json:"gain"` // percent more damage
}

// withRetune adds that for a wearer on boss (from 1).
func (v *ItemView) withRetune(w *game.Weapon, boss int) {
	if w == nil || !w.Identified || !w.Power {
		return
	}
	from := max(1, w.Tier)
	if to := game.Retune(from, boss); to > from {
		v.Retune = &RetuneView{Boss: boss, To: to, Gain: game.RetuneGain(from, to)}
	}
}

// withVorpalDry adds the wearer's Vorpal and Mega Vorpal dry streaks to a
// worn weapon that has them.
func (v *ItemView) withVorpalDry(w *game.Weapon, g game.Grid, dry, megaDry int64) {
	if w == nil || !w.Identified {
		return
	}
	lo := game.LoadoutOf(w).WithGrid(g)
	if lo.MegaVorpal {
		v.MegaDry, v.MegaChance = &megaDry, lo.MegaOdds()
	}
	if lo.Vorpal > 0 {
		v.VorpalDry, v.VorpalChance = &dry, lo.VorpalOdds(0)
	}
}

// itemView is an item for the page; a weapon's DPC is for a player of the
// given level and Slop Grid (its wearer, or whoever is looking).
func itemView(it StoredItem, level int, g game.Grid) ItemView {
	v := ItemView{ID: it.ID, Kind: it.Kind, Thing: it.Thing, Rarity: it.Rarity, Name: it.Name(),
		Lines: it.Lines(), Equipped: it.Equipped, Source: it.Source}
	if v.Lines == nil {
		v.Lines = []string{}
	}
	if w := it.Weapon; it.Equipped && w != nil && w.Power && w.Identified && g.ExtraSlots() > 0 {
		more := *w // Extra Barrel: the held gun's slots, one up
		more.Slots += g.ExtraSlots()
		v.Lines = game.Item{Kind: it.Kind, Rarity: it.Rarity, Weapon: &more}.Lines()
	}
	if w := it.Weapon; it.Kind == game.KindWeapon && w != nil && w.Identified {
		v.DPC = w.DPC(level, g)
		v.AllIn = w.AllIn(level, g)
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
			v.PowerUps = append(v.PowerUps, PowerUpView{t.Name, t.Color, t.Desc, game.PowerUpTotal(p, w.Count(p))})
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

// ArtefactView is an artefact another player has running, for the Players
// list. It carries when it ends rather than the time left, so the list only
// changes (and redraws) when an artefact starts or stops.
type ArtefactView struct {
	Thing string `json:"thing"` // for its sprite
	Name  string `json:"name"`
	Until int64  `json:"until"`
}

// effectThings is each effect's artefact, and boostThings each damage
// multiplier's.
var effectThings, boostThings = func() (map[game.Effect]string, map[int]string) {
	fx, boosts := map[game.Effect]string{}, map[int]string{}
	for id, t := range game.Things {
		switch {
		case t.Kind != game.KindArtefact:
		case t.Effect == game.EffectDamage:
			boosts[t.Boost] = id
		default:
			fx[t.Effect] = id
		}
	}
	return fx, boosts
}()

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
	// Artefacts are the ones they have running, damage first.
	Artefacts []ArtefactView `json:"artefacts,omitempty"`
	Level     int            `json:"level"`
	HP        int            `json:"hp"`
	MaxHP     int            `json:"max_hp"`
	Out       bool           `json:"out,omitempty"` // knocked out of the raid
	Bot       bool           `json:"bot,omitempty"` // a bot playing on autopilot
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
	// BossSources is where the damage on their own boss came from.
	BossSources []SourceView `json:"boss_sources"`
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
	// Grid is where they are with the Slop Grid, for the tab's count.
	Grid GridNudge `json:"grid"`
}

// GridNudge is a player's unspent steps and Key Spheres on the Slop Grid.
type GridNudge struct {
	Class string `json:"class"` // "" before picking
	Steps int    `json:"steps"`
	Keys  int    `json:"keys"`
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
	Share   int  `json:"share"`    // percent of a player at its level's max HP it takes
	Level   int  `json:"level"`    // the level it fights at (0: each player's own)
	HP      int  `json:"hp"`       // hit points that attack takes at its level (0 with no level)
	Yours   int  `json:"yours"`    // ...and off the viewer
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
