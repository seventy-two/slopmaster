package game

import (
	"fmt"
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
	// NoPot: a weapon from the weapon pot's crates (or such a crate). It can't
	// go back in: with ladder luck, three cheap crates would refill the pot.
	NoPot bool `json:"no_pot,omitempty"`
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
			return []string{"Unidentified: wear it to find out what it is. It might be cursed."}
		}
		// Every weapon's level is damage; an attribute adds its own bonus on
		// top (15 Dec 2026, the user: attributes alone were usually worthless).
		out := []string{fmt.Sprintf("%+d%% damage", levelDamage(w.Level))}
		switch w.Attr {
		case AttrEnergy:
			out = append(out, fmt.Sprintf("+%d adrenaline bar", EnergyBarPerLevel*w.Level),
				fmt.Sprintf("%+.1f%% chance a message finds an artefact", 0.5*float64(w.Level)))
		case AttrLucky:
			out = append(out, fmt.Sprintf("%+.1f%% chance a message finds something", 0.5*float64(w.Level)))
		case AttrPoison:
			out = append(out, fmt.Sprintf("%d%% of each hit again as poison", 5*w.Level))
		case AttrVampire:
			out = append(out, fmt.Sprintf("Heals %d%% of your level's HP for each tenth of the raid boss you take off", VampirePerLevel*w.Level))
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
		return append(out, "Just for show. Only its own boss drops it, and hardly ever.")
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
	"damage":  {Kind: KindPowerUp, Name: "Damage", Desc: "Adds 10% of your gun's damage. Up to 10 on a weapon.", Color: "#b03ad8", Cap: 10},
	"damage5": {Kind: KindPowerUp, Name: "Super Damage", Desc: "Adds 50% of your gun's damage. One per weapon.", Color: "#d83a6a", Cap: 1},
	"poison":  {Kind: KindPowerUp, Name: "Poison", Desc: "10% of each hit again as poison over 2 minutes. Up to 5.", Color: "#5fbf3a", Cap: 5},
	"poison5": {Kind: KindPowerUp, Name: "Super Poison", Desc: "30% of each hit again as poison over 2 minutes. One per weapon.", Color: "#3a9f2a", Cap: 1},
	// Added 11 Dec 2026 (the user's ask): rarer, stronger poison.
	"poisonp":    {Kind: KindPowerUp, Name: "Poison+", Desc: "50% of each hit again as poison over 2 minutes. One per weapon.", Color: "#22b39a", Cap: 1},
	"poisonpp":   {Kind: KindPowerUp, Name: "Poison++", Desc: "80% of each hit again as poison over 2 minutes. One per weapon.", Color: "#9b4ad8", Cap: 1},
	"vorpal":     {Kind: KindPowerUp, Name: "Vorpal", Desc: "1 message in 200 kills your boss and the next one (past the wall, just yours) and takes a quarter off the raid boss. After 200 messages without one it gets stronger: double at 400, and so on. One per weapon.", Color: "#9aa3b5", Cap: 1},
	"lucky":      {Kind: KindPowerUp, Name: "Lucky", Desc: "+1% chance a message finds something. Up to 3.", Color: "#f08a24", Cap: 3},
	"superlucky": {Kind: KindPowerUp, Name: "Super Lucky", Desc: "+3% chance a message finds something, and it can be a chest. One per weapon.", Color: "#ffb347", Cap: 1},
	"energy":     {Kind: KindPowerUp, Name: "Energy", Desc: "Your adrenaline bar holds 20 more, and +1% chance a message finds an artefact. Up to 5.", Color: "#c0c6d0", Cap: 5},
	"trophy":     {Kind: KindPowerUp, Name: "Trophy", Desc: "+25% drop luck on boss kills and Weapons Crates. One per weapon.", Color: "#e8c547", Cap: 1},
	"vampire":    {Kind: KindPowerUp, Name: "Vampire", Desc: "Heals 20% of your level's HP for each tenth of the raid boss you take off. Up to 4.", Color: "#c8283c", Cap: 4},
	// Very rare, added 14 Dec 2026 (the user's designs).
	"echop":     {Kind: KindPowerUp, Name: "Echo", Desc: "+15% chance a message echoes for 1-100% of its damage. An echo can echo again. Up to 3.", Color: "#5fd3ff", Cap: 3},
	"superecho": {Kind: KindPowerUp, Name: "Super Echo", Desc: "+40% chance a message echoes for 1-100% of its damage. An echo can echo again. One per weapon.", Color: "#7c5cff", Cap: 1},
	"padding":   {Kind: KindPowerUp, Name: "Padding", Desc: "Every message counts as at least 20 characters. One per weapon.", Color: "#e88fc0", Cap: 1},
	// Crits, added 15 Dec 2026 (the user's ask; the Megas are the user's).
	"crit":      {Kind: KindPowerUp, Name: "Crit", Desc: "+4% crit chance. Up to 5.", Color: "#ff5a3c", Cap: 5},
	"critdmg":   {Kind: KindPowerUp, Name: "Crit Damage", Desc: "+50% crit damage. Up to 4.", Color: "#ff8f3c", Cap: 4},
	"supercrit": {Kind: KindPowerUp, Name: "Super Crit", Desc: "+15% crit chance and +100% crit damage. One per weapon.", Color: "#ff3c8f", Cap: 1},
	"megacrit":  {Kind: KindPowerUp, Name: "Mega Crit", Desc: "+30% crit chance and +50% crit damage. One per weapon.", Color: "#ff2a2a", Cap: 1},
	// Mega Vorpal (15 Dec 2026, the user's design): extremely rare.
	"megavorpal":  {Kind: KindPowerUp, Name: "Mega Vorpal", Desc: "1 message in 300 kills 6 of your bosses (2 past the wall) and takes half off the raid boss. After 300 messages without one it gets stronger: double at 600, and so on. One per weapon.", Color: "#e0d0ff", Cap: 1},
	"megacritdmg": {Kind: KindPowerUp, Name: "Mega Crit Damage", Desc: "+300% crit damage. One per weapon.", Color: "#ffd23c", Cap: 1},
	// 16 Dec 2026, from review 3 (the user's picks).
	"megaecho":   {Kind: KindPowerUp, Name: "Mega Echo", Desc: "Your echoes always do the full hit, not 1-100% of it. One per weapon.", Color: "#9fe8ff", Cap: 1},
	"secondwind": {Kind: KindPowerUp, Name: "Second Wind", Desc: "If a raid attack or rage would knock you out, you stay up on 1 HP. Works once, until you kill one of your own bosses. One per weapon.", Color: "#7fe0a0", Cap: 1},
	"opener":     {Kind: KindPowerUp, Name: "Opener", Desc: "Your first message after 10 minutes without one does triple damage. One per weapon.", Color: "#ffe08a", Cap: 1},
	"thorns":     {Kind: KindPowerUp, Name: "Thorns", Desc: "When a raid attack hits you, or your Shield, the raid boss and your own boss each take 500 characters' worth of your damage. Up to 3.", Color: "#8a9a3c", Cap: 3},
	"megalucky":  {Kind: KindPowerUp, Name: "Mega Lucky", Desc: "Every lucky find comes with a second one. One per weapon.", Color: "#ffcf3c", Cap: 1},

	// Kits: used on the weapon you're wearing.
	"repair":  {Kind: KindKit, Name: "Repair Kit", Desc: "Lifts the curse from the weapon you're wearing (it becomes +0)."},
	"upgrade": {Kind: KindKit, Name: "Upgrade Kit", Desc: "+1 power-up slot on the Weapon of Power you're wearing, up to 20."},
	"gold":    {Kind: KindKit, Name: "Gold Upgrade Kit", Desc: "Turns the weapon you're wearing (+0 or better) into a Weapon of Power. On a Weapon of Power it raises its tier by 10, never past the boss you're on."},
	"medkit":  {Kind: KindKit, Name: "Medkit", Desc: "Heals you to full HP, even when you're knocked out. To revive a friend, use the button by their name in the Players list."},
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
	"pupchest2": {Kind: KindChest, Name: "Rare Power-up Chest", Desc: "Three power-ups, with a better chance of rare ones. No key needed."},
	"pupchest3": {Kind: KindChest, Name: "Epic Power-up Chest", Desc: "Three power-ups, with a much better chance of rare ones. No key needed."},
	"artchest2": {Kind: KindChest, Name: "Rare Artefact Chest", Desc: "An artefact, with a better chance of a rare one. No key needed."},
	"artchest3": {Kind: KindChest, Name: "Epic Artefact Chest", Desc: "An artefact, with a much better chance of a rare one. No key needed."},
	// The Melting Pot's best (Season 3, 20 Dec 2026): made only there.
	"pupchest4": {Kind: KindChest, Name: "Legendary Power-up Chest", Desc: "Three power-ups, with the best chance of rare ones. Only from the Melting Pot. No key needed."},
	"artchest4": {Kind: KindChest, Name: "Legendary Artefact Chest", Desc: "An artefact, with the best chance of a rare one. Only from the Melting Pot. No key needed."},
	// The Welcome Pack (15 Dec 2026, the user's gift to every player): no key.
	"welcome": {Kind: KindChest, Name: "Welcome Pack", Desc: "5 Repair Kits, 5 Medkits, and an Artefact Chest, Power-up Chest and Weapons Crate with their keys. No key needed."},

	// Artefacts: spend adrenaline for a boost. More added 14 Dec 2026 (the
	// user's picks; Echo is the user's own design).
	"dd":      {Kind: KindArtefact, Name: "Double Damage", Desc: "Holds 50 adrenaline while it runs: double damage for an hour.", Cost: 50, Boost: 2, Effect: EffectDamage},
	"td":      {Kind: KindArtefact, Name: "Triple Damage", Desc: "Holds 100 adrenaline while it runs: triple damage for an hour.", Cost: 100, Boost: 3, Effect: EffectDamage},
	"qd":      {Kind: KindArtefact, Name: "Quad Damage", Desc: "Holds 150 adrenaline while it runs: quadruple damage for an hour.", Cost: 150, Boost: 4, Effect: EffectDamage},
	"charm":   {Kind: KindArtefact, Name: "Lucky Charm", Desc: "Holds 40 adrenaline while it runs: for an hour, three times the chance of a lucky find. You need Lucky on your gun for it to do anything.", Cost: 40, Effect: EffectLuck},
	"shield":  {Kind: KindArtefact, Name: "Shield", Desc: "Holds 60 adrenaline while it runs: blocks every raid boss attack and rage on you for an hour.", Cost: 60, Effect: EffectShield}, // 40 until the Season 2 review (T10)
	"booster": {Kind: KindArtefact, Name: "Booster", Desc: "Holds 30 adrenaline while it runs: back to full HP, then three times the healing for an hour.", Cost: 30, Effect: EffectRegen},
	"venom":   {Kind: KindArtefact, Name: "Venom", Desc: "Holds 60 adrenaline while it runs: your poison does double damage for an hour.", Cost: 60, Effect: EffectVenom},
	"vedge":   {Kind: KindArtefact, Name: "Vorpal Edge", Desc: "Holds 100 adrenaline while it runs: for an hour, each message has an extra 2% chance of a Vorpal. You don't need the power-up.", Cost: 100, Effect: EffectVorpal},
	"midas":   {Kind: KindArtefact, Name: "Midas Charm", Desc: "Holds 50 adrenaline while it runs: for an hour, every character that counts pays 1 slopcoin.", Cost: 50, Effect: EffectMidas},
	"echo":    {Kind: KindArtefact, Name: "Echo", Desc: "Holds 60 adrenaline while it runs: for an hour, each message has a 50% chance to echo for 1-100% of its damage. An echo can echo again.", Cost: 60, Effect: EffectEcho},
	// Crit artefacts, 15 Dec 2026.
	"focus":   {Kind: KindArtefact, Name: "Focus", Desc: "Holds 50 adrenaline while it runs: four times your crit chance for an hour.", Cost: 50, Effect: EffectFocus},
	"deadeye": {Kind: KindArtefact, Name: "Deadeye", Desc: "Holds 150 adrenaline while it runs: for an hour, every message crits, with +100% crit damage.", Cost: 150, Effect: EffectDeadeye},
	// 16 Dec 2026, from review 3 (the user's picks).
	"analyser":  {Kind: KindArtefact, Name: "Analyser", Desc: "Holds 100 adrenaline while it runs: for an hour, every boss is weak to poison, crits, echoes and Vorpal, and resists nothing. Always double, even with Weakspot.", Cost: 100, Effect: EffectAnalyse},
	"taunt":     {Kind: KindArtefact, Name: "Taunt", Desc: "Holds 40 adrenaline while it runs: for an hour, you take every raid attack and rage for everyone. Attacks hit you half as hard.", Cost: 40, Effect: EffectTaunt},
	"hourglass": {Kind: KindArtefact, Name: "Hourglass", Desc: "Holds 80 adrenaline while it runs: everything you have running lasts 30 more minutes.", Cost: 80, Effect: EffectHourglass},
	"scavenger": {Kind: KindArtefact, Name: "Scavenger", Desc: "Holds 40 adrenaline while it runs: for an hour, each of your own boss kills drops one more extra.", Cost: 40, Effect: EffectScavenge},
}
