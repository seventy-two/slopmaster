package help

// The changelog (the Changes view, 20 Dec 2026, the user's ask): what changed
// and when, newest first. Add an entry whenever a change players would notice
// goes live, in plain words.

// ChangeEntry is one day's changes.
type ChangeEntry struct {
	Date  string   `json:"date"` // YYYY-MM-DD (UTC)
	Title string   `json:"title"`
	Items []string `json:"items"`
}

// Changelog is every entry, newest first.
var Changelog = []ChangeEntry{
	{"2026-12-24", "A smaller page for phones", []string{
		"Health is easier to read on phones: bigger numbers on solid, darker bars.",
		"On a phone, the Fight tab fits on one screen: both bosses, your health, and the drops you've had since you last looked.",
		"The arrow on a card opens the rest of it: special rules, damage, your pet, today's jobs. Menu has the other pages, Ed Mode and Log out.",
		"Your gun is on the Bag tab, above the bag. Messages like \"You got a Medkit\" now show on every tab, not just Fight.",
	}},
	{"2026-12-24", "Smarter bots", []string{
		"Evelyn and Rosamund look after their gear better: they pick guns by what they'd do with their best power-ups in, melt spares, and spend their slopcoin on Medkits, kits, keys and crates.",
		"They keep the rare power-ups their next gun could use, so expect fewer of theirs on the Slop Exchange.",
	}},
	{"2026-12-24", "Merry Christmas", []string{
		"The bosses are wearing Santa hats and there's snow on the page until midnight on New Year's Eve. Ed Mode keeps the hats and stops the snow falling.",
		"Arena raid bosses have a quarter of the hit points. Power-ups do nothing to them, but they were as big as the rest, so they kept getting away.",
	}},
	{"2026-12-24", "Poison down, echoes and crits up", []string{
		"Poison was doing over half the damage on some of the best guns. Super Poison is now 30% (was 50%), Poison+ is 50% (was 100%) and Poison++ is 80% (was 200%). Plain Poison hasn't changed.",
		"Echo is +15% chance (was +10%) and Super Echo is +40% (was +30%).",
		"Super Crit is +15% crit chance (was +10%), Mega Crit is +30% (was +20%) and now adds 50% crit damage, and Mega Crit Damage is +300% (was +200%).",
		"Deadeye now adds 100% crit damage as well as making every message crit.",
		"Analyser always doubles your poison, crits, echoes and Vorpal chance now. With Weakspot it used to triple them.",
	}},
	{"2026-12-23", "Tidier slots", []string{
		"The power-ups on your weapon each stay on one line now. The list goes to one column when there isn't room for two.",
	}},
	{"2026-12-23", "Echoes can Vorpal", []string{
		"Each echo now has its own small chance of a Vorpal: a tenth of your message's chance, so 1 in 2,000 with one Vorpal slotted. More with Vorpal Edge, or against a boss that's weak to it.",
		"It's a full Vorpal. If more than one lands in a message they all count, and your dry streak makes the first one stronger. Echoes don't roll for Mega Vorpal, but a Mega and a normal Vorpal in one message now both count too.",
	}},
	{"2026-12-23", "Keep one back", []string{
		"Putting a stack into the Melting Pot now has an \"All but 1\" choice.",
	}},
	{"2026-12-23", "Fewer nudges", []string{
		"\"Gun falling behind\" now only shows when your gun is 10 or more tiers behind your boss. It used to show from 5 if you had a Gold Upgrade Kit.",
	}},
	{"2026-12-23", "The Slopmaster Wiki", []string{
		"There's a new Wiki tab. It explains how everything works in more detail than Help, with tips, examples and a glossary, and you can search it.",
		"Anyone who's logged in can edit any page or write a new one. Every old version is kept, so nothing can be lost.",
	}},
	{"2026-12-22", "A smoother Grid", []string{
		"The Slop Grid runs much smoother when you drag it, zoom and point at nodes, most of all on phones. It looks the same.",
	}},
	{"2026-12-22", "Buy more at once", []string{
		"Shop cards have Buy 5 and Buy 10, and stay open after you buy, so you can carry on.",
	}},
	{"2026-12-22", "Vorpals hit both bosses", []string{
		"A Vorpal or Mega Vorpal now always hits the raid boss and your own boss together. Before, each boss had its own odds, so one could land on the raid boss and miss yours.",
		"The chance counts both bosses: one weak to Vorpal (×3 with Weakspot) and one that resists it (×½) makes ×1.5. If both are weak, or both resist, it counts once.",
		"Knocked out, or between raid bosses, only your own boss counts, and only she's hit.",
	}},
	{"2026-12-22", "Old guns, new tiers", []string{
		"If your gun's tier is well behind the boss you're on, Gear now says so. A Gold Upgrade Kit raises a Weapon of Power by 10 tiers (up to your boss), and there's a button to use one, or buy one if you have none.",
	}},
	{"2026-12-22", "Clearer boss cards", []string{
		"Poison, crits, echoes and Vorpal now sit down the right edge of both boss cards, always in that order: green means the boss is weak to it, red means it resists it, faded is normal. Hover or tap one for its name.",
		"The raid boss's next attack, its clock, Rally and your heat each have their own box that never moves. A special rule gets a line of its own.",
	}},
	{"2026-12-22", "Small fixes", []string{
		"The bestiary no longer counts raid bosses that got away as kills, so some of your counts may go down.",
		"The Slop Grid's Finisher ability is now called Coup de Grâce, so it isn't confused with the Finisher, who lands the last hit on a raid boss. It works the same.",
		"Evelyn's raid posts now say when a boss got away, instead of always saying she was defeated.",
	}},
	{"2026-12-22", "Clearer Help", []string{
		"Help has been rewritten in shorter sections and plainer words, and everything in it was checked against the game. Descriptions, hovers and messages got the same treatment.",
		"Some descriptions were wrong or left things out. For example, Lucky Charm only works if your gun already has Lucky on it, and Trophy is +25% drop luck.",
		"Try on now counts your Slop Grid bonuses when it picks the better gun, as the bag already did.",
	}},
	{"2026-12-22", "Thunderclap has its own line", []string{
		"Vorpal and Thunderclap are now separate in the raid damage breakdown and on the Season tab.",
	}},
	{"2026-12-22", "The Slop Grid", []string{
		"There's a new Grid tab: a cherry tree of over 500 small bonuses and 32 named abilities that everyone walks together. Pick one of six classes to start: Gunner, Trickster, Plague, Bulwark, Scavenger or Tactician.",
		"You get one step a level, and every level you already have counts, so you may have a lot to spend.",
		"The strongest abilities are behind locks, which open with Key Spheres. Everyone who fights a Mecha, Nuclear or Void raid boss gets one when she goes down, and Megas give one to about 1 in 4.",
		"Your first reset is free. After that they cost 5,000 slopcoin.",
	}},
	{"2026-12-22", "Raid bosses hit for real damage", []string{
		"From the next raid boss, attacks take a set number of hit points instead of a percentage of yours, so a higher level and more max HP make you tougher.",
		"Each raid boss has a level, about the level of whoever did the most damage to the last one. Players below it are protected: an attack takes at most a quarter more than it used to.",
		"The raid card and your health bar show how much the next attack will take. Rages still knock you out whatever your HP.",
	}},
	{"2026-12-22", "Every boss has her own backdrop", []string{
		"Each boss now stands in a scene painted for her, instead of plain stripes. Mega bosses get a golden throne hall. Mecha bosses stand in a hangar with a giant robot behind them.",
		"Mega, Mecha, Nuclear and Void bosses have four backdrops each, and take turns through them.",
	}},
	{"2026-12-22", "A new bag", []string{
		"The whole bag is on one page now, with no tabs. Your weapons are a table, so you can compare them at a glance, and everything else is in short lists.",
		"Every row has all its buttons: Wear, Use, Open, Sell and Pot are one click away. Press a weapon to open out its details, or anything else's name for its card.",
		"Press a section's heading to hide it. It stays hidden until you show it again.",
	}},
	{"2026-12-22", "Raid damage makes sense again", []string{
		"Raid bosses are coming back down to earth. They had been doubling in size after almost every kill, until your gun hardly mattered. From the next raid boss on, hit points are in the hundreds of millions, not billions.",
		"The minimum damage every message does to a raid boss is much smaller, and poison no longer multiplies it. Your raid numbers are now your gun's own, close to what you do to your own boss.",
		"Only real gun damage makes the next raid boss bigger. Vorpals take the same share of it as before.",
		"The weapon you have equipped now comes first in your bag, marked Equipped.",
		"Nuclear bosses have a new background.",
		"Boss animations no longer start with a flick of the hair.",
	}},
	{"2026-12-22", "Moving Mega, Mecha, Nuclear and Void bosses", []string{
		"All 60 variants are animated now too, each with her own look: halos and golden wings, robot suits, toxic green, and horns, hoods and shadows.",
		"They hit back with their usual attack and something extra. Mega bosses blaze with sunlight, Mecha ones fire missiles, Nuclear ones set off a mushroom cloud, and Void ones open a black hole.",
	}},
	{"2026-12-22", "Bosses that move, and Ed Mode", []string{
		"All 15 bosses are now animated. They fidget while they wait, flinch when you hit them, drop in when they arrive and go flying when they die, and each has her own attack when she hits back.",
		"Ed Mode, the button between Changes and Help: turns off every animation and updates the page at most every 15 seconds, to save battery. It's remembered on that device.",
		"In Ed Mode, damage numbers each get their own line instead of piling up on top of each other.",
		"The logo is a little smaller.",
	}},
	{"2026-12-22", "New look for the raid, players, shop and pots", []string{
		"Raid and Your boss: a bigger boss, one big health bar with what's left on it, the fight's facts in three boxes, and the damage as one split bar. Point at (or tap) a player's part for their breakdown, or your own bar for yours, with today's totals. Her title and flavour line are on hover over her name.",
		"Players is a scoreboard, two lines each: rank, gun, damage, level, health, running artefacts and average damage. Point at (or tap) a player for their gun, power-ups, pet and boss.",
		"The shop shows everything at once: today's deal, crates and chests in a grid with better ones to the right, then kits and keys. Click one to read about it and buy it. Faded ones cost more than you have.",
		"Each Melting Pot is a track with its chests on it. They light up as you reach them, and the gold one is what you'd get now.",
		"On wide screens the right-hand column now scrolls with the page.",
	}},
	{"2026-12-22", "A Melting Pot for weapons", []string{
		"There's a third Melting Pot, for weapons: melt spares for three Weapons, Ancient, Legendary or Ultimate Crates. Rarer guns are worth more points. Use Pot on a gun, or Pot next to Sell in your bag to put in every one without power-ups up to a rarity.",
		"Guns from the weapon pot's crates can't go back in the pot. Power-ups and artefacts from the other pots can, as before.",
		"An Artefact Chest from the artefact pot now takes 40 points, up from 20: at 20, its artefact was usually worth more than it cost.",
	}},
	{"2026-12-22", "Vorpal scoreboard", []string{
		"The Season tab has a Vorpal card: how many times everyone has rolled for a Vorpal and a Mega Vorpal, how many hit, and the longest dry streaks. Rolls and hits count from today.",
	}},
	{"2026-12-22", "Who did what to the raid boss", []string{
		"Point at (or tap) a name in the raid's Top damage to see where their damage came from: crits, poison, Vorpal, Rally and so on. Damage done before this went live shows as one line.",
		"Fixed: Collapse on your weapons did nothing if you only had a few. It now folds them all into short lines, and the Weapons tab starts expanded.",
	}},
	{"2026-12-22", "Dry spells pay off", []string{
		"Go more than 200 messages without a Vorpal and the next one hits harder: twice as hard at 400, three times at 600, with no upper limit. Up to 200 it's the same as before.",
		"What's left over after killing your boss carries on to the next ones. A 2x Vorpal on a half-dead boss (past the wall) kills it, kills the next and takes half off the third.",
		"The raid boss loses 25% for every 200 messages you waited, so 400 takes half of it and 800 takes the lot. Point at the count on your weapon to see how strong yours is.",
		"Mega Vorpal does the same past 300 messages: double at 600, and so on. It has its own count on your weapon, starting from today, and its own line in the damage breakdowns.",
		"Your gun heats up as you wait: past 200 it glows red from the muzzle back, and by 500 it's white-hot and throwing sparks. The Vorpal cools it down.",
		"Every gun has its own Vorpal shot, and your own Vorpals now take over the whole window for a couple of seconds.",
	}},
	{"2026-12-22", "Spam doesn't count", []string{
		"Messages that are only a number do nothing: no damage, no loot, no Vorpal chance. Counting to 300 was paying better than talking.",
		"The same message again within 2 minutes does nothing either.",
		"Past 20 messages in a minute, or 90 in ten, the rest do nothing until you slow down. Normal chat hardly ever gets near that.",
	}},
	{"2026-12-22", "A new card for the weapon you wear", []string{
		"The gun is a lot bigger, its damage is in big figures, and the empty middle is gone.",
		"Power-ups are a list on every weapon card: eight Damage is one line that says ×8 and what they add up to (+80%). Point at a line for what it does.",
		"In the bag the list is folded away: press the slot bar on a card to open it.",
		"Compact, at the top of Gear, shrinks the card to the gun, its name and its damage. Point at it for the rest.",
		"The count since your last Vorpal grows as it climbs. Past 200 it starts to shake, and by 500 it's huge and furious.",
		"Fixed: a new message no longer restarts a spinning gun, and only closes a bag card you have open if your bag changed.",
	}},
	{"2026-12-22", "3D guns, artefacts on show, a quick Medkit", []string{
		"All 16 guns are redrawn from new 3D models. The one you wear moves, and fires every time you send a message: a bigger shot for a crit or a Vorpal. The others turn round when you point at them.",
		"Fixed: the gun you wear sat off-centre on its card.",
		"The Players list shows which artefacts everyone has running. Point at one for its name and when it ends.",
		"Knocked out with a Medkit in your bag? There's a button for it next to your hit points.",
	}},
	{"2026-12-22", "Your damage, Recent tidied up", []string{
		"Your boss shows where your damage on it came from (plain hits, crits, poison, Thorns and so on), with today's totals beside it. It needs a bit of room, so not on phones.",
		"Recent has three tabs: News (boss attacks and kills in one list, newest first), Chat (who's been hitting, and how hard) and You. The panel is taller too.",
		"Boss attacks are short lines now, and only red when they actually hurt you, not when your Shield took it. Click one with a + to see each attack.",
		"Fixed: the glow around your worn weapon started over every time you sent a message.",
	}},
	{"2026-12-22", "Your own timeline, layout", []string{
		"Recent has a You tab: everything that happened to you, newest first. Your boss kills, every single drop and where it came from, Exchange sales, and your raid damage added up for each hour.",
		"On wide screens, Top damage beside the raid boss now fills the card's height, so more players show before it scrolls.",
	}},
	{"2026-12-20", "Show all, stopping artefacts, fixes", []string{
		"The bag has a Show all button next to its tabs: every kind of loot at once, one under another, each item as a full card with its Wear, Use and Sell buttons, as last season. Tabs switches back. Your choice is remembered.",
		"Fixed: the countdown before a new raid boss could freeze until you reloaded the page.",
		"Running artefacts have a × on their chip under your adrenaline: it stops one early and frees what it held, so you can switch to a gun with a smaller bar. The artefact is used up.",
		"Evelyn's posts never ping @everyone or @here, even when a boss says it.",
		"Your worn weapon's slots sit on the right of its card on very wide screens too.",
		"Vampire heals again while your gun is overheated on the raid boss: it counts what the hit would have done.",
		"Every bag section has Expand/Collapse, in tabs and in Show all: full cards with their buttons, or short lines.",
	}},
	{"2026-12-20", "Season 3", []string{
		"New season: everyone starts again. Names, logins, pets and the bot flags carry over; Season 2's scores are under Past seasons on the Season tab.",
		"New bosses: fifteen anime villainesses, each with Mega, Mecha, Nuclear and Void forms, their own lines when they hit back, and a bestiary on the Season tab.",
		"The raid boss's clock runs on chat time: it only ages while people are chatting, so a quiet night doesn't wear it down. It still tires out after 3 to 4 hours of chat.",
		"A raid boss that gets away pays out by how much was done to it, and the next one is sized from the damage really done, in smaller steps.",
		"Overheat: no one player can take more than a tenth of the raid boss every ten minutes.",
		"Every message counts: each one does at least a small share of the raid boss, whatever your gun.",
		"Damage power-ups now add 10% of the gun's damage each (Super Damage 50%); Crit gives +4% crit chance.",
		"Midas Charm pays 1 slopcoin a character. Taunt takes every raid attack on you, at half strength.",
		"Repair Kits and Medkits drop less often, and Medkits cost 250 in the shop.",
		"The Melting Pot replaces the Forge: put power-ups or artefacts in from your bag for points (rarer ones are worth more) and melt them into a chest. 300 points makes a Legendary chest, found nowhere else.",
		"A new look: new colours, boss nameplates and frames, a K.O. card on a raid kill, a HUD strip, the bag in tabs, and on phones, tabs along the bottom.",
		"Fixes: poison and Thorns queued on a dead raid boss no longer land on the next one, and a few smaller things.",
	}},
}

// ChangesSince is the entries on or after a date (YYYY-MM-DD), for posts.
func ChangesSince(date string) []ChangeEntry {
	var out []ChangeEntry
	for _, e := range Changelog {
		if e.Date >= date {
			out = append(out, e)
		}
	}
	return out
}
