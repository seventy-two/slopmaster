package game

import "math"

// GunMult is a loadout's damage multiplier from the weapon itself: its level
// and attribute (DamagePct, a cursed weapon never below 10%), times its
// Damage power-ups (PowerDamagePct), times the Slop Grid's.
func (lo Loadout) GunMult() float64 {
	return float64(max(10, 100+lo.DamagePct)) / 100 * (1 + float64(lo.PowerDamagePct)/100) * (1 + lo.Grid.Damage/100)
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
	return math.Max(MaxAdrenaline, MaxAdrenaline*(1+float64(lo.EnergyPct)/100)) + lo.Grid.Bar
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
	// Grid is the player's Slop Grid (WithGrid).
	Grid Grid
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
			lo.PoisonPct += 30
		case "poisonp":
			lo.PoisonPct += 50
		case "poisonpp":
			lo.PoisonPct += 80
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
			lo.EchoPct += 15
		case "superecho":
			lo.EchoPct += 40
		case "padding":
			lo.MinChars = PaddingChars
		case "crit":
			lo.CritPct += CritPowerUp
		case "critdmg":
			lo.CritDmgPct += 50
		case "supercrit":
			lo.CritPct += 15
			lo.CritDmgPct += 100
		case "megacrit":
			lo.CritPct += 30
			lo.CritDmgPct += 50
		case "megacritdmg":
			lo.CritDmgPct += 300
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
	// DeadeyeCritDmg is Deadeye's +% crit damage (24 Dec 2026: on a crit gun
	// it did exactly what Focus does, for three times the adrenaline).
	DeadeyeCritDmg = 100
	KeenPerLevel   = 2 // Keen: +% crit chance a level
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

// EchoVorpalShare is an echo's chance of a Vorpal, as a share of the
// message's own (23 Dec 2026, the user: a small one).
const EchoVorpalShare = 0.1

// Vorpal kills VorpalKills of your own bosses outright (the one you're on and
// the next; past the wall VorpalKillsPastWall, 18 Dec 2026, the user) and
// takes VorpalRaidPct of the raid boss wherever you are (the Season 2
// review, T2: it was an eighth past the wall, where everyone always is).
const (
	VorpalKills         = 2
	VorpalKillsPastWall = 1
	VorpalRaidPct       = 25
)

// The dry streaks (messages since the last one) at which a Vorpal and a Mega
// Vorpal are their plain selves: the average wait. Past it, they grow.
const (
	VorpalDryFull     = 200
	MegaVorpalDryFull = 300
)

// VorpalMult is what the two bosses' weaknesses and resistances (raid, own:
// each a Mult) do to the one chance of a Vorpal, which hits both (22 Dec
// 2026, the user: a Vorpal used to land on either alone). A weakness and a
// resistance multiply, so x3 and x0.5 are x1.5. The same on both counts
// once: x3 twice would be x9, and Analyser gives you that at will.
func VorpalMult(raid, own float64) float64 {
	return max(1, raid, own) * min(1, raid, own)
}

// VorpalPower is how strong a Vorpal (or Mega Vorpal) is after dry messages
// without one: 1 up to the average wait, then in step with it and no upper
// limit (a Vorpal at 400 is 2, a Mega at 600; 22 Dec 2026, the user).
func VorpalPower(mega bool, dry int64) float64 {
	if mega {
		return max(1, float64(dry)/MegaVorpalDryFull)
	}
	return max(1, float64(dry)/VorpalDryFull)
}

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
