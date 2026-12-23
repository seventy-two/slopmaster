package wiki

import (
	"fmt"
	"maps"
	"math"
	"sync"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/help"
	"github.com/seventy-two/slopmaster/internal/ingest"
)

// Bits are the live pieces a page can use, so its numbers follow the game:
// {{name}} is a value, {{table name}} one of Help's tables or lists, and
// {{icon id}}, {{item id}} and {{cards id id}} are things from the game.
type Bits struct {
	Values map[string]string     `json:"values"`
	Tables map[string]help.Block `json:"tables"`
	Items  map[string]Item       `json:"items"`
}

// Item is a thing as pages show it: its sprite goes by its ID.
type Item struct {
	Name string    `json:"name"`
	Desc string    `json:"desc"`
	Kind game.Kind `json:"kind"`
}

// tables are Help's tables and lists by the names pages use: the section, and
// which of its blocks of that kind (from 0). They're looked up by place, so
// TestTables checks each still holds what its name says.
var tables = map[string]struct {
	section, kind string
	n             int
}{
	"attributes":        {"weapons", "table", 0},
	"special effects":   {"power", "list", 0},
	"power-ups":         {"power", "table", 0},
	"vorpals":           {"power", "table", 1},
	"artefacts":         {"artefacts", "table", 0},
	"ladder":            {"bosses", "table", 0},
	"variants":          {"bosses", "table", 1},
	"raid endings":      {"raid", "table", 0},
	"mutators":          {"raid", "list", 2},
	"rarities":          {"drops", "table", 0},
	"extras":            {"drops", "table", 1},
	"weapon prices":     {"coins", "table", 0},
	"shop":              {"coins", "table", 1},
	"melting pot":       {"pot", "table", 0},
	"weapon pot points": {"pot", "table", 1},
	"grid nodes":        {"slop-grid", "table", 0},
	"grid abilities":    {"slop-grid", "table", 1},
}

// AllBits is every live piece. The rules don't change while the game runs,
// so it's worked out once.
var AllBits = sync.OnceValue(func() Bits {
	b := Bits{Values: map[string]string{}, Tables: map[string]help.Block{}, Items: map[string]Item{}}
	for name, t := range tables {
		n := 0
		for _, s := range help.Help() {
			if s.ID != t.section {
				continue
			}
			for _, bl := range s.Blocks {
				if bl.Kind != t.kind {
					continue
				}
				if n == t.n {
					b.Tables[name] = bl
				}
				n++
			}
		}
	}
	classes := help.Block{Kind: "list"}
	for _, c := range game.GridStarts {
		classes.Items = append(classes.Items, c.Name+": "+c.Text)
	}
	b.Tables["classes"] = classes
	for id, t := range game.Things {
		b.Items[id] = Item{t.Name, t.Desc, t.Kind}
		if p := game.Price(id); p > 0 {
			b.Values["price "+id] = help.Commas(p)
		}
		if p := game.ThingCoins(id); p > 0 {
			b.Values["sells "+id] = help.Commas(p)
		}
		if p := game.PotPoints(id); p > 0 {
			b.Values["points "+id] = fmt.Sprint(p)
		}
	}
	maps.Copy(b.Values, values())
	return b
})

func values() map[string]string {
	n := func(v int64) string { return help.Commas(v) }
	in := func(chance float64) string { return "1 in " + n(int64(math.Round(1/chance))) }
	x := func(v float64) string { return fmt.Sprintf("%.3g×", v) }
	v := map[string]string{
		// Messages
		"longest message":       n(ingest.MaxMessageChars),
		"most lines":            n(ingest.MaxLines),
		"full characters":       n(ingest.SoftChars),
		"longest counts as":     n(int64(ingest.Softened(ingest.MaxMessageChars))),
		"link characters":       n(ingest.MediaChars),
		"repeat minutes":        n(int64(ingest.RepeatWindow.Minutes())),
		"messages a minute":     n(ingest.FloodMinute),
		"messages in ten":       n(ingest.FloodTen),
		"voice an hour":         n(ingest.VoicePerHour),
		"raid minimum":          "1/" + n(game.MinHitChars),
		"crit chance":           fmt.Sprintf("%d%%", game.BaseCrit),
		"crit damage":           x(float64(game.BaseCritDamage) / 100),
		"most echoes":           n(game.EchoMax),
		"highest echo chance":   help.Pct(game.EchoChanceMax),
		"opener minutes":        n(game.OpenerGapSecs / 60),
		"thorns characters":     n(game.ThornsChars),
		"padding characters":    n(game.PaddingChars),
		"damage a weapon level": fmt.Sprintf("%d%%", game.DamagePerLevel),
		"damage a tier":         help.Pct(game.TierStep - 1),
		"tiers to double":       n(int64(math.Round(math.Log(2) / math.Log(game.TierStep)))),
		"damage a player level": help.Pct(game.DamagePerPlayerLevel),
		"curse a level":         fmt.Sprintf("%d%%", game.CursePerLevel),
		// Vorpals
		"vorpal odds":        in(game.VorpalChance),
		"mega vorpal odds":   in(game.MegaVorpalChance),
		"echo vorpal odds":   in(game.VorpalChance * game.EchoVorpalShare),
		"vorpal raid":        fmt.Sprintf("%d%%", game.VorpalRaidPct),
		"mega vorpal raid":   fmt.Sprintf("%d%%", game.MegaVorpalRaidPct),
		"vorpal dry":         n(game.VorpalDryFull),
		"vorpal dry double":  n(2 * game.VorpalDryFull),
		"mega vorpal dry":    n(game.MegaVorpalDryFull),
		"mega vorpal double": n(2 * game.MegaVorpalDryFull),
		"vorpal weak odds":   in(game.VorpalChance * game.WeakMult),
		"vorpal resist odds": in(game.VorpalChance * game.ResistMult),
		"vorpal edge odds":   help.Pct(game.VorpalChance + game.VorpalEdgeChance),
		"thunderclap raid":   fmt.Sprintf("%d%%", game.ThunderPct),
		"weakness":           x(game.WeakMult),
		"weakspot":           x(game.WeakspotMult),
		// Raid bosses
		"first raid hp":     n(game.RaidBaseHP),
		"raid gap seconds":  n(game.RaidArrivalSecs),
		"tires from":        n(game.TireFrom / 3600),
		"tires to":          n(game.TireTo / 3600),
		"chat gap minutes":  n(game.ChatGapSecs / 60),
		"killed share":      help.Pct(game.KilledShare),
		"wounded share":     help.Pct(game.WoundedShare),
		"rally each":        help.Pct(game.RallyPerPlayer),
		"rally most":        help.Pct(game.RallyMax),
		"overheat share":    help.Pct(game.OverheatShare),
		"overheat minutes":  n(game.OverheatSecs / 60),
		"mutator chance":    help.Pct(game.MutatorChance),
		"raid target hours": fmt.Sprintf("%g", game.RaidTargetHours),
		// Health and levels
		"hp at level 1":      n(game.BaseHP),
		"hp a level":         n(game.HPPerLevel),
		"heal hours":         n(game.RegenSeconds / 3600),
		"knockout hours":     n(game.KnockoutSeconds / 3600),
		"attack every":       fmt.Sprintf("%d%%", game.AttackEvery),
		"first attack":       help.Pct(game.SweepShare(1, game.Normal, 99)),
		"last attack":        help.Pct(game.SweepShare(9, game.Normal, 99)),
		"attack step":        help.Pct(game.SweepStep),
		"biggest attack":     help.Pct(game.SweepMax),
		"rage chance":        help.Pct(game.RageChance),
		"xp a level":         n(game.XPPerLevel),
		"raid xp":            n(game.RaidKillXP),
		"top three xp":       n(game.TopBonusXP),
		"quick kill minutes": n(game.FastKillSecs / 60),
		// The ladder
		"wall start":   n(int64(game.WallStart)),
		"wall a raid":  n(int64(game.WallPerRaid)),
		"wall wounded": n(int64(game.Wounded.WallMove())),
		"ladder step":  help.Pct(game.LadderRate - 1),
		"wall step":    help.Pct(game.WallRate - 1),
		// Loot
		"raid rarity boost":     fmt.Sprintf("%d×", game.RaidRarityBoost),
		"crate boost":           fmt.Sprintf("%d×", game.CrateBoost),
		"second extra":          help.Pct(game.LadderExtraMore),
		"third extra":           help.Pct(game.LadderExtraMore / 2),
		"pet odds":              in(game.PetLadderChance),
		"unidentified discount": help.Pct(1 - game.UnknownSellShare),
		"coins a power-up":      n(game.PowerUpCoins),
		"deal times":            n(game.DealMult),
		"personal job reward":   game.PersonalRewardsText(),
		"group job reward":      game.GroupReward.Describe(),
		"weapon pot makes":      n(int64(game.PotMakes(game.KindWeapon))),
		"exchange listings":     n(int64(game.MaxListings)),
		"discord every":         n(int64(game.RaidPostEvery)),
		// Artefacts and the Grid
		"adrenaline":         n(game.MaxAdrenaline),
		"energy bar":         n(game.MaxAdrenaline * game.EnergyBarPowerUp / 100),
		"energy weapon bar":  n(game.MaxAdrenaline * game.EnergyBarPerLevel / 100),
		"hourglass minutes":  n(game.HourglassSeconds / 60),
		"grid reset":         n(game.GridResetPrice),
		"mega sphere chance": help.Pct(game.MegaSphereChance),
		"season":             fmt.Sprint(game.Season),
	}
	// The damage page's worked example: a level 20 player, a +7 gun of tier
	// 40 with four Damage in it, and a 40-character message.
	const chars, level, plus, tier, damages = 40, 20, 7, 40, 4
	lv, ti := game.LevelMult(level), game.TierMult(tier)
	gun, pu := 1+float64(plus*game.DamagePerLevel)/100, 1+float64(damages*game.DamagePowerUp)/100
	dpc := lv * ti * gun * pu
	v["example level"], v["example tier"], v["example gun"], v["example power-ups"] = x(lv), x(ti), x(gun), x(pu)
	v["example dpc"], v["example hit"], v["example crit"] = fmt.Sprintf("%.1f", dpc), n(int64(chars*dpc)), n(int64(chars*dpc)*game.BaseCritDamage/100)
	// What crits add on average: 1 + chance x (damage - 1).
	crits := func(crit, dmg int) string {
		c, d := float64(game.BaseCrit+crit)/100, float64(game.BaseCritDamage+dmg)/100
		return x(1 + c*(d-1))
	}
	everyone := 1 + game.BaseCrit/100.0*(game.BaseCritDamage/100.0-1)
	v["nine damage"] = x(everyone * (1 + 9*game.DamagePowerUp/100.0))
	v["five damage four poison"] = x(everyone * (1 + 5*game.DamagePowerUp/100.0) * 1.4)
	v["nine crits"] = crits(5*game.CritPowerUp, 200)
	return v
}
