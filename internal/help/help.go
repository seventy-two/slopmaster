package help

import (
	"fmt"
	"math"
	"strings"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
)

// The help page (11 Dec 2026, the user's ask): how the game works and every
// drop rate, built from the game's own numbers so it can't go stale.

// Block is a paragraph, a list or a table.
type Block struct {
	Kind  string     `json:"kind"` // p, list or table
	Text  string     `json:"text,omitempty"`
	Items []string   `json:"items,omitempty"`
	Cols  []string   `json:"cols,omitempty"`
	Rows  [][]string `json:"rows,omitempty"`
	// Colors colours a table row's first cell (rarities: a CSS colour,
	// usually the theme's var(--rN)), "" for none.
	Colors []string `json:"colors,omitempty"`
}

// Section is a titled part of the help page.
type Section struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Blocks []Block `json:"blocks"`
}

func P(format string, a ...any) Block {
	return Block{Kind: "p", Text: fmt.Sprintf(format, a...)}
}

func List(items ...string) Block { return Block{Kind: "list", Items: items} }

func Table(cols []string, rows [][]string) Block {
	return Block{Kind: "table", Cols: cols, Rows: rows}
}

func thingName(id string) string {
	if id == "powerup" {
		return "A power-up (see below)"
	}
	if id == "artefact" {
		return "An artefact (see below)"
	}
	return game.Things[id].Name
}

// Help is the whole help page.
func Help() []Section {
	return []Section{helpBasics(), helpWeapons(), helpBosses(), helpGrid(), helpDrops(), helpCoins(), helpExchange()}
}

func helpExchange() Section {
	hours := make([]string, len(game.ListingHours))
	for i, h := range game.ListingHours {
		hours[i] = fmt.Sprint(h)
	}
	return Section{ID: "exchange", Title: "The Slop Exchange", Blocks: []Block{
		P("Players sell power-ups to each other for slopcoin, at a price the seller sets. Press Sell on a power-up in your bag and choose Put it on the Exchange. Weapons can't go on the Exchange."),
		List(
			fmt.Sprintf("Listing: set a price and a length (%s hours). The power-up leaves your bag while it's for sale. Up to %d listings at once.", strings.Join(hours, ", "), game.MaxListings),
			"Buying: pay the price and it's yours at once, in your bag. The seller gets the slopcoin straight away. There's no fee.",
			"Taking it back: the seller can take a listing down at any time. Unsold at the end, it comes back to their bag by itself.",
			"Bots put only the rarest power-ups up for sale (the Megas, Super Crit, Super Echo, Padding and the like), at five times the game's price, halved each time one comes back unsold.",
		),
	}}
}

func helpBasics() Section {
	return Section{ID: "basics", Title: "How it works", Blocks: []Block{
		P("Every message you send on the server hits two bosses at once: the raid boss everyone shares, and your own boss on your personal ladder. A message does one damage per character, times your weapon's DPC."),
		List(
			fmt.Sprintf("Links, uploads (images, video, files) and stickers count as %d characters each. Mentions and custom emoji count for nothing, and runs of spaces count as one. Spam counts for little: text repeated over and over (\"aaaaaa\", \"hahahahaha\", \"!!!!!!\") counts only its first three copies.", ingest.MediaChars),
			fmt.Sprintf("Spam messages do nothing at all, with no chance of loot or a Vorpal: a message that's only a number, the same message again within %d minutes, and anything past %d messages in a minute or %d in ten (it starts counting again once you slow down).", int(ingest.RepeatWindow.Minutes()), ingest.FloodMinute, ingest.FloodTen),
			fmt.Sprintf("Characters past the first %d in a message count a quarter each (a %d-character message counts as %d).", ingest.SoftChars, ingest.MaxMessageChars, ingest.Softened(ingest.MaxMessageChars)),
			fmt.Sprintf("Messages over %d characters or %d lines do nothing: they're nearly always pasted walls of text. Rows inside a ``` code block don't count as lines (a short table is fine), and colour codes count for nothing. Bot commands (starting ! or /) don't count either.", ingest.MaxMessageChars, ingest.MaxLines),
			fmt.Sprintf("Crits: every message has a %d%% chance to do %s damage. Crit and Super Crit power-ups and Keen weapons raise the chance, Crit Damage power-ups and Overkill make crits hit harder, and the Focus and Deadeye artefacts multiply the chance or make every message crit.", game.BaseCrit, multiple(game.BaseCritDamage)),
			"Weaknesses and resistances: every boss rolls its own when it spawns, 0 to 2 of each, from poison, crits, echoes and Vorpal. A weakness doubles that thing against the boss (triples with Weakspot) and a resistance halves it: poison damage, the extra a crit adds, echo damage, and the Vorpal and Mega Vorpal chances (1 in 100 against a boss weak to Vorpal, 1 in 400 if it resists).",
			"Bots: Evelyn and Rosamund play too (BOT in the Players list). Their bags run on autopilot every couple of minutes: they wear their best weapon, slot power-ups (damage first), open chests, use kits and artefacts, sell what they don't need, and put spare rare power-ups on the Slop Exchange (half the price each time one comes back unsold). They never buy, and never take a top-three bonus from a person.",
			"Autopilot: until you first open this page, the autopilot wears your best weapon that can't be cursed for you, and does nothing else. Bots and players on autopilot aren't named in Discord, except for Mythic and better raid drops.",
			"Welcome Pack: your first message puts one in your bag: Repair Kits, Medkits, and three chests with their keys.",
			fmt.Sprintf("Voice: talking in a voice channel with at least one other person (both unmuted and undeafened) deals about %s damage an hour, times your DPC. Damage artefacts and Vampire healing count; crits, weaknesses, special effects, poison and finds don't.", Commas(ingest.VoicePerHour)),
			fmt.Sprintf("Adrenaline: a bar of %d that doesn't fill from chat. Using an artefact holds its cost of the bar for as long as it runs, and gives it back when it ends (or when you're knocked out), so the bar limits how many artefacts you can run at once. Energy makes the bar bigger: each Energy power-up holds %d more, an Energy weapon %d more a level. Energy is also Lucky for artefacts: each Energy power-up is +1%% chance a message to find one, and an Energy weapon +0.5%% a level. You can have one of each kind running. The same artefact again adds an hour to the one running, up to two hours, and holds its own cost too; a stronger damage artefact replaces a weaker one, and a weaker one has to wait. An Hourglass holds its cost until the last thing it lengthened ends. You can't swap to a weapon (or take yours off) while your artefacts hold more than its bar.",
				game.MaxAdrenaline, game.MaxAdrenaline*game.EnergyBarPowerUp/100, game.MaxAdrenaline*game.EnergyBarPerLevel/100),
		),
		P("DPC (damage per character) is your weapon's level, Damage power-ups and tier together, before crits, weaknesses and artefacts. No weapon is 1.00. Damage power-ups multiply what the gun does: each is +%d%% of it (Super Damage +%d%%), so six on a +9 gun make it ×%g.", game.DamagePowerUp, game.SuperDamagePowerUp, 1+6*float64(game.DamagePowerUp)/100),
		P("Every message counts on the raid boss: each character you type does at least 1/%s of its full hit points, whatever your gun. That's a small helping hand for new players: a good gun does far more. Poison works on your gun's damage, not on this minimum, and voice doesn't get it.", Commas(game.MinHitChars)),
	}}
}

func multiple(pctDamage int) string { return fmt.Sprintf("%g×", float64(pctDamage)/100) }

func helpWeapons() Section {
	attrs := [][]string{}
	below := 0.0
	what := map[game.Attr]string{
		game.AttrEnergy:  fmt.Sprintf("+%d%% damage, the adrenaline bar holds %d more, and +0.5%% chance a message to find an artefact, a level", game.DamagePerLevel, game.MaxAdrenaline*game.EnergyBarPerLevel/100),
		game.AttrLucky:   fmt.Sprintf("+%d%% damage, and +0.5%% chance a message finds something, a level", game.DamagePerLevel),
		game.AttrPoison:  fmt.Sprintf("+%d%% damage, and 5%% of each hit again as poison, a level", game.DamagePerLevel),
		game.AttrVampire: fmt.Sprintf("+%d%% damage, and heals %d%% of your raid damage, a level", game.DamagePerLevel, game.VampirePerLevel),
		game.AttrKeen:    fmt.Sprintf("+%d%% damage, and +%d%% crit chance, a level", game.DamagePerLevel, game.KeenPerLevel),
	}
	names := map[game.Attr]string{game.AttrEnergy: "Energy", game.AttrLucky: "Lucky", game.AttrPoison: "Poison", game.AttrVampire: "Vampiric", game.AttrKeen: "Keen"}
	for _, a := range game.AttrOdds {
		attrs = append(attrs, []string{names[a.Attr], Pct(a.Below - below), what[a.Attr]})
		below = a.Below
	}
	attrs = append(attrs, []string{"None (plain)", Pct(1 - below), fmt.Sprintf("+%d%% damage a level", game.DamagePerLevel)})

	uniques := []string{}
	for _, id := range game.UniqueOrder() {
		u := game.Uniques[id]
		uniques = append(uniques, fmt.Sprintf("%s: %s", u.Name, u.Desc))
	}

	pups := [][]string{}
	pRare, pEpic, pLeg := game.FlatOdds(true, game.RichChests["pupchest2"]), game.FlatOdds(true, game.RichChests["pupchest3"]), game.FlatOdds(true, game.RichChests["pupchest4"])
	for i, o := range game.PowerUpOdds() {
		t := game.Things[o.ID]
		pups = append(pups, []string{t.Name, t.Desc, Pct(o.P), Pct(pRare[i].P), Pct(pEpic[i].P), Pct(pLeg[i].P), fmt.Sprint(game.PotPoints(o.ID))})
	}

	return Section{ID: "weapons", Title: "Weapons", Blocks: []Block{
		P("Weapons drop unidentified: wear one to find out its level and attribute. A plain weapon's level is damage, +%d%% a level; a cursed weapon (a negative level) is -%d%% a level and stuck in your hand until you use a Repair Kit.", game.DamagePerLevel, game.CursePerLevel),
		P("A weapon with a positive level may also roll an attribute, which adds its own bonus on top of the level's damage:"),
		Table([]string{"Attribute", "Chance", "Each level gives"}, attrs),
		P("Your own level adds to whatever you wield: each level past 1 is +%d%% damage (level 11 doubles it). Weapons from later bosses hit harder too: a weapon's tier is the boss it came from (raid drops and crates: the boss you were on), and each tier is +%s%%, which doubles about every %d tiers. A weapon's DPC (damage per character) includes both.", int(math.Round(game.DamagePerPlayerLevel*100)), fmt.Sprintf("%g", math.Round((game.TierStep-1)*1000)/10), int(math.Round(math.Log(2)/math.Log(game.TierStep)))),
		P("Avg (under DPC) is a weapon's average damage per character with its own crits, Chain Crit, Double Tap, Executioner, echoes, Critical Echo and poison counted (not Vorpal, Thunderclap, Opener, artefacts or the boss's weaknesses). The bag compares every weapon with the one you're wearing by it, and \"Try on\" keeps a weapon on only if its average is better."),
		P("Mythic and better weapons are Weapons of Power: 5 power-up slots plus one a level, and special effects (Mythic and Ancient one, Legendary two, Ultimate three):"),
		List(uniques...),
		P("Power-ups go into a Weapon of Power's slots for good. When a power-up drops, it's:"),
		Table([]string{"Power-up", "Effect", "Chance", "Rare chest", "Epic chest", "Legendary chest", "Pot points"}, pups),
		List(
			game.Things["repair"].Name+": "+game.Things["repair"].Desc,
			game.Things["upgrade"].Name+": "+game.Things["upgrade"].Desc,
			game.Things["gold"].Name+": "+game.Things["gold"].Desc,
			game.Things["medkit"].Name+": "+game.Things["medkit"].Desc,
			game.Things["extractor"].Name+": "+game.Things["extractor"].Desc+fmt.Sprintf(" As rare a drop as a Mega power-up; the shop sells them for %s slopcoin.", Commas(game.Price("extractor"))),
		),
	}}
}

func helpBosses() Section {
	ladder := [][]string{}
	w1, w2 := game.Wall(0), game.Wall(5)
	for _, b := range []int{1, 5, 10, 11, 15, 20, 25, 30, 35, 40, 50, 60} {
		ladder = append(ladder, []string{fmt.Sprint(b), Commas(game.LadderHP(b, w1)), Commas(game.LadderHP(b, w2)), Pct(math.Min(1, game.LadderLuck(b-1)))})
	}
	variants := [][]string{{"Normal", Pct(1 - variantTotal()), "×1", "—"}}
	for _, v := range game.Variants {
		variants = append(variants, []string{v.Prefix, Pct(v.Chance), fmt.Sprintf("×%g", v.HP), "+" + Pct(v.Luck)})
	}
	return Section{ID: "bosses", Title: "Bosses", Blocks: []Block{
		P("Your ladder is your own endless line of bosses. Up to the wall it's quick: each boss has %s%% more hit points than the last, about what a tier adds to a weapon, so blitz it for guns. Past the wall each boss is %d%% tougher again. The wall starts at boss %d and every raid boss killed moves it %d bosses on for everyone (one that gets away wounded, 1; one that gets away, none), so bosses you're stuck on get cheaper.",
			fmt.Sprintf("%g", math.Round((game.LadderRate-1)*1000)/10), int(math.Round((game.WallRate-1)*100)), game.WallStart, game.WallPerRaid),
		Table([]string{"Ladder boss", fmt.Sprintf("HP, wall at %d", w1), fmt.Sprintf("HP, wall at %d", w2), "Drop luck"}, ladder),
		P("Vorpal kills %d of your own bosses outright (%d past the wall) and takes %d%% of the raid boss, wherever you are on the ladder. Past %d messages without a Vorpal, the next one gets stronger in step with the wait, with no upper limit: at %d it is worth twice as much, at %d four times. On the ladder that is measured in whole bosses' health: past the wall, a double one finishes a half-dead boss, kills the next and takes half off the one after. On the raid boss it is %d%% at %d and all of it at %d. Mega Vorpal has a count of its own and grows the same way past %d messages (%d is double). It kills %d (%d past the wall) and takes %d%% of the raid boss. Once you pass the wall the extra kills stop at the past-the-wall count. Poison works only on a message's own damage: the bosses Vorpal kills and the slices Vorpal and Thunderclap take off the raid boss carry none.", game.VorpalKills, game.VorpalKillsPastWall, game.VorpalRaidPct, game.VorpalDryFull, 2*game.VorpalDryFull, 4*game.VorpalDryFull, 2*game.VorpalRaidPct, 2*game.VorpalDryFull, game.VorpalDryFull*100/game.VorpalRaidPct, game.MegaVorpalDryFull, 2*game.MegaVorpalDryFull, game.MegaVorpalKills, game.MegaVorpalKillsPastWall, game.MegaVorpalRaidPct),
		P("The raid boss is shared. The first has %s hit points; each after it is sized by how the last fight went: %g× its size, times the damage players did (not its tiring) counted in plain bosses of its size, times %g hours over the hours of chat it lasted (one at least, four at most). A variant's extra hit points count: killing a Mecha (twice the hit points) is two plain bosses' worth. Vorpal, Mega Vorpal and Thunderclap's slices don't count, so a lucky Vorpal never makes the next boss bigger, and neither does the minimum hit. So a plain boss killed in %g hours makes the next %g× bigger, one that tired out half done %g×. The next is never more than %g× or less than %g× this one.",
			Commas(game.RaidBaseHP), game.RaidOnTarget, game.RaidTargetHours, game.RaidTargetHours, game.RaidOnTarget,
			math.Round(game.NextRaidSize(game.TireTo, 0.5)*100)/100, game.RaidSizeMax, game.RaidSizeMin),
		P("A raid boss's clock runs on chat time: it ages only while people are chatting (bots and voice don't count), and any gap between messages counts as %d minutes at most, so a quiet night or weekend doesn't wear it down. Raid bosses tire: from %d hours of that one loses hit points evenly, and at %d hours it has none left, so the next hit kills it (the damage already on it counts). A boss only dies when it's hit. The killing hit ends with the kill: whatever is left of it doesn't carry on to the next boss, which arrives %d seconds later. Raid damage in that minute doesn't count (your own boss still takes it).", game.ChatGapSecs/60, game.TireFrom/3600, game.TireTo/3600, game.RaidArrivalSecs),
		P("A raid boss pays by how much of it players took off (of its hit points as it spawned), not by how it died. %s or more: killed, and everything below as usual. %s to %s: it got away wounded: half the XP, the wall moves %d, loot as usual. Under %s: it got away: XP times the share done (10%% done, a tenth), one extra each and no weapon (no Finisher or award extras either), and the wall stays.",
			Pct(game.KilledShare), Pct(game.WoundedShare), Pct(game.KilledShare), game.Wounded.WallMove(), Pct(game.WoundedShare)),
		P("Overheat: one player can take at most %s of a raid boss's full hit points in any %d minutes. Past that your gun has overheated on the raid: your messages, poison and Thorns still hit your own boss in full but not the raid boss (Vampire still heals on what they would have done), until %d minutes after your first hit of that spell. The raid card shows your heat and when it cools. Vorpal, Mega Vorpal and Thunderclap cut through, and Rally's extra counts against whoever it's credited to. So a raid boss can't fall faster than about %d minutes to one player, or %d to two: more people is the way to speed it up.",
			Pct(game.OverheatShare), game.OverheatSecs/60, game.OverheatSecs/60, int(math.Round(game.OverheatSecs/60/game.OverheatShare)), int(math.Round(game.OverheatSecs/60/game.OverheatShare/2))),
		P("Rally: every other player (not a bot) who has hit the raid boss, isn't knocked out and has chatted in the last hour adds %s to your raid damage, up to %s. That extra goes under their names, shared equally: it counts as their raid damage, on the boss card and in the top three, and for their share of the loot.", Pct(game.RallyPerPlayer), Pct(game.RallyMax)),
		P("Who you meet is shuffled: the ladder and the raids each draw from every boss in a random order, meeting them all once before any comes round again. Hover over a boss's name or picture for who they were."),
		P("Mutators: about %s of raid bosses spawn with a mutator, shown on the raid card, that bends the rules for that fight (your own boss isn't affected):", Pct(game.MutatorChance)),
		List(mutatorLines()...),
		P("Any boss can spawn as a variant, with more hit points and better drops. Every %s raid boss is always %s, %s or %s:", "sixth", "Mecha", "Nuclear", "Void"),
		Table([]string{"Variant", "Chance", "Hit points", "Drop luck"}, variants),
		P("Raid bosses hit back. Each time one loses another %d%% of its hit points, it hits everyone who has hurt it for the same number of hit points. How many is set by the boss's level: the average level of the people who fought the last one, counted by the damage each did. Someone of that level loses %s of their full hit points at the first attack, %s more each attack after, more for variants, never over %s. If you're above its level the same hit takes a smaller share of yours; below it a bigger one, but never more than %s times that share. (The first raid boss of a season hits everyone at their own level.) Early raids hit softer: the first raid boss's attacks are %s of that, %s more with each raid kill, full size from the %s raid. A hit that crosses several of those points sets off one attack, not several. A variant raid boss sometimes (%s of the time) flies into a rage instead and knocks out one player, picked by damage, whatever their hit points. A Shield blocks attacks and rages.",
			game.AttackEvery, Pct(game.SweepShare(1, game.Normal, 99)), Pct(game.SweepStep), Pct(game.SweepMax), fmt.Sprintf("%g", game.AttackCap), Pct(game.SweepRampStart), Pct(game.SweepRampPer), "eleventh", Pct(game.RageChance)),
		List(
			"Bosses never heal: damage on a raid boss or your own boss stays until it dies.",
			fmt.Sprintf("Your hit points: %d at level 1, %d more each level. Levels come from raid kills: when a raid boss dies everyone who hit it gets %s XP, the top %d by damage %s more, and anyone under half the level of the highest-level hitter double. A raid boss killed within %d minutes (of chat time) of arriving pays a quarter of that. Each level takes %s XP. You regenerate from nothing to full in %d hours, except while knocked out, and everyone is healed to full whenever a raid boss dies.",
				game.BaseHP, game.HPPerLevel, Commas(game.RaidKillXP), game.TopHitters, Commas(game.TopBonusXP), game.FastKillSecs/60, Commas(game.XPPerLevel), game.RegenSeconds/3600),
			fmt.Sprintf("At 0 hit points you're knocked out: any artefacts you have running stop, and your messages still hit your own boss but not the raid, until the raid boss dies, you use a Medkit, or %d hours pass. Each way brings you back at full hit points.", game.KnockoutSeconds/3600),
			"Vampiric weapons and Vampire power-ups heal you: each tenth of the raid boss you take off heals your lifesteal % of your level's hit points (Slop Grid HP isn't counted).",
			"A Medkit can get a knocked-out friend back up: the Medkit button by their name in the Players list.",
		),
	}}
}

func mutatorLines() []string {
	var out []string
	for _, m := range game.Mutators {
		out = append(out, m.Name+": "+m.Desc)
	}
	return out
}

func variantTotal() float64 {
	t := 0.0
	for _, v := range game.Variants {
		t += v.Chance
	}
	return t
}

func helpDrops() Section {
	luckCols := []float64{0, 0.25, 0.5, 1}
	cols := []string{"Rarity"}
	for _, l := range luckCols {
		cols = append(cols, Pct(l)+" luck")
	}
	cols = append(cols, "Raid, 0% luck", "Raid, 100% luck", "Cursed", "Levels")
	chances := make([][]float64, len(luckCols), len(luckCols)+2)
	for i, l := range luckCols {
		chances[i] = game.RarityChances(l)
	}
	chances = append(chances, game.RarityChancesBoosted(0, game.RaidRarityBoost), game.RarityChancesBoosted(1, game.RaidRarityBoost))
	rarities := Block{Kind: "table", Cols: cols}
	for r := game.Ultimate; r >= game.Junk; r-- {
		row := []string{r.String()}
		for i := range chances {
			row = append(row, Pct(chances[i][r]))
		}
		lo, hi := game.LevelRange(r)
		levels := fmt.Sprintf("+%d to +%d", lo, hi)
		if lo == hi {
			levels = fmt.Sprintf("+%d", lo)
		}
		if r == game.Junk {
			levels = fmt.Sprintf("+0 (%s: +%d to +%d)", Pct(game.JunkJackpot), game.JunkJackMin, game.JunkJackMax)
		}
		row = append(row, Pct(game.CursedChance(r)), levels)
		rarities.Rows = append(rarities.Rows, row)
		rarities.Colors = append(rarities.Colors, fmt.Sprintf("var(--r%d)", r))
	}

	arts := [][]string{}
	aRare, aEpic, aLeg := game.FlatOdds(false, game.RichChests["artchest2"]), game.FlatOdds(false, game.RichChests["artchest3"]), game.FlatOdds(false, game.RichChests["artchest4"])
	for i, o := range game.ArtefactOdds() {
		t := game.Things[o.ID]
		_, does, _ := strings.Cut(t.Desc, ": ") // the Desc after "Holds N adrenaline while it runs: "
		arts = append(arts, []string{t.Name, Commas(int64(t.Cost)), does, Pct(o.P), Pct(aRare[i].P), Pct(aEpic[i].P), Pct(aLeg[i].P), fmt.Sprint(game.PotPoints(o.ID))})
	}
	extras := [][]string{}
	normal, cursed := game.ExtraOdds(false), game.ExtraOdds(true)
	for i, o := range normal {
		extras = append(extras, []string{thingName(o.ID), Pct(o.P), Pct(cursed[i].P)})
	}

	return Section{ID: "drops", Title: "Drop rates", Blocks: []Block{
		P("Every boss kill drops a weapon. Its rarity depends on your luck:"),
		List(
			"Your own ladder boss: +10% luck for each boss up the ladder (boss 1 is 0%, boss 11 and later 100%).",
			"The raid boss: everyone who hit it gets a drop, with luck equal to their share of its damage (all of it is 100%).",
			fmt.Sprintf("Variants add luck (see Bosses), and a Trophy power-up adds +25%%. Luck past 100%% still counts, more gently: each further 25%% makes every rarer tier %s likelier.", Pct(game.OverLuckStep)),
		),
		rarities,
		P("Luck makes every rarer tier up to 2.5 times likelier at 100%%. Raid weapons are %d times likelier again on top, so never below Superior. Every %dth raid boss is posted in Discord, with any Mythic or better drops; your own ladder kills never are.", game.RaidRarityBoost, game.RaidPostEvery),
		P("Ladder kills always drop an extra, then a %s chance of another, %s of another after that, and so on, halving each time until one misses (Plunder, the Scavenger artefact and Deep Pockets on the Slop Grid add one more each). Raid kills always drop %d to %d extras: a third %s to %s of the time and a fourth %s to %s, by your luck, and whoever lands the killing blow (the Finisher) gets one more. So does each raid award: First Blood (the first hit on the boss), Chatterbox (the most messages that hit it), Head Shot (the biggest single message on it), Medic (the most knocked-out friends revived) and Punching Bag (the most of its attacks taken). Awards go to people, not bots; a tie goes to whoever did more damage. An extra is:",
			Pct(game.LadderExtraMore), Pct(game.LadderExtraMore/2), game.RaidExtrasMin, game.RaidExtrasMin+2,
			Pct(game.RaidThirdChance), Pct(game.RaidThirdChance+game.RaidThirdLuck), Pct(game.RaidFourthChance), Pct(game.RaidFourthChance+game.RaidFourthLuck)),
		Table([]string{"Extra", "Chance", "While cursed"}, extras),
		List(
			"Chests need their key: an Artefact Chest holds an artefact (below); a Power-up Chest three power-ups; a Weapons Crate a weapon that's never cursed, rolled with your own ladder luck plus Trophy (at least 100%), with every rarer rarity twice as likely.",
			"Lucky finds can be loose artefacts too, even without Super Lucky.",
			"Lucky finds: Lucky weapons and power-ups give each message a chance to find an extra (Super Lucky lets that be a chest, Mega Lucky makes every find two).",
			fmt.Sprintf("Pets: each ladder kill has a %s chance of the boss's pet (%s); a raid kill %s to %s by your share of the damage. Variants raise it (Void ×%g).",
				Pct(game.PetLadderChance), oneIn(game.PetLadderChance), Pct(game.PetRaidChance), Pct(game.PetRaidChance+game.PetRaidShare), 1+2*game.Variants[len(game.Variants)-1].Luck),
		),
		P("Artefacts, from an Artefact Chest or loose, and how much adrenaline each holds while it runs:"),
		Table([]string{"Artefact", "Costs", "Does", "Chance", "Rare chest", "Epic chest", "Legendary chest", "Pot points"}, arts),
	}}
}

func helpCoins() Section {
	sells := [][]string{}
	for r := game.Junk; r <= game.Ultimate; r++ {
		sells = append(sells, []string{r.String(), Commas(game.RarityCoins(r)), Commas(max(1, int64(float64(game.RarityCoins(r))*game.UnknownSellShare)))})
	}
	shop := [][]string{}
	for _, s := range game.Shop {
		shop = append(shop, []string{game.Things[s.Thing].Name, Commas(s.Price), Commas(game.ThingCoins(s.Thing))})
	}
	b := Table([]string{"Weapon rarity", "Sells for", "Unidentified"}, sells)
	for r := game.Junk; r <= game.Ultimate; r++ {
		b.Colors = append(b.Colors, fmt.Sprintf("var(--r%d)", r))
	}
	return Section{ID: "coins", Title: "Slopcoin and the shop", Blocks: []Block{
		P("Sell loot you don't need for slopcoin. Weapons sell by rarity, plus %d for each power-up slotted in; an unidentified weapon sells for %d%% less, so try it on first. Pets can't be sold.", game.PowerUpCoins, int(math.Round((1-game.UnknownSellShare)*100))),
		b,
		Table([]string{"Shop", "Price", "Sells back for"}, shop),
		P("The daily deal: one power-up or artefact a day, the same for everyone, at %d times what it sells for. One each a day; a new one at midnight (UTC).", game.DealMult),
		P("Daily jobs: three small jobs a day, the same for everyone, in your You card: two your own (pay %s) and one the whole server fills together, which pays %s to everyone who helped (and anyone who helps after it's done that day). They count messages that hit the raid boss, crits on it, your own bosses killed, raid kills with %d or more players and artefacts used. Bots don't take jobs. New ones at midnight (UTC).", game.PersonalRewardsText(), game.GroupReward.Describe(), game.BigKillPlayers),
		P("The Melting Pot (its own panel, under the shop): put power-ups, artefacts or weapons from your bag in for points, by how rare they are (Pot points in the power-up table under Weapons and the artefact table under Drop rates; a weapon's are below). Each has its own pot. Melt empties one into the best chest its points reach (the weapon pot makes %d crates); points past that chest are lost, so save up for a better one. What you wear, slotted power-ups and running artefacts don't go in, and nor do weapons that came out of the weapon pot's crates.", game.PotMakes(game.KindWeapon)),
		weaponPotTable(),
		Table([]string{"Power-up points", "Power-ups make", "Artefact points", "Artefacts make", "Weapon points", "Weapons make"}, potRows()),
	}}
}

// PotMakes is what a melt at a tier gives: "a Rare Power-up Chest", "3
// Weapons Crates and 3 Crowbars".
func PotMakes(kind game.Kind, t game.PotTier) string {
	n := game.PotMakes(kind)
	some := func(name string) string {
		if n > 1 {
			return fmt.Sprintf("%d %ss", n, name)
		}
		return game.A(name)
	}
	s := some(t.Name)
	if t.Key != "" {
		s += " and " + some(game.Things[t.Key].Name)
	}
	return s
}

// weaponPotTable is a weapon's pot points by rarity.
func weaponPotTable() Block {
	var rows [][]string
	for r := game.Junk; r <= game.Ultimate; r++ {
		rows = append(rows, []string{r.String(), fmt.Sprint(game.WeaponPotPoints(r))})
	}
	b := Table([]string{"Weapon rarity", "Pot points"}, rows)
	for r := game.Junk; r <= game.Ultimate; r++ {
		b.Colors = append(b.Colors, fmt.Sprintf("var(--r%d)", r))
	}
	return b
}

// potRows is the Melting Pot's chests by points, for help.
func potRows() [][]string {
	var rows [][]string
	for i, t := range game.PowerUpPot {
		a, w := game.ArtefactPot[i], game.WeaponPot[i]
		rows = append(rows, []string{fmt.Sprintf("%d+", t.Points), PotMakes(game.KindPowerUp, t), fmt.Sprintf("%d+", a.Points), PotMakes(game.KindArtefact, a), Commas(int64(w.Points)) + "+", PotMakes(game.KindWeapon, w)})
	}
	return rows
}
