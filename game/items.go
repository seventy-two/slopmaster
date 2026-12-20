package game

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// The loot is modelled on the Monster Madness UT2004 RPG server's "Weapons
// of Power": magic weapons with a +/- level (negative ones are cursed and
// stick to your hand until repaired), Weapons of Power with slots for
// power-ups, adrenaline artefacts, and keys that open chests.

// Kind is what sort of thing an item is.
type Kind string

const (
	KindWeapon   Kind = "weapon"
	KindPet      Kind = "pet"
	KindPowerUp  Kind = "powerup"
	KindKit      Kind = "kit"
	KindKey      Kind = "key"
	KindChest    Kind = "chest"
	KindArtefact Kind = "artefact"
)

// Attr is a magic weapon's attribute: what its level applies to.
type Attr string

const (
	AttrNone Attr = "" // the level is damage: +20% a level
	// AttrEnergy: the adrenaline bar holds EnergyBarPerLevel% more and +0.5%
	// chance a message to find an artefact, a level. Every attribute's level
	// is damage too, like a plain weapon's (15 Dec 2026, the user).
	AttrEnergy Attr = "energy"
	AttrLucky  Attr = "lucky"  // +0.5% chance a message to find something, a level
	AttrPoison Attr = "poison" // 5% of each hit again as poison, a level
	// Added 9 Dec 2026 with boss attacks: lifesteal, 3% a level (see game.Heal).
	AttrVampire Attr = "vampire"
	// AttrKeen: +2% crit chance a level (15 Dec 2026, with the crit set).
	AttrKeen Attr = "keen"
)

// Weapon is a magic weapon. Its level and attribute are hidden until it's
// identified (first worn).
type Weapon struct {
	Gun        string   `json:"gun"`
	Level      int      `json:"level"`
	Attr       Attr     `json:"attr,omitempty"`
	Power      bool     `json:"power,omitempty"` // a Weapon of Power
	Slots      int      `json:"slots,omitempty"` // power-up slots (Weapons of Power)
	PowerUps   []string `json:"powerups,omitempty"`
	Uniques    []string `json:"uniques,omitempty"` // Mythic and better: see Uniques
	Identified bool     `json:"identified,omitempty"`
	// Tier is the number of the ladder boss it dropped from (raid drops and
	// crates: the boss the player was on). 0 is a weapon from before tiers,
	// which counts as tier 1. Hidden from players.
	Tier int `json:"tier,omitempty"`
}

// Weapon tiers: x1.35 damage a tier past 6 from 11 Dec 2026, dropped for
// player level on 15 Dec, then back the same day at TierStep a tier (the
// user: slow enough that rarity still matters, e.g. a tier 20 Eternal about
// matches a tier 10 Legendary, never a tier 11 Junk beating a tier 10
// Ultimate), and hidden on the page.
const TierStep = 1.035

// TierMult is a weapon tier's damage multiplier.
func TierMult(tier int) float64 {
	return math.Pow(TierStep, float64(max(0, tier-1)))
}

// DamagePerLevel is the +% damage of each level of a plain weapon (doubled
// from 10 on 11 Dec 2026, so an Ultimate +10 triples damage). Cursed levels
// stay at CursePerLevel.
const (
	DamagePerLevel = 20
	CursePerLevel  = 10
)

// levelDamage is the +% damage of a plain weapon's level.
func levelDamage(level int) int {
	if level < 0 {
		return CursePerLevel * level
	}
	return DamagePerLevel * level
}

// Unique is a special effect only Mythic and better weapons roll.
type Unique struct {
	Name string
	Desc string
}

// Uniques are the special effects: Mythic and Ancient weapons roll one,
// Legendary two, Ultimate three (UniqueCount).
var Uniques = map[string]Unique{
	"doubletap":   {"Double Tap", "10% chance a message hits twice"},
	"executioner": {"Executioner", "+50% damage to a boss under 25% HP"},
	"weakspot":    {"Weakspot", "weaknesses are tripled instead of doubled"},
	"thunder":     {"Thunderclap", "5% chance a message also deals 3% of the raid boss's HP"},
	"plunder":     {"Plunder", "your own boss kills drop an extra item"},
	"midas":       {"Midas", "your own boss kills pay slopcoin (10 x the boss's number)"},
	// Crits, 15 Dec 2026.
	"overkill":  {"Overkill", "crits do triple damage instead of double"},
	"chaincrit": {"Chain Crit", "a crit has a 50% chance to crit again (up to 3 times)"},
	"critecho":  {"Critical Echo", "every crit also echoes for 100% of the hit"},
	// 16 Dec 2026, from review 3 (the user's picks).
	"opportunist": {"Opportunist", "bosses' resistances don't apply to you"},
	"aftershock":  {"Aftershock", "a message that kills your own boss hits the raid boss a second time"},
}

// UniqueCount is how many unique effects a weapon of a rarity rolls.
func UniqueCount(r Rarity) int {
	switch {
	case r == Ultimate:
		return 3
	case r == Legendary:
		return 2
	case r >= Mythic:
		return 1
	}
	return 0
}

// uniqueOrder fixes the order uniques are drawn in, so rolls are repeatable.
var uniqueOrder = []string{"doubletap", "executioner", "weakspot", "thunder", "plunder", "midas", "overkill", "chaincrit", "critecho", "opportunist", "aftershock"}

// UniqueOrder is every unique, in roll order (for the Help tab).
func UniqueOrder() []string { return append([]string(nil), uniqueOrder...) }

// Unique effects' numbers.
const (
	DoubleTapChance   = 0.10
	ExecuteBelow      = 0.25 // of the boss's HP
	ExecutePct        = 50
	ThunderChance     = 0.05
	ThunderPct        = 3 // of the raid boss's HP
	MidasCoinsPerBoss = 10
)

// Cursed says whether the weapon is cursed: a negative level. A cursed
// weapon can't be taken off until it's repaired.
func (w *Weapon) Cursed() bool { return w != nil && w.Level < 0 }

// DPC is the damage per character of chat a player of the given level
// does with the weapon, before crits, weaknesses and artefacts: the
// weapon's level (plain weapons), Damage power-ups and tier, times the
// player's level multiplier.
func (w *Weapon) DPC(level int) float64 {
	lo := LoadoutOf(w)
	return lo.GunMult() * lo.TierMult * LevelMult(level)
}

// GunMult is a loadout's damage multiplier from the weapon itself: its level
// and attribute (DamagePct, a cursed weapon never below 10%), times its
// Damage power-ups (PowerDamagePct).
func (lo Loadout) GunMult() float64 {
	return float64(max(10, 100+lo.DamagePct)) / 100 * (1 + float64(lo.PowerDamagePct)/100)
}

// Count is how many of a power-up are slotted in.
func (w *Weapon) Count(id string) int {
	n := 0
	for _, p := range w.PowerUps {
		if p == id {
			n++
		}
	}
	return n
}

// Item is anything in a player's bag. ID is set by the store. Thing names a
// catalogue entry (Things) for everything but weapons.
type Item struct {
	ID   int64 `json:"id"`
	Kind Kind  `json:"kind"`
	// Relists is how many times the item came back from the Exchange unsold
	// (a bot halves its price each time).
	Relists int     `json:"relists,omitempty"`
	Rarity  Rarity  `json:"rarity"`
	Thing   string  `json:"thing,omitempty"`
	Weapon  *Weapon `json:"weapon,omitempty"`
	// Pets: their name and blurb, kept with the item so a roster change
	// doesn't rename pets already found.
	Label string `json:"label,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Slot is where an item is worn: "weapon", "pet" or "" for neither.
func (it Item) Slot() string {
	switch it.Kind {
	case KindWeapon:
		return "weapon"
	case KindPet:
		return "pet"
	}
	return ""
}

// Name is how the item is shown: "Fabled Minigun" before a weapon is
// identified, then "Lucky Minigun +3", "Flak Cannon -2" or
// "Minigun of Power +7".
func (it Item) Name() string {
	switch it.Kind {
	case KindWeapon:
		w := it.Weapon
		if w == nil {
			return "Weapon"
		}
		if !w.Identified {
			return it.Rarity.String() + " " + w.Gun
		}
		var b strings.Builder
		if a := attrNames[w.Attr]; a != "" {
			b.WriteString(a + " ")
		}
		b.WriteString(w.Gun)
		if w.Power {
			b.WriteString(" of Power")
		}
		fmt.Fprintf(&b, " %+d", w.Level)
		return b.String()
	case KindPet:
		if it.Label != "" {
			return it.Label
		}
		return it.Rarity.String() + " pet"
	}
	if t, ok := Things[it.Thing]; ok {
		return t.Name
	}
	return it.Thing
}

// Notable says whether the item is rare enough to announce: weapons of
// Mythic or better, and every pet.
func (it Item) Notable() bool {
	return it.Kind == KindPet || (it.Kind == KindWeapon && it.Rarity.Notable())
}

var attrNames = map[Attr]string{AttrEnergy: "Energy", AttrLucky: "Lucky", AttrPoison: "Poison", AttrVampire: "Vampiric", AttrKeen: "Keen"}

// Lines describe an item for the page.
func (it Item) Lines() []string {
	switch it.Kind {
	case KindWeapon:
		w := it.Weapon
		if w == nil {
			return nil
		}
		if !w.Identified {
			return []string{"Unidentified: wear it to find out. Might be cursed."}
		}
		// Every weapon's level is damage; an attribute adds its own bonus on
		// top (15 Dec 2026, the user: attributes alone were usually worthless).
		out := []string{fmt.Sprintf("%+d%% damage", levelDamage(w.Level))}
		switch w.Attr {
		case AttrEnergy:
			out = append(out, fmt.Sprintf("+%d adrenaline bar", EnergyBarPerLevel*w.Level),
				fmt.Sprintf("%+.1f%% chance a message to find an artefact", 0.5*float64(w.Level)))
		case AttrLucky:
			out = append(out, fmt.Sprintf("%+.1f%% chance a message to find something", 0.5*float64(w.Level)))
		case AttrPoison:
			out = append(out, fmt.Sprintf("%d%% of each hit again as poison", 5*w.Level))
		case AttrVampire:
			out = append(out, fmt.Sprintf("Heals %d%% of your HP for each tenth of the raid boss you take off", VampirePerLevel*w.Level))
		case AttrKeen:
			out = append(out, fmt.Sprintf("%+d%% crit chance", KeenPerLevel*w.Level))
		}
		if w.Cursed() {
			out = append(out, "Cursed: stuck in your hand until you use a Repair Kit")
		}
		for _, u := range w.Uniques {
			if un, ok := Uniques[u]; ok {
				out = append(out, fmt.Sprintf("★ %s: %s", un.Name, un.Desc))
			}
		}
		if w.Power {
			out = append(out, fmt.Sprintf("Power-up slots: %d of %d used", len(w.PowerUps), w.Slots))
		}
		return out
	case KindPet:
		var out []string
		if it.Note != "" {
			out = append(out, it.Note)
		}
		return append(out, "Cosmetic. Only its owner drops it, and hardly ever.")
	}
	if t, ok := Things[it.Thing]; ok {
		return []string{t.Desc}
	}
	return nil
}

// Thing is a catalogue entry: a power-up, kit, key, chest or artefact.
type Thing struct {
	Kind  Kind
	Name  string
	Desc  string
	Color string // the power-up colours from the server where it had them
	Cap   int    // power-ups: most per weapon
	// Artefacts: adrenaline cost, damage multiplier (damage artefacts) and
	// effect (the rest; one of each effect runs at a time).
	Cost, Boost int
	Effect      Effect
	// Chests: the key that opens it.
	Key string
}

// Things are every power-up, kit, key, chest and artefact.
var Things = map[string]Thing{
	// Power-ups: slotted into a Weapon of Power, one slot each, for good.
	"damage":  {Kind: KindPowerUp, Name: "Damage", Desc: "+10% of your gun's damage, on top of its level. Up to 10 on a weapon.", Color: "#b03ad8", Cap: 10},
	"damage5": {Kind: KindPowerUp, Name: "Super Damage", Desc: "+50% of your gun's damage, on top of its level. One per weapon.", Color: "#d83a6a", Cap: 1},
	"poison":  {Kind: KindPowerUp, Name: "Poison", Desc: "10% of each hit again as poison over 2 minutes. Up to 5.", Color: "#5fbf3a", Cap: 5},
	"poison5": {Kind: KindPowerUp, Name: "Super Poison", Desc: "50% of each hit again as poison over 2 minutes. One per weapon.", Color: "#3a9f2a", Cap: 1},
	// Added 11 Dec 2026 (the user's ask): rarer, stronger poison.
	"poisonp":    {Kind: KindPowerUp, Name: "Poison+", Desc: "100% of each hit again as poison over 2 minutes. One per weapon.", Color: "#22b39a", Cap: 1},
	"poisonpp":   {Kind: KindPowerUp, Name: "Poison++", Desc: "200% of each hit again as poison over 2 minutes. One per weapon.", Color: "#9b4ad8", Cap: 1},
	"vorpal":     {Kind: KindPowerUp, Name: "Vorpal", Desc: "1 message in 200 kills your boss and the next outright (past the wall: just your boss) and takes a quarter off the raid boss. One per weapon.", Color: "#9aa3b5", Cap: 1},
	"lucky":      {Kind: KindPowerUp, Name: "Lucky", Desc: "+1% chance a message to find something. Up to 3.", Color: "#f08a24", Cap: 3},
	"superlucky": {Kind: KindPowerUp, Name: "Super Lucky", Desc: "+3% chance a message to find something, chests included. One per weapon.", Color: "#ffb347", Cap: 1},
	"energy":     {Kind: KindPowerUp, Name: "Energy", Desc: "Your adrenaline bar holds 20 more, and +1% chance a message to find an artefact. Up to 5.", Color: "#c0c6d0", Cap: 5},
	"trophy":     {Kind: KindPowerUp, Name: "Trophy", Desc: "Better odds on boss drops. One per weapon.", Color: "#e8c547", Cap: 1},
	"vampire":    {Kind: KindPowerUp, Name: "Vampire", Desc: "Heals 20% of your HP for each tenth of the raid boss you take off. Up to 4.", Color: "#c8283c", Cap: 4},
	// Very rare, added 14 Dec 2026 (the user's designs).
	"echop":     {Kind: KindPowerUp, Name: "Echo", Desc: "+10% chance a message echoes for 1-100% of its damage, and an echo can echo. Up to 3.", Color: "#5fd3ff", Cap: 3},
	"superecho": {Kind: KindPowerUp, Name: "Super Echo", Desc: "+30% chance a message echoes for 1-100% of its damage, and an echo can echo. One per weapon.", Color: "#7c5cff", Cap: 1},
	"padding":   {Kind: KindPowerUp, Name: "Padding", Desc: "Every message counts as at least 20 characters. One per weapon.", Color: "#e88fc0", Cap: 1},
	// Crits, added 15 Dec 2026 (the user's ask; the Megas are the user's).
	"crit":      {Kind: KindPowerUp, Name: "Crit", Desc: "+4% crit chance. Up to 5.", Color: "#ff5a3c", Cap: 5},
	"critdmg":   {Kind: KindPowerUp, Name: "Crit Damage", Desc: "+50% crit damage. Up to 4.", Color: "#ff8f3c", Cap: 4},
	"supercrit": {Kind: KindPowerUp, Name: "Super Crit", Desc: "+10% crit chance and +100% crit damage. One per weapon.", Color: "#ff3c8f", Cap: 1},
	"megacrit":  {Kind: KindPowerUp, Name: "Mega Crit", Desc: "+20% crit chance. One per weapon.", Color: "#ff2a2a", Cap: 1},
	// Mega Vorpal (15 Dec 2026, the user's design): extremely rare.
	"megavorpal":  {Kind: KindPowerUp, Name: "Mega Vorpal", Desc: "1 message in 300 blasts through 6 of your bosses (2 past the wall) and takes 50% off the raid boss. One per weapon.", Color: "#e0d0ff", Cap: 1},
	"megacritdmg": {Kind: KindPowerUp, Name: "Mega Crit Damage", Desc: "+200% crit damage. One per weapon.", Color: "#ffd23c", Cap: 1},
	// 16 Dec 2026, from review 3 (the user's picks).
	"megaecho":   {Kind: KindPowerUp, Name: "Mega Echo", Desc: "Your echoes are always the full hit. One per weapon.", Color: "#9fe8ff", Cap: 1},
	"secondwind": {Kind: KindPowerUp, Name: "Second Wind", Desc: "A raid attack or rage that would knock you out leaves you on 1 HP instead. Ready again after you kill one of your own bosses. One per weapon.", Color: "#7fe0a0", Cap: 1},
	"opener":     {Kind: KindPowerUp, Name: "Opener", Desc: "Your first message after 10 minutes without one does triple damage. One per weapon.", Color: "#ffe08a", Cap: 1},
	"thorns":     {Kind: KindPowerUp, Name: "Thorns", Desc: "When a raid attack hits you (or your Shield), the raid boss and your own boss each take 500 characters' worth of your damage back. Up to 3.", Color: "#8a9a3c", Cap: 3},
	"megalucky":  {Kind: KindPowerUp, Name: "Mega Lucky", Desc: "Every lucky find comes with a second one. One per weapon.", Color: "#ffcf3c", Cap: 1},

	// Kits: used on the weapon you're wearing.
	"repair":  {Kind: KindKit, Name: "Repair Kit", Desc: "Lifts the curse from the weapon you're wearing (it becomes +0)."},
	"upgrade": {Kind: KindKit, Name: "Upgrade Kit", Desc: "+1 power-up slot on the Weapon of Power you're wearing, up to 20."},
	"gold":    {Kind: KindKit, Name: "Gold Upgrade Kit", Desc: "Turns the weapon you're wearing (+0 or better) into a Weapon of Power. On a Weapon of Power it raises its tier by 10, never past the boss you're on."},
	"medkit":  {Kind: KindKit, Name: "Medkit", Desc: "Heals you to full HP, and gets you back up if a raid boss knocked you out. Can be used on a knocked-out friend from the Players list."},
	// The Extractor (16 Dec 2026, the user: as rare as a Mega power-up).
	"extractor": {Kind: KindKit, Name: "Extractor", Desc: "Takes one power-up back out of the weapon you're wearing and puts it in your bag."},

	// Keys open chests.
	"redkey":    {Kind: KindKey, Name: "Red Key", Desc: "Opens an Artefact Chest."},
	"orangekey": {Kind: KindKey, Name: "Orange Key", Desc: "Opens a Power-up Chest."},
	"crowbar":   {Kind: KindKey, Name: "Crowbar", Desc: "Opens a Weapons Crate."},

	"artchest": {Kind: KindChest, Name: "Artefact Chest", Desc: "An artefact. Needs a Red Key.", Key: "redkey"},
	"pupchest": {Kind: KindChest, Name: "Power-up Chest", Desc: "Three power-ups. Needs an Orange Key.", Key: "orangekey"},
	"crate":    {Kind: KindChest, Name: "Weapons Crate", Desc: "A good weapon, never cursed. Needs a Crowbar.", Key: "crowbar"},
	// Tiered crates (18 Dec 2026, the user): shop only, no key, a weapon of
	// at least their rarity (see TieredCrates).
	"crate7": {Kind: KindChest, Name: "Ancient Crate", Desc: "An Ancient or better weapon, never cursed. No key needed."},
	"crate8": {Kind: KindChest, Name: "Legendary Crate", Desc: "A Legendary or better weapon, never cursed. No key needed."},
	"crate9": {Kind: KindChest, Name: "Ultimate Crate", Desc: "An Ultimate weapon, never cursed. No key needed."},
	// Richer chests (18 Dec 2026, the user): shop only, no key, rarer
	// things likelier (see RichChests).
	"pupchest2": {Kind: KindChest, Name: "Rare Power-up Chest", Desc: "Three power-ups, rarer ones much likelier. No key needed."},
	"pupchest3": {Kind: KindChest, Name: "Epic Power-up Chest", Desc: "Three power-ups, rare ones likelier still. No key needed."},
	"artchest2": {Kind: KindChest, Name: "Rare Artefact Chest", Desc: "An artefact, rarer ones likelier. No key needed."},
	"artchest3": {Kind: KindChest, Name: "Epic Artefact Chest", Desc: "An artefact, rare ones likelier still. No key needed."},
	// The Melting Pot's best (Season 3, 20 Dec 2026): made only there.
	"pupchest4": {Kind: KindChest, Name: "Legendary Power-up Chest", Desc: "Three power-ups, the rarest likeliest of all. Only from the Melting Pot. No key needed."},
	"artchest4": {Kind: KindChest, Name: "Legendary Artefact Chest", Desc: "An artefact, the rarest likeliest of all. Only from the Melting Pot. No key needed."},
	// The Welcome Pack (15 Dec 2026, the user's gift to every player): no key.
	"welcome": {Kind: KindChest, Name: "Welcome Pack", Desc: "5 Repair Kits, 5 Medkits, and an Artefact Chest, Power-up Chest and Weapons Crate with their keys. No key needed."},

	// Artefacts: spend adrenaline for a boost. More added 14 Dec 2026 (the
	// user's picks; Echo is the user's own design).
	"dd":      {Kind: KindArtefact, Name: "Double Damage", Desc: "Holds 50 adrenaline while it runs: double damage for an hour.", Cost: 50, Boost: 2, Effect: EffectDamage},
	"td":      {Kind: KindArtefact, Name: "Triple Damage", Desc: "Holds 100 adrenaline while it runs: triple damage for an hour.", Cost: 100, Boost: 3, Effect: EffectDamage},
	"qd":      {Kind: KindArtefact, Name: "Quad Damage", Desc: "Holds 150 adrenaline while it runs: quadruple damage for an hour.", Cost: 150, Boost: 4, Effect: EffectDamage},
	"charm":   {Kind: KindArtefact, Name: "Lucky Charm", Desc: "Holds 40 adrenaline while it runs: three times your chance to find things for an hour.", Cost: 40, Effect: EffectLuck},
	"shield":  {Kind: KindArtefact, Name: "Shield", Desc: "Holds 60 adrenaline while it runs: blocks every raid boss attack and rage on you for an hour.", Cost: 60, Effect: EffectShield}, // 40 until the Season 2 review (T10)
	"booster": {Kind: KindArtefact, Name: "Booster", Desc: "Holds 30 adrenaline while it runs: back to full HP, then three times the healing for an hour.", Cost: 30, Effect: EffectRegen},
	"venom":   {Kind: KindArtefact, Name: "Venom", Desc: "Holds 60 adrenaline while it runs: twice your poison for an hour.", Cost: 60, Effect: EffectVenom},
	"vedge":   {Kind: KindArtefact, Name: "Vorpal Edge", Desc: "Holds 100 adrenaline while it runs: +2% Vorpal chance a message for an hour, Vorpal power-up or not.", Cost: 100, Effect: EffectVorpal},
	"midas":   {Kind: KindArtefact, Name: "Midas Charm", Desc: "Holds 50 adrenaline while it runs: 1 slopcoin for every character you type for an hour.", Cost: 50, Effect: EffectMidas},
	"echo":    {Kind: KindArtefact, Name: "Echo", Desc: "Holds 60 adrenaline while it runs: for an hour each message has a 50% chance to echo for 1-100% of its damage, and an echo can echo.", Cost: 60, Effect: EffectEcho},
	// Crit artefacts, 15 Dec 2026.
	"focus":   {Kind: KindArtefact, Name: "Focus", Desc: "Holds 50 adrenaline while it runs: four times your crit chance for an hour.", Cost: 50, Effect: EffectFocus},
	"deadeye": {Kind: KindArtefact, Name: "Deadeye", Desc: "Holds 150 adrenaline while it runs: every message crits for an hour.", Cost: 150, Effect: EffectDeadeye},
	// 16 Dec 2026, from review 3 (the user's picks).
	"analyser":  {Kind: KindArtefact, Name: "Analyser", Desc: "Holds 100 adrenaline while it runs: for an hour every boss counts as weak to everything you do, and its resistances don't apply.", Cost: 100, Effect: EffectAnalyse},
	"taunt":     {Kind: KindArtefact, Name: "Taunt", Desc: "Holds 40 adrenaline while it runs: for an hour raid attacks and rages land on you alone, and attacks take half as much.", Cost: 40, Effect: EffectTaunt},
	"hourglass": {Kind: KindArtefact, Name: "Hourglass", Desc: "Holds 80 adrenaline while it runs: 30 more minutes on every artefact you have running.", Cost: 80, Effect: EffectHourglass},
	"scavenger": {Kind: KindArtefact, Name: "Scavenger", Desc: "Holds 40 adrenaline while it runs: for an hour each of your own boss kills drops an extra.", Cost: 40, Effect: EffectScavenge},
}

// Effect is what an artefact does while it runs. A player can have one of
// each effect running; a new artefact replaces one with the same effect.
type Effect string

const (
	EffectDamage   Effect = "damage" // ×Boost damage (users.boost)
	EffectLuck     Effect = "luck"
	EffectShield   Effect = "shield"
	EffectRegen    Effect = "regen"
	EffectVenom    Effect = "venom"
	EffectVorpal   Effect = "vorpal"
	EffectMidas    Effect = "midas"
	EffectEcho     Effect = "echo"
	EffectFocus    Effect = "focus"
	EffectDeadeye  Effect = "deadeye"
	EffectAnalyse  Effect = "analyse"
	EffectTaunt    Effect = "taunt"
	EffectScavenge Effect = "scavenge"
	// EffectHourglass isn't kept: the Hourglass lengthens the others at once.
	EffectHourglass Effect = "hourglass"
)

// Running an artefact again adds its time to what's left, up to
// EffectMaxSeconds (16 Dec 2026, review 3); the Hourglass adds
// HourglassSeconds to each one running.
const (
	EffectMaxSeconds = 2 * ArtefactTimeSeconds
	HourglassSeconds = 30 * 60
)

// Artefact effect sizes.
const (
	CharmMult         = 3    // Lucky Charm: × find chance
	VenomMult         = 2    // Venom: × poison (3 until the Season 2 review, T4)
	RegenMult         = 3    // Booster: × healing
	VorpalEdgeChance  = 0.02 // Vorpal Edge: added Vorpal chance a message
	MidasCharsPerCoin = 1    // Midas Charm: characters a slopcoin (10 until Season 3, R12)
	TauntShare        = 0.5  // Taunt: × the attacks that land on you (Season 3, R12)
	EchoChance        = 0.5  // Echo: chance a message (or an echo) echoes
	EchoMax           = 10   // Echo: most echoes of one message
)

// ArtefactTimeSeconds is how long an artefact lasts.
const ArtefactTimeSeconds = 3600 // an hour (10 minutes until 15 Dec 2026, the user)

// EffectSeconds is how long an artefact with an effect lasts: an hour, the
// Shield too (it used to wait 2 hours for one attack).
func EffectSeconds(Effect) int64 { return ArtefactTimeSeconds }

// MaxAdrenaline is the most adrenaline a player can hold without Energy.
const MaxAdrenaline = 100

// Energy makes the bar bigger: an Energy weapon EnergyBarPerLevel % a level
// (20 until the Season 2 review, T3: a Legendary Energy +9 held 280 on its
// own, enough for Quad + Deadeye + Venom), each Energy power-up
// EnergyBarPowerUp %.
const (
	EnergyBarPerLevel = 10
	EnergyBarPowerUp  = 20
)

// AdrenalineCap is how much adrenaline a loadout holds: Energy's +% raises
// the bar (14 Dec 2026, the user's design). Artefacts hold their cost of it
// while they run (18 Dec 2026).
func AdrenalineCap(lo Loadout) float64 {
	return math.Max(MaxAdrenaline, MaxAdrenaline*(1+float64(lo.EnergyPct)/100))
}

// Loadout is what a player's weapon adds up to.
type Loadout struct {
	LevelMult float64 // the player's level's damage multiplier (0 counts as 1)
	TierMult  float64 // the weapon tier's damage multiplier (0 counts as 1)
	DamagePct int     // +% damage: the weapon's level and attribute
	// PowerDamagePct is the Damage power-ups' +%, which multiplies the gun's
	// damage (Season 3, R11: it used to add to DamagePct, so six of them on
	// a +9 gun were about +20%; now they're x1.6).
	PowerDamagePct int
	PoisonPct      int     // % of each hit again as poison
	Vorpal         int     // vorpal power-ups
	MegaVorpal     bool    // Mega Vorpal slotted
	FindPct        float64 // % chance a message finds something
	SuperLucky     bool    // finds can be chests
	EnergyPct      int     // +% adrenaline
	// ArtefactPct is the % chance a message finds an artefact: Energy is
	// Lucky for artefacts (15 Dec 2026, the user).
	ArtefactPct float64
	Trophy      float64 // extra luck on boss drops
	// LifestealPct is the % of each raid hit healed back as HP.
	LifestealPct int
	// EchoPct is the % chance a message (or an echo) echoes.
	EchoPct float64
	// MinChars is the fewest characters a message counts as (Padding).
	MinChars int
	// Crits (15 Dec 2026, the user's ask): +% crit chance, +% crit damage
	// (on top of BaseCritDamage), and while Focus or Deadeye runs, a
	// multiplier on the chance or a crit every message.
	CritPct, CritDmgPct int
	CritChanceMult      float64
	AlwaysCrit          bool
	// Unique effects (Mythic and better).
	DoubleTap, Executioner, Weakspot, Thunder, Plunder, Midas bool
	ChainCrit, CritEcho, Opportunist, Aftershock              bool
	// Review 3 power-ups (16 Dec 2026).
	MegaEcho, SecondWind, Opener, MegaLucky bool
	Thorns                                  int
	// Analyser is set while the artefact runs: every boss is weak to everything.
	Analyser bool
}

// LoadoutOf adds up a weapon's level, attribute and power-ups. No weapon is
// all zeroes.
func LoadoutOf(w *Weapon) Loadout {
	var lo Loadout
	if w == nil {
		return lo
	}
	lo.TierMult = TierMult(w.Tier)
	lo.DamagePct += levelDamage(w.Level) // every weapon's level; the attribute adds to it
	switch w.Attr {
	case AttrEnergy:
		lo.EnergyPct += EnergyBarPerLevel * w.Level
		lo.ArtefactPct += 0.5 * float64(w.Level)
	case AttrLucky:
		lo.FindPct += 0.5 * float64(w.Level)
	case AttrPoison:
		lo.PoisonPct += 5 * w.Level
	case AttrVampire:
		lo.LifestealPct += VampirePerLevel * w.Level
	case AttrKeen:
		lo.CritPct += KeenPerLevel * w.Level
	}
	for _, u := range w.Uniques {
		switch u {
		case "doubletap":
			lo.DoubleTap = true
		case "executioner":
			lo.Executioner = true
		case "weakspot":
			lo.Weakspot = true
		case "thunder":
			lo.Thunder = true
		case "plunder":
			lo.Plunder = true
		case "midas":
			lo.Midas = true
		case "overkill":
			lo.CritDmgPct += OverkillPct
		case "chaincrit":
			lo.ChainCrit = true
		case "critecho":
			lo.CritEcho = true
		case "opportunist":
			lo.Opportunist = true
		case "aftershock":
			lo.Aftershock = true
		}
	}
	for _, p := range w.PowerUps {
		switch p {
		case "damage":
			lo.PowerDamagePct += DamagePowerUp
		case "damage5":
			lo.PowerDamagePct += SuperDamagePowerUp
		case "poison":
			lo.PoisonPct += 10
		case "poison5":
			lo.PoisonPct += 50
		case "poisonp":
			lo.PoisonPct += 100
		case "poisonpp":
			lo.PoisonPct += 200
		case "vorpal":
			lo.Vorpal++
		case "megavorpal":
			lo.MegaVorpal = true
		case "lucky":
			lo.FindPct++
		case "superlucky":
			lo.FindPct += 3
			lo.SuperLucky = true
		case "energy":
			lo.EnergyPct += EnergyBarPowerUp
			lo.ArtefactPct++
		case "trophy":
			lo.Trophy += 0.25
		case "vampire":
			lo.LifestealPct += VampirePowerUp
		case "echop":
			lo.EchoPct += 10
		case "superecho":
			lo.EchoPct += 30
		case "padding":
			lo.MinChars = PaddingChars
		case "crit":
			lo.CritPct += CritPowerUp
		case "critdmg":
			lo.CritDmgPct += 50
		case "supercrit":
			lo.CritPct += 10
			lo.CritDmgPct += 100
		case "megacrit":
			lo.CritPct += 20
		case "megacritdmg":
			lo.CritDmgPct += 200
		case "megaecho":
			lo.MegaEcho = true
		case "secondwind":
			lo.SecondWind = true
		case "opener":
			lo.Opener = true
		case "thorns":
			lo.Thorns++
		case "megalucky":
			lo.MegaLucky = true
		}
	}
	return lo
}

// Damage and Crit power-ups (Season 3, R11: they were the two most
// left-over power-ups; Crit was +2%).
const (
	DamagePowerUp      = 10 // Damage: +% of the gun's damage
	SuperDamagePowerUp = 50 // Super Damage: likewise
	CritPowerUp        = 4  // Crit: +% crit chance
)

// Crit sizes. A crit does BaseCritDamage% (×2) plus CritDmgPct.
const (
	OverkillPct   = 100 // Overkill: +100% crit damage (×3 crits)
	ChainCritOdds = 0.5 // Chain Crit: chance a crit crits again (×2)
	ChainCritMax  = 3   // Chain Crit: most extra crits a message (×16 at most)
	FocusMult     = 4   // Focus: × crit chance
	KeenPerLevel  = 2   // Keen: +% crit chance a level
)

// PaddingChars is what Padding makes a shorter message count as.
const PaddingChars = 20

// Review 3 power-up sizes (16 Dec 2026).
const (
	OpenerMult    = 3       // Opener: x damage
	OpenerGapSecs = 10 * 60 // Opener: quiet this long first
	ThornsChars   = 500     // Thorns: characters of your damage back, each
	SecondWindHP  = 1       // Second Wind: left on this
)

// EchoChanceMax caps the echo chance (Echo power-ups and the artefact), so
// echo chains always end.
const EchoChanceMax = 0.9

// VorpalChance is each Vorpal power-up's chance a message.
const VorpalChance = 0.005

// Vorpal kills VorpalKills of your own bosses outright (the one you're on and
// the next; past the wall VorpalKillsPastWall, 18 Dec 2026, the user) and
// takes VorpalRaidPct of the raid boss wherever you are (the Season 2
// review, T2: it was an eighth past the wall, where everyone always is).
const (
	VorpalKills         = 2
	VorpalKillsPastWall = 1
	VorpalRaidPct       = 25
)

// Mega Vorpal: 1 message in 300 kills MegaVorpalKills ladder bosses
// (MegaVorpalKillsPastWall past the wall) and takes MegaVorpalRaidPct of
// the raid boss every time (18 Dec 2026, the user).
const (
	MegaVorpalChance        = 1.0 / 300
	MegaVorpalKills         = 6
	MegaVorpalKillsPastWall = 2
	MegaVorpalRaidPct       = 50
)

// VorpalKillCount is how many of your own bosses a Vorpal (or Mega Vorpal)
// kills, before or past the wall.
func VorpalKillCount(mega, pastWall bool) int {
	switch {
	case mega && pastWall:
		return MegaVorpalKillsPastWall
	case mega:
		return MegaVorpalKills
	case pastWall:
		return VorpalKillsPastWall
	}
	return VorpalKills
}

// VorpalRaidShare is the share of the raid boss a Vorpal (or Mega Vorpal) takes.
func VorpalRaidShare(mega bool) float64 {
	if mega {
		return MegaVorpalRaidPct / 100.0
	}
	return VorpalRaidPct / 100.0
}

// CanSlot says whether a power-up fits the weapon, and if not, why not.
func CanSlot(w *Weapon, powerUp string) (bool, string) {
	t, ok := Things[powerUp]
	switch {
	case !ok || t.Kind != KindPowerUp:
		return false, "That isn't a power-up."
	case w == nil:
		return false, "Wear a Weapon of Power to slot power-ups in."
	case !w.Power:
		return false, "Only a Weapon of Power has power-up slots."
	case len(w.PowerUps) >= w.Slots:
		return false, "Your weapon's slots are all full."
	case w.Count(powerUp) >= t.Cap:
		return false, fmt.Sprintf("Your weapon already has as many %s as it can take.", t.Name)
	}
	return true, ""
}

// Guns are the weapon types (cosmetic for now).
var Guns = []string{"Shotgun", "Minigun", "Grenade Launcher", "Rocket Launcher", "Sniper Rifle",
	"Link Gun", "Plasma Rifle", "Flak Cannon", "Enforcer", "Shock Rifle",
	// Added 9 Dec 2026 with the user's redrawn gun sheet.
	"Redeemer", "Railgun", "Pulse Gun", "Bio Rifle", "Lightning Gun", "Assault Rifle"}

// GunRenames are the user's renames of 14 Dec 2026, old name to new: each
// sprite kept its picture and took the new name (store.go migration 11).
var GunRenames = [][2]string{
	{"Flak Cannon", "Grenade Launcher"}, {"Lightning Gun", "Link Gun"},
	{"Grenade Launcher", "Flak Cannon"}, {"Railgun", "Shock Rifle"},
	{"Ion Cannon", "Redeemer"}, {"Pulse Rifle", "Railgun"},
	{"Heavy Repeater", "Pulse Gun"}, {"Coil Pistol", "Bio Rifle"},
	{"Bio Gun", "Lightning Gun"}, {"Bullpup", "Assault Rifle"},
	{"Assault Rifle", "Enforcer"},
}

// AttrOdds is how a weapon with a positive level gets an attribute: one
// roll, the first band it falls under (so Energy 15%, Lucky 15%, Poison
// 15%, Vampiric 12%, Keen 12%, and the rest, 31%, plain damage).
var AttrOdds = []struct {
	Attr  Attr
	Below float64
}{{AttrEnergy, 0.15}, {AttrLucky, 0.30}, {AttrPoison, 0.45}, {AttrVampire, 0.57}, {AttrKeen, 0.69}}

// CursedChance is a rarity's chance that its weapon is cursed.
func CursedChance(r Rarity) float64 { return cursedChance[r] }

// LevelRange is a rarity's level range when not cursed.
func LevelRange(r Rarity) (lo, hi int) { return levels[r][0], levels[r][1] }

// cursedChance is each rarity's chance that a weapon is cursed.
var cursedChance = []float64{0.5, 0.15, 0.15, 0.10, 0.08, 0.05, 0, 0, 0, 0}

// levels is each rarity's level range when not cursed.
var levels = [][2]int{{0, 0}, {0, 2}, {1, 2}, {2, 3}, {3, 4}, {4, 5}, {5, 6}, {6, 7}, {8, 9}, {10, 10}}

// Junk is a scratch card: half are cursed, but of the rest one in five is a
// hidden +2 to +4 (10% of all Junk), the others a plain +0.
const (
	JunkJackpot = 0.2
	JunkJackMin = 2
	JunkJackMax = 4
)

// WeaponOptions change a weapon roll.
type WeaponOptions struct {
	NoCurse    bool // weapons crates never hold cursed weapons
	Identified bool
	Tier       int // see Weapon.Tier
}

// GoldRetuneTiers is how many tiers a Gold Upgrade Kit adds to a Weapon of
// Power, never past the boss its wearer is on (the Season 2 review, M4:
// Gold Kits had no use once you wore a Mythic or better, and guns went
// stale with their power-ups locked in).
const GoldRetuneTiers = 10

// Retune is the tier a Gold Upgrade Kit takes a weapon of tier to, for a
// wearer on ladder boss boss (from 1): no higher than that boss, and never
// lower than it was.
func Retune(tier, boss int) int {
	tier = max(1, tier)
	return max(tier, min(tier+GoldRetuneTiers, boss))
}

// MaxSlots is the most power-up slots a weapon can have; Upgrade Kits stop
// there (the user's cap, 11 Dec 2026). A new Ultimate has 15.
const MaxSlots = 20

// RollWeapon makes a weapon of the given rarity. Mythic and better are
// always Weapons of Power, with 5 slots plus one a level.
func RollWeapon(r RNG, rarity Rarity, o WeaponOptions) Item {
	w := &Weapon{Gun: Guns[r.IntN(len(Guns))], Identified: o.Identified, Tier: o.Tier}
	if !o.NoCurse && r.Float64() < cursedChance[rarity] {
		w.Level = -1 - r.IntN(3)
	} else {
		lv := levels[rarity]
		if rarity == Junk && r.Float64() < JunkJackpot {
			lv = [2]int{JunkJackMin, JunkJackMax}
		}
		w.Level = lv[0] + r.IntN(lv[1]-lv[0]+1)
		if w.Level > 0 {
			u := r.Float64()
			for _, a := range AttrOdds {
				if u < a.Below {
					w.Attr = a.Attr
					break
				}
			}
		}
	}
	if rarity >= Mythic {
		w.Power = true
		w.Slots = 5 + w.Level
		for n := UniqueCount(rarity); len(w.Uniques) < n; {
			u := uniqueOrder[r.IntN(len(uniqueOrder))]
			if !slices.Contains(w.Uniques, u) {
				w.Uniques = append(w.Uniques, u)
			}
		}
	}
	return Item{Kind: KindWeapon, Rarity: rarity, Weapon: w}
}

type weighted struct {
	id string
	w  int
}

func pick(r RNG, table []weighted) string {
	total := 0
	for _, t := range table {
		total += t.w
	}
	n := r.IntN(total)
	for _, t := range table {
		if n < t.w {
			return t.id
		}
		n -= t.w
	}
	return table[len(table)-1].id
}

// Weights were x4 on 15 Dec 2026 so the Megas could be a quarter of the
// rarest before them; everything else kept its odds against the rest.
var powerUpTable = []weighted{
	{"damage", 120}, {"poison", 60}, {"lucky", 60}, {"energy", 60},
	{"trophy", 24}, {"vorpal", 24}, {"damage5", 20}, {"poison5", 16}, {"superlucky", 16},
	{"poisonp", 8}, {"poisonpp", 4},
	{"vampire", 40},
	{"echop", 8}, {"superecho", 4}, {"padding", 4},
	// Crits (15 Dec 2026): Crit about as common as Poison; the Megas
	// extremely rare (the user's ask).
	{"crit", 60}, {"critdmg", 32}, {"supercrit", 4}, {"megacrit", 1}, {"megacritdmg", 1},
	{"megavorpal", 1},
	// Review 3 (16 Dec 2026, the user's picks).
	{"megaecho", 1}, {"secondwind", 16}, {"opener", 12}, {"thorns", 24}, {"megalucky", 1},
}

// RarePowerUp says whether a power-up is one of the rarest (weight 4 or
// less in powerUpTable: the Megas, Super Crit, Super Echo, Padding and
// the like). Bots put only these on the Exchange (19 Dec 2026).
func RarePowerUp(thing string) bool {
	for _, t := range powerUpTable {
		if t.id == thing {
			return t.w <= 4
		}
	}
	return false
}

// extraTable is a boss's extra drop, and a lucky find: power-ups mostly,
// then kits, keys and chests.
var extraTable = []weighted{
	{"powerup", 550},
	// Repair Kits halved from 150 (the Season 2 review, T11): Mythic and
	// better are never cursed, and 425 sat unused in bags. Season 3 (R8):
	// Repair Kits 75 -> 20 and Medkits 80 -> 30: 437 of 465 Repair Kits
	// dropped in Season 2 were still in bags, and more Medkits sat in bags
	// than had dropped, so being knocked out cost nothing.
	{"repair", 20}, {"upgrade", 50}, {"gold", 40}, {"medkit", 30},
	{"redkey", 50}, {"orangekey", 60}, {"crowbar", 40},
	{"artchest", 100}, {"pupchest", 60}, {"crate", 40},
	// Loose artefacts, about 1 extra in 30 (14 Dec 2026, the user's ask; Artefact
	// Chests doubled from 5 the same day).
	{"artefact", 40},
	// The Extractor (16 Dec 2026): weights x10 so it can be about as rare as a
	// Mega power-up in an extra (the user).
	{"extractor", 1},
}

// artefactTable is what an Artefact Chest or a loose artefact holds.
var artefactTable = []weighted{
	{"dd", 25}, {"td", 12}, {"qd", 5},
	{"charm", 12}, {"shield", 12}, {"booster", 12},
	{"venom", 8}, {"vedge", 5}, {"midas", 8}, {"echo", 6},
	{"focus", 8}, {"deadeye", 4}, // crits, 15 Dec 2026
	{"analyser", 4}, {"taunt", 8}, {"hourglass", 4}, {"scavenger", 8}, // review 3, 16 Dec 2026
}

// RollArtefact gives a random artefact.
func RollArtefact(r RNG) Item { return thing(pick(r, artefactTable)) }

// ArtefactOdds is the odds of each artefact when one drops.
func ArtefactOdds() []Odds { return oddsOf(artefactTable) }

func thing(id string) Item {
	return Item{Kind: Things[id].Kind, Thing: id}
}

// RollPowerUp gives a random power-up.
func RollPowerUp(r RNG) Item { return thing(pick(r, powerUpTable)) }

// CursedRepairBoost multiplies the Repair Kit's weight in extra drops while
// the player is wearing a cursed weapon: about 2% of extras normally, 7%
// when cursed.
const CursedRepairBoost = 4

// RollExtra gives a power-up, kit, key or chest. Without chests (a lucky find
// without Super Lucky), a chest roll becomes a power-up. A player stuck with
// a cursed weapon is likelier to get a Repair Kit.
func RollExtra(r RNG, chests, cursed bool) Item {
	table := extraTable
	if cursed {
		table = make([]weighted, len(extraTable))
		copy(table, extraTable)
		for i := range table {
			if table[i].id == "repair" {
				table[i].w *= CursedRepairBoost
			}
		}
	}
	id := pick(r, table)
	if id == "powerup" || (!chests && Things[id].Kind == KindChest) {
		return RollPowerUp(r)
	}
	if id == "artefact" {
		return RollArtefact(r)
	}
	return thing(id)
}

// Pet odds: killing your own boss, about 1 in 400 for its pet; a raid kill,
// 1 in 1,000 up to 1 in 200 for doing all the damage. A variant boss
// multiplies them by 1 + 2 x its luck (Void: x2.6).
const (
	PetLadderChance = 0.0025
	PetRaidChance   = 0.001
	PetRaidShare    = 0.004
)

// PetOf is the item for a boss's pet.
func PetOf(d *PetDef) Item {
	return Item{Kind: KindPet, Rarity: Ultimate, Thing: d.ID, Label: d.Name, Note: d.Blurb}
}

// rollPet gives the boss's pet with the given chance, boosted by its variant.
func rollPet(r RNG, boss Boss, chance float64) (Item, bool) {
	if boss.Pet == nil || r.Float64() >= chance*(1+2*boss.Luck) {
		return Item{}, false
	}
	return PetOf(boss.Pet), true
}

// Extra drop odds: a ladder kill always drops one extra, then another at
// LadderExtraMore, another at half that, and so on until a roll misses (16
// Dec 2026, the user; it was a single extra at 35%). A raid kill always
// drops RaidExtrasMin extras, plus one more at RaidThirdChance and another
// at RaidFourthChance, each up by its ...Luck times the drop's luck (15 Dec
// 2026, the user: raid bosses have far more HP, so 2-4 extras, by luck).
const (
	LadderExtraMore  = 0.5
	RaidExtrasMin    = 2
	RaidThirdChance  = 0.25
	RaidThirdLuck    = 0.5
	RaidFourthChance = 0.1
	RaidFourthLuck   = 0.4
)

// RaidRarityBoost makes every rarer tier of a raid weapon this many times
// likelier, on top of luck: at least Superior, Mythic or better 6% with no
// luck and 15% with full luck (15 Dec 2026, the user's ask).
const RaidRarityBoost = 4

// RaidExtras is how many extras a raid kill drops at the given luck.
func RaidExtras(r RNG, luck float64) int {
	luck = math.Max(0, math.Min(1, luck))
	n := RaidExtrasMin
	if r.Float64() < RaidThirdChance+RaidThirdLuck*luck {
		n++
	}
	if r.Float64() < RaidFourthChance+RaidFourthLuck*luck {
		n++
	}
	return n
}

// LadderLuck is the drop luck of killing ladder boss n (from 0): a tenth
// more each boss, full from the eleventh.
func LadderLuck(n int) float64 { return float64(n) / 10 }

// LadderLoot is what killing ladder boss n drops: a weapon, rarer further up
// the ladder (and with Trophy or a variant), often an extra, and very rarely
// the boss's pet.
func LadderLoot(r RNG, n int, trophy float64, boss Boss, cursed bool, extras int) []Item {
	drops := []Item{RollWeapon(r, RollRarity(r, LadderLuck(n)+trophy+boss.Luck), WeaponOptions{Tier: n + 1})}
	drops = append(drops, RollExtra(r, true, cursed))
	for p := LadderExtraMore; p > 0.001 && r.Float64() < p; p /= 2 {
		drops = append(drops, RollExtra(r, true, cursed))
	}
	for range extras { // Plunder, Scavenger
		drops = append(drops, RollExtra(r, true, cursed))
	}
	if pet, ok := rollPet(r, boss, PetLadderChance); ok {
		drops = append(drops, pet)
	}
	return drops
}

// RaidLoot is one player's drops from a raid kill, where share (0..1) is
// their part of the boss's damage: a bigger share, better luck. The weapon's
// tier is the ladder boss the player is on.
func RaidLoot(r RNG, share, trophy float64, boss Boss, cursed bool, tier int) []Item {
	luck := share + trophy + boss.Luck
	drops := []Item{RollWeapon(r, RollRarityBoosted(r, luck, RaidRarityBoost), WeaponOptions{Tier: tier})}
	for range RaidExtras(r, luck) {
		drops = append(drops, RollExtra(r, true, cursed))
	}
	if pet, ok := rollPet(r, boss, PetRaidChance+PetRaidShare*share); ok {
		drops = append(drops, pet)
	}
	return drops
}

// WelcomePack is what a Welcome Pack holds.
var WelcomePack = []string{
	"repair", "repair", "repair", "repair", "repair",
	"medkit", "medkit", "medkit", "medkit", "medkit",
	"artchest", "redkey", "pupchest", "orangekey", "crate", "crowbar",
}

// A Weapons Crate's weapon (Season 2, S9) rolls with the opener's ladder
// luck plus Trophy (at least CrateLuck, a boss 11 kill's), and every rarer
// tier CrateBoost times likelier on top. (Season 1 crates were fixed at
// CrateLuck, so past boss 11 a kill dropped better than a crate.)
const (
	CrateLuck  = 1
	CrateBoost = 2
)

// TieredCrates are the shop's crates that promise a rarity: the weapon rolls
// like a Weapons Crate's, and comes out at least that rare.
var TieredCrates = map[string]Rarity{"crate7": Ancient, "crate8": Legendary, "crate9": Ultimate}

// RichChests flatten the power-up or artefact odds: each thing's weight is
// raised to this power, so rare things gain the most (Rare 0.5: a Mega
// power-up 0.8% -> 4.7% a roll; Epic 0.25: 10%).
var RichChests = map[string]float64{"pupchest2": 0.5, "pupchest3": 0.25, "pupchest4": 0.1, "artchest2": 0.5, "artchest3": 0.25, "artchest4": 0.05}

// pickFlat picks from a table with each weight raised to exp.
func pickFlat(r RNG, table []weighted, exp float64) string {
	total := 0.0
	for _, t := range table {
		total += math.Pow(float64(t.w), exp)
	}
	u := r.Float64() * total
	for _, t := range table {
		w := math.Pow(float64(t.w), exp)
		if u < w {
			return t.id
		}
		u -= w
	}
	return table[len(table)-1].id
}

// FlatOdds is a table's odds with each weight raised to exp, for help.
func FlatOdds(powerUps bool, exp float64) []Odds {
	table := artefactTable
	if powerUps {
		table = powerUpTable
	}
	total := 0.0
	for _, t := range table {
		total += math.Pow(float64(t.w), exp)
	}
	out := make([]Odds, len(table))
	for i, t := range table {
		out[i] = Odds{t.id, math.Pow(float64(t.w), exp) / total}
	}
	return out
}

// OpenChest rolls what a chest holds. A crate's weapon is of the tier given
// (the ladder boss the player is on), rolled with the opener's luck.
func OpenChest(r RNG, chest string, tier int, luck float64) []Item {
	switch chest {
	case "artchest":
		return []Item{RollArtefact(r)}
	case "pupchest":
		return []Item{RollPowerUp(r), RollPowerUp(r), RollPowerUp(r)}
	case "crate":
		rarity := RollRarityBoosted(r, math.Max(CrateLuck, luck), CrateBoost)
		return []Item{RollWeapon(r, rarity, WeaponOptions{NoCurse: true, Identified: true, Tier: tier})}
	case "crate7", "crate8", "crate9":
		rarity := max(TieredCrates[chest], RollRarityBoosted(r, math.Max(CrateLuck, luck), CrateBoost))
		return []Item{RollWeapon(r, rarity, WeaponOptions{NoCurse: true, Identified: true, Tier: tier})}
	case "pupchest2", "pupchest3", "pupchest4":
		e := RichChests[chest]
		return []Item{thing(pickFlat(r, powerUpTable, e)), thing(pickFlat(r, powerUpTable, e)), thing(pickFlat(r, powerUpTable, e))}
	case "artchest2", "artchest3", "artchest4":
		return []Item{thing(pickFlat(r, artefactTable, RichChests[chest]))}
	case "welcome":
		var out []Item
		for _, id := range WelcomePack {
			out = append(out, thing(id))
		}
		return out
	}
	return nil
}

// rarityCoins is what a weapon of each rarity sells for: Wikidle's coins
// per tier.
var rarityCoins = []int64{1, 10, 20, 35, 50, 100, 200, 500, 1000, 5000}

// thingCoins is what a power-up, kit, key, chest or artefact sells for.
var thingCoins = map[string]int64{
	"damage": 15, "poison": 15, "lucky": 15, "energy": 15,
	"trophy": 40, "vampire": 20, "damage5": 60, "poison5": 60, "superlucky": 60, "vorpal": 60,
	"poisonp": 120, "poisonpp": 250, "echop": 120, "superecho": 250, "padding": 250,
	"crit": 15, "critdmg": 25, "supercrit": 250, "megacrit": 1000, "megacritdmg": 1000, "megavorpal": 1000,
	"repair": 25, "upgrade": 40, "gold": 100, "medkit": 20,
	"redkey": 20, "orangekey": 20, "crowbar": 20,
	"artchest": 30, "pupchest": 30, "crate": 30, "welcome": 50,
	"crate7": 500, "crate8": 1000, "crate9": 5000,
	"pupchest2": 100, "pupchest3": 250, "artchest2": 100, "artchest3": 250,
	"pupchest4": 500, "artchest4": 500,
	"dd": 50, "td": 100, "qd": 150,
	"charm": 40, "shield": 40, "booster": 30, "venom": 60, "vedge": 100, "midas": 50, "echo": 60,
	"focus": 50, "deadeye": 150,
	"megaecho": 1000, "secondwind": 60, "opener": 60, "thorns": 40, "megalucky": 1000,
	"analyser": 100, "taunt": 40, "hourglass": 80, "scavenger": 40, "extractor": 500,
}

// PowerUpCoins is what each power-up slotted into a weapon adds to its price.
const PowerUpCoins = 10

// UnknownSellShare is the share of its price an unidentified weapon sells for
// (18 Dec 2026, the user: a quarter off): try it on first for the full price.
const UnknownSellShare = 0.75

// SellValue is what an item sells for in slopcoin, or 0 if it can't be sold
// (pets are keepsakes).
func SellValue(it Item) int64 {
	switch it.Kind {
	case KindWeapon:
		if it.Rarity < Junk || it.Rarity > Ultimate {
			return 1
		}
		v := rarityCoins[it.Rarity]
		if it.Weapon != nil {
			v += PowerUpCoins * int64(len(it.Weapon.PowerUps))
			if !it.Weapon.Identified {
				v = max(1, int64(float64(v)*UnknownSellShare))
			}
		}
		return v
	case KindPet:
		return 0
	}
	return thingCoins[it.Thing]
}

// Odds is one outcome's chance, for the help page.
type Odds struct {
	ID string
	P  float64
}

func oddsOf(table []weighted) []Odds {
	total := 0
	for _, t := range table {
		total += t.w
	}
	out := make([]Odds, len(table))
	for i, t := range table {
		out[i] = Odds{t.id, float64(t.w) / float64(total)}
	}
	return out
}

// ExtraOdds is the extra-drop table's odds ("powerup" is a random power-up,
// see PowerUpOdds), with Repair Kits boosted when cursed.
func ExtraOdds(cursed bool) []Odds {
	table := extraTable
	if cursed {
		table = slices.Clone(extraTable)
		for i := range table {
			if table[i].id == "repair" {
				table[i].w *= CursedRepairBoost
			}
		}
	}
	return oddsOf(table)
}

// PowerUpOdds is the odds of each power-up when one drops.
func PowerUpOdds() []Odds { return oddsOf(powerUpTable) }

// ThingCoins is what a power-up, kit, key, chest or artefact sells for.
func ThingCoins(id string) int64 { return thingCoins[id] }

// RarityCoins is what a weapon of a rarity sells for (plus PowerUpCoins
// for each slotted power-up).
func RarityCoins(r Rarity) int64 { return rarityCoins[r] }

// The Melting Pot (Season 3, 20 Dec 2026, the user's design; it replaces the
// Forge). Power-ups (or, in the second pot, artefacts) from the bag go in for
// points by how rare they are; Melt empties the pot into the best chest its
// points reach. Anything short of the next chest is lost.

// PotTier is a chest the Melting Pot can make.
type PotTier struct {
	Points int    `json:"points"` // the least a pot needs
	Chest  string `json:"chest"`  // a Things id
	Key    string `json:"key,omitempty"`
	Name   string `json:"name"`
}

// PowerUpPot and ArtefactPot are the pots' chests, cheapest first. The
// cheapest is the ordinary chest with its key.
var (
	PowerUpPot = []PotTier{
		{20, "pupchest", "orangekey", "Power-up Chest"},
		{50, "pupchest2", "", "Rare Power-up Chest"},
		{120, "pupchest3", "", "Epic Power-up Chest"},
		{300, "pupchest4", "", "Legendary Power-up Chest"},
	}
	ArtefactPot = []PotTier{
		{20, "artchest", "redkey", "Artefact Chest"},
		{50, "artchest2", "", "Rare Artefact Chest"},
		{120, "artchest3", "", "Epic Artefact Chest"},
		{300, "artchest4", "", "Legendary Artefact Chest"},
	}
)

// PotPoints is what a power-up or artefact is worth in the Melting Pot, by
// its weight in the drop table: power-ups 1 (common), 3, 8, 25, 100 (the
// Megas); artefacts 10, 25, 60 (they drop far less often). 0: not potable.
func PotPoints(id string) int {
	for _, t := range powerUpTable {
		if t.id == id {
			switch {
			case t.w >= 40:
				return 1
			case t.w >= 16:
				return 3
			case t.w >= 8:
				return 8
			case t.w >= 2:
				return 25
			default:
				return 100
			}
		}
	}
	for _, t := range artefactTable {
		if t.id == id {
			switch {
			case t.w >= 20:
				return 10
			case t.w >= 8:
				return 25
			default:
				return 60
			}
		}
	}
	return 0
}

// PotTierFor is the best chest a pot of points makes, or false below the
// cheapest.
func PotTierFor(tiers []PotTier, points int) (PotTier, bool) {
	var best PotTier
	ok := false
	for _, t := range tiers {
		if points >= t.Points {
			best, ok = t, true
		}
	}
	return best, ok
}

// RareArtefact says whether an artefact is one of the rare ones (weight 5 or
// less: Quad Damage, Vorpal Edge, Deadeye, Analyser, Hourglass).
func RareArtefact(thing string) bool {
	for _, t := range artefactTable {
		if t.id == thing {
			return t.w <= 5
		}
	}
	return false
}
