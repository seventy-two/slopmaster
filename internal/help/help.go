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
		return "A power-up (see Power-ups)"
	}
	if id == "artefact" {
		return "An artefact (see Artefacts)"
	}
	return game.Things[id].Name
}

// Help is the whole help page. The page links to sections by ID
// (#help-<ID>), so an ID stays when its section moves or is renamed.
func Help() []Section {
	return []Section{helpBasics(), helpMessages(), helpWeapons(), helpPower(), helpArtefacts(), helpBosses(), helpRaid(), helpHealth(),
		helpGrid(), helpDrops(), helpCoins(), helpPot(), helpExchange()}
}

// say is fmt.Sprintf, for list items.
func say(format string, a ...any) string { return fmt.Sprintf(format, a...) }

// capital starts a line with a capital letter.
func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func multiple(pctDamage int) string { return fmt.Sprintf("%g×", float64(pctDamage)/100) }

// mins is a number of seconds in minutes.
func mins(secs int64) int64 { return secs / 60 }

// step is how much bigger each step of a growing number is, as a
// percentage: 1.035 is "3.5".
func step(rate float64) string { return fmt.Sprintf("%g", math.Round((rate-1)*1000)/10) }

func helpBasics() Section {
	return Section{ID: "basics", Title: "How it works", Blocks: []Block{
		P("Just chat. Every message you send on the server hits two bosses at once:"),
		List(
			"The raid boss: one big boss that everyone fights together.",
			"Your own boss: the next one on your own endless ladder. Nobody else can touch it.",
		),
		P("Longer messages hit harder, and so do better guns. Dead bosses drop loot. Wear the best gun you find, slot power-ups into it, and use the rest or sell it."),
		List(
			"Your first message: gets you a Welcome Pack. "+strings.TrimSuffix(game.Things["welcome"].Desc, " No key needed."),
			"Autopilot: until you first open this page, your best gun is worn for you, as long as it can't be cursed. Nothing else is done for you.",
			"Bots: Evelyn and Rosamund play too, and are marked BOT in the Players list. They look after their own gear, walk the Slop Grid and sell spare rare power-ups on the Slop Exchange. They buy from the shop, but never from the Exchange, and never do daily jobs, win raid awards or take a top-three bonus from a person.",
			"Discord: bots and players on autopilot aren't named in posts, except for Mythic or better raid drops.",
			"Ed Mode: the button at the top of the page. It turns off the animations and updates the page less often, to save battery.",
		),
	}}
}

func helpMessages() Section {
	return Section{ID: "messages", Title: "What your messages do", Blocks: []Block{
		P("A message's damage is its length in characters times your gun's DPC (damage per character). With no gun, your DPC is 1 at level 1."),
		List(
			say("Links and pictures: each link, upload or sticker counts as %d characters.", ingest.MediaChars),
			"Count for nothing: mentions, custom emoji and extra spaces.",
			"Bot commands: messages starting with ! or / don't count.",
			say("Long messages: characters past the first %d count a quarter each, so %d characters count as %d.", ingest.SoftChars, ingest.MaxMessageChars, ingest.Softened(ingest.MaxMessageChars)),
			say("Walls of text: a message over %d characters or %d lines does nothing. Rows inside a ``` code block don't count as lines.", ingest.MaxMessageChars, ingest.MaxLines),
			"Drawn-out text: in \"aaaaaa\", \"hahahahaha\" or \"!!!!!!\", only the first three copies count.",
		),
		P("Spam does nothing at all: no damage, no loot and no chance of a Vorpal. That means:"),
		List(
			"a message that's only a number",
			say("the same message again within %d minutes", int(ingest.RepeatWindow.Minutes())),
			say("anything past %d messages in a minute, or %d in ten, until you slow down", ingest.FloodMinute, ingest.FloodTen),
		),
		P("Some messages do more:"),
		List(
			say("Crits: every message has a %d%% chance to do %s damage. Power-ups, Keen guns, special effects, artefacts and the Slop Grid can raise the chance or the damage.", game.BaseCrit, multiple(game.BaseCritDamage)),
			say("Echoes: an echo repeats a hit for 1-100%% of its damage, and an echo can echo again, up to %d times a message. The chance never goes over %s. You need Echo power-ups, the Echo artefact or the Slop Grid.", game.EchoMax, Pct(game.EchoChanceMax)),
			"Poison: does a share of each hit again, a bit at a time over 2 minutes. It only counts the message's own damage, not the bosses a Vorpal kills or the slices taken by Vorpal and Thunderclap.",
			say("Raid minimum: against the raid boss, each character does at least 1/%s of its full hit points, whatever your gun. It's a small helping hand for new players. Poison and voice don't get it.", Commas(game.MinHitChars)),
		),
		P("Voice chat hits too. Talking for an hour does about %s characters' worth of damage. There must be at least two of you in the channel, unmuted and undeafened. Damage artefacts and Vampire healing work in voice. Crits, weaknesses, special effects, poison and finds don't.", Commas(ingest.VoicePerHour)),
	}}
}

func helpWeapons() Section {
	attrs := [][]string{}
	below := 0.0
	what := map[game.Attr]string{
		game.AttrEnergy:  fmt.Sprintf("Your adrenaline bar holds %d more, and +0.5%% chance a message finds an artefact", game.MaxAdrenaline*game.EnergyBarPerLevel/100),
		game.AttrLucky:   "+0.5% chance a message finds something",
		game.AttrPoison:  "5% of each hit again as poison",
		game.AttrVampire: fmt.Sprintf("+%d%% Vampire healing (see Health, attacks and levels)", game.VampirePerLevel),
		game.AttrKeen:    fmt.Sprintf("+%d%% crit chance", game.KeenPerLevel),
	}
	names := map[game.Attr]string{game.AttrEnergy: "Energy", game.AttrLucky: "Lucky", game.AttrPoison: "Poison", game.AttrVampire: "Vampiric", game.AttrKeen: "Keen"}
	for _, a := range game.AttrOdds {
		attrs = append(attrs, []string{names[a.Attr], Pct(a.Below - below), what[a.Attr]})
		below = a.Below
	}
	attrs = append(attrs, []string{"None (plain)", Pct(1 - below), "Nothing more"})

	return Section{ID: "weapons", Title: "Weapons", Blocks: []Block{
		P("A new weapon is unidentified. Wear it to find out what it is, or press Try on: that puts your old one back unless the new one is better."),
		P("Four things decide a weapon's DPC (damage per character):"),
		List(
			say("Its level: each + is %d%% more damage.", game.DamagePerLevel),
			say("Its tier: the ladder boss you were on when you got it. Each tier is %s%% more damage, which doubles about every %d tiers.", step(game.TierStep), int(math.Round(math.Log(2)/math.Log(game.TierStep)))),
			say("Its power-ups: each Damage adds %d%% of the gun's damage and Super Damage %d%%. Six Damage make it ×%g.", game.DamagePowerUp, game.SuperDamagePowerUp, 1+6*float64(game.DamagePowerUp)/100),
			say("Your own level: each one past 1 is %d%% more damage, so level 11 doubles it.", int(math.Round(game.DamagePerPlayerLevel*100))),
		),
		P("Gun damage from the Slop Grid is in the DPC too. Crits, weaknesses and artefacts come on top."),
		P("Average is DPC with the weapon's own crits, echoes and poison counted in, so it's the fair way to compare two guns. The bag and Try on both go by it. It leaves out Vorpal, Thunderclap, Opener, artefacts and the boss's weaknesses."),
		P("A weapon with a minus level is cursed. It does %d%% less damage a level, and it's stuck in your hand until you use a Repair Kit.", game.CursePerLevel),
		P("A weapon with a plus level can also have an attribute. It's a bonus for each level, on top of the damage:"),
		Table([]string{"Attribute", "Chance", "Each level also gives"}, attrs),
	}}
}

func helpPower() Section {
	uniques := []string{}
	for _, id := range game.UniqueOrder() {
		u := game.Uniques[id]
		uniques = append(uniques, fmt.Sprintf("%s: %s", u.Name, capital(u.Desc)))
	}

	pups := [][]string{}
	pRare, pEpic, pLeg := game.FlatOdds(true, game.RichChests["pupchest2"]), game.FlatOdds(true, game.RichChests["pupchest3"]), game.FlatOdds(true, game.RichChests["pupchest4"])
	for i, o := range game.PowerUpOdds() {
		t := game.Things[o.ID]
		pups = append(pups, []string{t.Name, t.Desc, Pct(o.P), Pct(pRare[i].P), Pct(pEpic[i].P), Pct(pLeg[i].P), fmt.Sprint(game.PotPoints(o.ID))})
	}
	kit := func(id, more string) string { return game.Things[id].Name + ": " + game.Things[id].Desc + more }

	return Section{ID: "power", Title: "Power-ups, special effects and kits", Blocks: []Block{
		P("Mythic and better weapons are Weapons of Power. They have 5 power-up slots plus one a level, and special effects: one on a Mythic or Ancient, two on a Legendary, three on an Ultimate."),
		List(uniques...),
		P("A power-up stays in its slot for good, unless you take it out with an Extractor. These are the power-ups, and how likely each one is when a power-up drops or a chest is opened:"),
		Table([]string{"Power-up", "Effect", "Chance", "Rare chest", "Epic chest", "Legendary chest", "Pot points"}, pups),
		P("A Vorpal kills some of your own bosses outright and takes a slice off the raid boss, whatever your gun:"),
		Table([]string{"", "Kills", "Past the wall", "Raid boss", "Chance"}, [][]string{
			{"Vorpal", fmt.Sprint(game.VorpalKills), fmt.Sprint(game.VorpalKillsPastWall), fmt.Sprintf("%d%%", game.VorpalRaidPct), oneIn(game.VorpalChance)},
			{"Mega Vorpal", fmt.Sprint(game.MegaVorpalKills), fmt.Sprint(game.MegaVorpalKillsPastWall), fmt.Sprintf("%d%%", game.MegaVorpalRaidPct), oneIn(game.MegaVorpalChance)},
		}),
		List(
			say("Dry spells pay off: after %d messages without a Vorpal, the next one gets stronger the longer you wait. It's twice as strong at %d messages, four times at %d, and there's no limit.", game.VorpalDryFull, 2*game.VorpalDryFull, 4*game.VorpalDryFull),
			say("On the raid boss: that's %d%% of it at %d messages, and all of it at %d.", 2*game.VorpalRaidPct, 2*game.VorpalDryFull, game.VorpalDryFull*100/game.VorpalRaidPct),
			"On your ladder: whatever is left after killing your boss goes into the next. Past the wall, a double Vorpal on a half-dead boss kills it, kills the next and takes half off the one after.",
			say("Mega Vorpal: has its own count, and starts to grow past %d messages (double at %d).", game.MegaVorpalDryFull, 2*game.MegaVorpalDryFull),
			say("Echoes: each one has its own chance of a Vorpal, a tenth of the message's (%s with one slotted). If more than one lands in a message they add up, with the dry bonus on the first. Echoes don't roll for Mega Vorpal.", oneIn(game.VorpalChance*game.EchoVorpalShare)),
			"What counts: only messages sent with the power-up slotted, or with Vorpal Edge running. Voice doesn't.",
		),
		P("Kits work on the weapon you're wearing, and Medkits on you:"),
		List(
			kit("repair", ""), kit("upgrade", ""), kit("gold", ""), kit("medkit", ""),
			kit("extractor", say(" It's as rare a drop as a Mega power-up, or %s slopcoin in the shop.", Commas(game.Price("extractor")))),
		),
	}}
}

func helpArtefacts() Section {
	arts := [][]string{}
	aRare, aEpic, aLeg := game.FlatOdds(false, game.RichChests["artchest2"]), game.FlatOdds(false, game.RichChests["artchest3"]), game.FlatOdds(false, game.RichChests["artchest4"])
	for i, o := range game.ArtefactOdds() {
		t := game.Things[o.ID]
		_, does, _ := strings.Cut(t.Desc, ": ") // the Desc after "Holds N adrenaline while it runs: "
		arts = append(arts, []string{t.Name, Commas(int64(t.Cost)), capital(does), Pct(o.P), Pct(aRare[i].P), Pct(aEpic[i].P), Pct(aLeg[i].P), fmt.Sprint(game.PotPoints(o.ID))})
	}
	return Section{ID: "artefacts", Title: "Artefacts and adrenaline", Blocks: []Block{
		P("Artefacts are one-use boosts that last an hour. Each one holds some of your adrenaline while it runs, and gives it back when it ends. So your adrenaline bar is how many you can run at once. Chatting doesn't fill it."),
		List(
			say("The bar: holds %d. Each Energy power-up adds %d, an Energy weapon %d a level, and the Slop Grid can add more.", game.MaxAdrenaline, game.MaxAdrenaline*game.EnergyBarPowerUp/100, game.MaxAdrenaline*game.EnergyBarPerLevel/100),
			"The same one again: adds another hour, up to two hours from now. The second one holds its own adrenaline too.",
			"Damage artefacts: only one kind runs at a time. A stronger one replaces a weaker one. A weaker one has to wait.",
			"Stopping one early: press the × on it, under your adrenaline. You get the adrenaline back, but the artefact is gone.",
			say("Hourglass: gives everything you have running %d more minutes. It holds its adrenaline until the last of them ends, and can't be stopped early.", mins(game.HourglassSeconds)),
			"Changing guns: you can't switch to a gun (or take yours off) if your artefacts hold more than the new bar.",
			"Knocked out: every artefact you have running stops.",
			"Finding them: they come from Artefact Chests, or loose as extras and lucky finds. Each Energy power-up adds a 1% chance a message to find one, and an Energy weapon 0.5% a level.",
		),
		Table([]string{"Artefact", "Holds", "What it does", "Chance", "Rare chest", "Epic chest", "Legendary chest", "Pot points"}, arts),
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
	return Section{ID: "bosses", Title: "Bosses and your ladder", Blocks: []Block{
		P("Your ladder is your own endless line of bosses. The early ones are quick, so race up it for better guns. Then you hit the wall."),
		List(
			say("Up to the wall: each boss has %s%% more hit points than the last, about what a tier adds to a weapon.", step(game.LadderRate)),
			say("Past the wall: each boss has another %d%% on top of that.", int(math.Round((game.WallRate-1)*100))),
			say("The wall moves: it starts at boss %d, and every raid boss killed moves it %d on for everyone. One that gets away wounded moves it %d, and one that gets away doesn't move it. So a boss you're stuck on gets easier.", game.WallStart, game.WallPerRaid, game.Wounded.WallMove()),
			"Damage stays: bosses never heal.",
		),
		Table([]string{"Ladder boss", fmt.Sprintf("HP, wall at %d", w1), fmt.Sprintf("HP, wall at %d", w2), "Drop luck"}, ladder),
		P("Every boss, raid or ladder, rolls up to two weaknesses and two resistances when it turns up, from poison, crits, echoes and Vorpal."),
		List(
			say("Weak to: %s× the poison, echoes, extra crit damage or Vorpal chance (%s× with Weakspot).", fmt.Sprintf("%g", game.WeakMult), fmt.Sprintf("%g", game.WeakspotMult)),
			"Resists: half of it. Opportunist ignores resistances.",
			say("Vorpal: hits both bosses at once, so its chance counts both. If either is weak to it, that's %s a message; if either resists it, %s. One of each is %s. Two the same count once.", oneIn(game.VorpalChance*game.WeakMult), oneIn(game.VorpalChance*game.ResistMult), oneIn(game.VorpalChance*game.VorpalMult(game.WeakMult, game.ResistMult))),
		),
		P("Any boss can also turn up as a variant, with more hit points and better drops. Every %s raid boss is always a Mecha, Nuclear or Void.", "sixth"),
		Table([]string{"Variant", "Chance", "Hit points", "Drop luck"}, variants),
		P("Bosses come in a random order, and you meet them all once before any comes round again. Hover over a boss's name or picture for who she is."),
	}}
}

func helpRaid() Section {
	cool := float64(mins(game.OverheatSecs)) / game.OverheatShare
	return Section{ID: "raid", Title: "The raid boss", Blocks: []Block{
		P("Everyone fights the same raid boss. When it goes, the next one turns up %d seconds later. Raid damage in between doesn't count, but your own boss still takes it.", game.RaidArrivalSecs),
		P("Raid bosses get tired, so no fight lasts forever:"),
		List(
			say("Tiring: after %d hours a raid boss starts to lose hit points, and by %d hours it has none left. The next hit finishes it.", game.TireFrom/3600, game.TireTo/3600),
			say("Its clock: only runs while people are chatting. A gap between messages counts as %d minutes at most, so a quiet night doesn't wear it down. Bots and voice don't keep it running.", game.ChatGapSecs/60),
		),
		P("What it pays depends on how much of it you all took off. What it lost by tiring doesn't count. If it gets away with 10%% done, that pays a tenth of the XP, and no weapon."),
		Table([]string{"You took off", "How it ends", "XP", "Loot", "The wall"}, [][]string{
			{Pct(game.KilledShare) + " or more", "Killed", "Full", "Everything", fmt.Sprintf("Moves %d", game.Killed.WallMove())},
			{Pct(game.WoundedShare) + " to " + Pct(game.KilledShare), "Got away wounded", "Half", "Everything", fmt.Sprintf("Moves %d", game.Wounded.WallMove())},
			{"Under " + Pct(game.WoundedShare), "Got away", "The share done", "One extra each", "Stays"},
		}),
		P("It pays to fight together:"),
		List(
			say("Rally: each other player who has hit this boss, isn't knocked out and has chatted in the last hour adds %s to your raid damage, up to %s. The extra damage goes under their names, for the top three and for loot. Bots don't count.", Pct(game.RallyPerPlayer), Pct(game.RallyMax)),
			say("Overheat: one player can take at most %s of a raid boss's full hit points in any %d minutes. Past that, your gun has overheated: you still hit your own boss, but not the raid boss, until %d minutes after the first of those hits.", Pct(game.OverheatShare), mins(game.OverheatSecs), mins(game.OverheatSecs)),
			"Beating the heat: Vorpal, Mega Vorpal and Thunderclap still get through, and Vampire still heals you. Rally damage heats up the player it's credited to.",
			say("More people: it takes one player at least %d minutes to bring a raid boss down with plain damage, and two at least %d.", int(math.Round(cool)), int(math.Round(cool/2))),
		),
		P("About %s of raid bosses have a mutator: a special rule for that fight, shown on the raid card. Your own boss isn't affected.", Pct(game.MutatorChance)),
		List(mutatorLines()...),
		P("How big is the next one? That depends on the last fight. The first raid boss has %s hit points. After that:", Commas(game.RaidBaseHP)),
		List(
			say("On target: a boss you kill in %g hours of chat makes the next %g× the size.", game.RaidTargetHours, game.RaidOnTarget),
			"Quicker or slower: a quicker kill makes the next one bigger still, and a slower one smaller.",
			say("Tired out: one that lasts all %d hours and ends half done makes the next %g× the size.", game.TireTo/3600, math.Round(game.NextRaidSize(game.TireTo, 0.5)*100)/100),
			say("Limits: the next one is never more than %g× or less than %g× the size of the last.", game.RaidSizeMax, game.RaidSizeMin),
			"Variants: killing a boss with twice the hit points counts as killing two.",
			"What doesn't count: Vorpal, Mega Vorpal, Thunderclap and the raid minimum. A lucky Vorpal never makes the next boss bigger.",
		),
	}}
}

func helpHealth() Section {
	return Section{ID: "health", Title: "Health, attacks and levels", Blocks: []Block{
		P("Raid bosses hit back. Your own boss never does."),
		List(
			say("When: each time a raid boss loses another %d%% of its hit points, it hits everyone who has hurt it. One big hit that crosses several of those points sets off one attack.", game.AttackEvery),
			say("How hard: someone at the boss's level loses %s of their full hit points to the first attack, and %s more to each one after. Variants hit harder. It's never more than %s.", Pct(game.SweepShare(1, game.Normal, 99)), Pct(game.SweepStep), Pct(game.SweepMax)),
			say("The boss's level: the average level of the people who fought the last one. The more damage you did, the more your level counts. Above that level an attack hurts you less. Below it, it hurts more, but never more than %s× as much.", fmt.Sprintf("%g", game.AttackCap)),
			say("Early raids: hit softer. The first raid boss of a season does %s of full damage and goes by your own level. Each one after adds %s, until they hit in full from the %s.", Pct(game.SweepRampStart), Pct(game.SweepRampPer), "eleventh"),
			say("Rage: %s of a variant's attacks are a rage instead. It goes for one player, more likely one who did a lot of damage, and knocks them out whatever their hit points.", Pct(game.RageChance)),
			"Shield: the artefact blocks both attacks and rages.",
		),
		P("You have %d hit points at level 1, and %d more each level. The Slop Grid can add more.", game.BaseHP, game.HPPerLevel),
		List(
			say("Healing: you heal by yourself, from nothing to full in %d hours. Everyone is healed to full when a raid boss goes.", game.RegenSeconds/3600),
			"Vampire: Vampiric weapons and Vampire power-ups heal you as you hit the raid boss. With 20%, you get back 20% of your hit points for each tenth of the boss you take off.",
			"Slop Grid hit points: aren't counted when working out healing. They make a bigger cushion, but take longer to fill.",
			say("Knocked out: at 0 hit points your artefacts stop, and your messages only hit your own boss. You're back at full health when the raid boss goes, when you or a friend uses a Medkit, or after %d hours.", game.KnockoutSeconds/3600),
			"Helping a friend: press Medkit by a knocked-out player in the Players list.",
		),
		P("You level up from raid bosses. Each level takes %s XP. It gives you more damage, more hit points and a step on the Slop Grid.", Commas(game.XPPerLevel)),
		List(
			say("Everyone who hit it: %s XP.", Commas(game.RaidKillXP)),
			say("The top %d by damage: %s more.", game.TopHitters, Commas(game.TopBonusXP)),
			"Catching up: double, if you're under half the level of the highest-level player in the fight.",
			say("Quick kills: a quarter of that, if the boss lasted less than %d minutes of chat.", mins(game.FastKillSecs)),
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

	extras := [][]string{}
	normal, cursed := game.ExtraOdds(false), game.ExtraOdds(true)
	for i, o := range normal {
		extras = append(extras, []string{thingName(o.ID), Pct(o.P), Pct(cursed[i].P)})
	}

	return Section{ID: "drops", Title: "Drops", Blocks: []Block{
		P("Every boss you kill drops a weapon and at least one extra. The better your luck, the rarer the weapon:"),
		List(
			"Your own boss: 10% luck for each boss you've climbed, up to 100% from boss 11.",
			"The raid boss: your luck is your share of the damage. Everyone who hit it gets a drop.",
			say("Better luck: variants, a Trophy power-up (+25%%) and the Slop Grid all add some. Luck past 100%% still helps, but less: each further 25%% makes every rarer weapon %s likelier.", Pct(game.OverLuckStep)),
		),
		rarities,
		P("Raid bosses are better: every rarer weapon is %d times as likely, so you never get less than a Superior.", game.RaidRarityBoost),
		P("Extras are everything that isn't a weapon. How many you get:"),
		List(
			say("Your own boss: one, then a %s chance of a second, %s of a third, and so on. Plunder, the Scavenger artefact and Deep Pockets on the Slop Grid each add one more.", Pct(game.LadderExtraMore), Pct(game.LadderExtraMore/2)),
			say("The raid boss: %d, with a %s to %s chance of a third and %s to %s of a fourth, depending on your luck.", game.RaidExtrasMin,
				Pct(game.RaidThirdChance), Pct(game.RaidThirdChance+game.RaidThirdLuck), Pct(game.RaidFourthChance), Pct(game.RaidFourthChance+game.RaidFourthLuck)),
			"The Finisher: one more for landing the last hit on a raid boss.",
			"Raid awards: one more for each award you win.",
		),
		Table([]string{"Extra", "Chance", "While cursed"}, extras),
		P("Wearing a cursed weapon makes Repair Kits much likelier."),
		P("The raid awards go to people, not bots. In a tie, whoever did more damage wins. There are none if the boss gets away with less than %s done.", Pct(game.WoundedShare)),
		List(
			"First Blood: the first hit on the boss.",
			"Chatterbox: the most messages that hit it.",
			"Head Shot: the biggest single message on it.",
			"Medic: the most knocked-out friends revived.",
			"Punching Bag: the most of its attacks taken.",
			"Last Man Standing: everyone still standing when a boss with that mutator dies.",
		),
		P("Other things to find:"),
		List(
			"Lucky finds: Lucky weapons and power-ups give each message a chance to find an extra. Super Lucky means it can be a chest, and Mega Lucky doubles every find.",
			"Power-up Chest: three power-ups. Needs an Orange Key.",
			"Artefact Chest: one artefact. Needs a Red Key.",
			say("Weapons Crate: one weapon, never cursed. It uses your ladder luck (at least 100%%), and every rarer weapon is %d times as likely. Needs a Crowbar.", game.CrateBoost),
			"Other chests: the Rare, Epic and Legendary ones need no key. They come from the shop, the Melting Pot and daily jobs.",
			fmt.Sprintf("Pets: just for show. Each boss on your ladder has a %s chance of dropping hers (%s), and a raid boss %s to %s, by your share of the damage. Variants raise it, up to ×%g for a Void.",
				Pct(game.PetLadderChance), oneIn(game.PetLadderChance), Pct(game.PetRaidChance), Pct(game.PetRaidChance+game.PetRaidShare), 1+2*game.Variants[len(game.Variants)-1].Luck),
		),
		P("Every %dth raid boss is posted in Discord, with any Mythic or better drops. Your own ladder kills never are.", game.RaidPostEvery),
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
	return Section{ID: "coins", Title: "Slopcoin, the shop and daily jobs", Blocks: []Block{
		P("Sell what you don't need for slopcoin."),
		List(
			say("Weapons: sell by rarity, plus %d for each power-up in them. An unidentified one sells for %d%% less, so try it on first.", game.PowerUpCoins, int(math.Round((1-game.UnknownSellShare)*100))),
			"Pets: can't be sold.",
			"Slop Grid: its Slopcoin bonus counts for what you sell to the game, the Midas Charm and the Midas special effect. It doesn't count for sales on the Slop Exchange.",
		),
		b,
		P("The shop sells kits, keys, chests and crates:"),
		Table([]string{"Shop", "Price", "Sells back for"}, shop),
		P("There's also a daily deal: one power-up or artefact, at %d times what it sells for. It's the same for everyone, you can buy one a day, and a new one comes at midnight (UTC).", game.DealMult),
		P("You get three daily jobs too, in the You card. New ones come at midnight (UTC)."),
		List(
			say("Two of your own: each pays %s.", game.PersonalRewardsText()),
			say("One for everyone: everyone who helps gets %s. If it's already done, you can still help once that day to get yours.", game.GroupReward.Describe()),
			"Messages and crits: only count when they hit the raid boss.",
		),
	}}
}

func helpPot() Section {
	return Section{ID: "pot", Title: "The Melting Pot", Blocks: []Block{
		P("Put spare power-ups, artefacts and weapons in for points, then melt them into a chest. Rarer things are worth more points."),
		List(
			"Three pots: one each for power-ups, artefacts and weapons.",
			"Melting: empties a pot into the best chest its points reach. Points past that are lost, so it can pay to save up for a better one.",
			say("Weapons: the weapon pot makes %d crates at once. Weapons out of those crates can't go back in.", game.PotMakes(game.KindWeapon)),
			"Slotted power-ups: go in with their weapon, and add no points.",
			"No way back: what goes in can't come out. What you're wearing can't go in.",
		),
		Table([]string{"Power-up points", "Power-ups make", "Artefact points", "Artefacts make", "Weapon points", "Weapons make"}, potRows()),
		P("What a weapon is worth is below. For power-ups and artefacts, see Pot points in their own tables."),
		weaponPotTable(),
	}}
}

func helpExchange() Section {
	hours := make([]string, len(game.ListingHours))
	for i, h := range game.ListingHours {
		hours[i] = fmt.Sprint(h)
	}
	return Section{ID: "exchange", Title: "The Slop Exchange", Blocks: []Block{
		P("Sell power-ups to other players at your own price. Press Sell on a power-up in your bag, then Put it on the Exchange. Only power-ups can go on it."),
		List(
			say("Selling: pick a price (up to %s slopcoin) and how long it's for sale: %s or %s hours. It leaves your bag until then. You can have %d for sale at once.", Commas(game.MaxPrice), strings.Join(hours[:len(hours)-1], ", "), hours[len(hours)-1], game.MaxListings),
			"Buying: pay the price and it's yours. The seller gets all of it, straight away.",
			"Unsold: it comes back to your bag by itself. You can also take it back whenever you like.",
			"Bots: sell only their rarest power-ups, at five times what the game pays. The price halves each time one comes back unsold.",
		),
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
