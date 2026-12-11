# Slopmaster

An idle boss game powered by Discord chat. Every message in the game's channel
hits two bosses for its length in characters: the server's shared **raid
boss** and the sender's own **boss ladder**. Bosses drop loot that changes how
hard your messages hit. It's a proof of concept: the bosses and items are
placeholders for now.

Inspired by [Idle Bosses](https://github.com/joshsomers/idle-bosses), where XP
gained in Old School RuneScape is the only way to fight.

## How it plays

- **Damage** is the message's length. Each link, upload (image, video,
  file) and sticker counts as 15 characters; custom emoji, mentions and
  timestamps don't count, and runs of spaces count as one. Bots and `!`
  commands are ignored, and so is any message of more than 4 lines (blank
  lines included) or more than 300 characters: those are nearly always
  pasted walls of AI-written text.
- **Voice**: talking in a voice channel with at least one other person
  (both unmuted and undeafened) deals about 1,000 damage an hour, before
  your weapon: Evelyn logs a tick a minute. It's plain damage: no crits,
  weaknesses, weapon effects, poison, finds or adrenaline.
- **Crits**: 5% chance for double damage, before gear.
- **Weaknesses**: some bosses take double damage from replies, from short
  messages (under 10 characters) or from long ones (80+).
- **Rarities** are [Wikidle](https://github.com/seventy-two/wikidle)'s ten
  tiers and colours: Junk 45%, Common 25%, Superior 15%, Heroic 8%, Fabled 4%,
  Eternal 1.5%, Mythic 0.8%, Ancient 0.4%, Legendary 0.2%, Ultimate 0.1%
  (luckier for bigger raid shares and further up the ladder). A Mythic or
  better drop is announced in the channel.
- **Raid**: one boss for everyone. When it dies, everyone who hit it gets a
  drop, with better odds for a bigger share of the damage. Each raid boss has
  40% more HP than the last, times the average weapon tier multiplier of
  whoever killed the one before (weighted by their damage).
- **Ladder**: your own endless line of bosses with an item per kill (rarer
  further up) and the odd pet. The first six are quick; from the seventh
  each has 35% more HP than the last, the same rate as weapon tiers, so
  with a weapon that keeps up each boss takes about a day of busy chat.
- **Loot** follows the Weapons of Power on the old Monster Madness UT2004
  RPG server:
  - **Weapons** drop unidentified; wear one to find out its level (each +
    is +20% damage, each - is -10%) and attribute (Energy, Lucky or Poison put the level
    into adrenaline, finds or poison instead). Lower rarities can be
    **cursed**: a negative level that sticks to your hand until you use a
    Repair Kit. Every weapon also has a **tier**: the ladder boss it
    dropped from (raid drops and crates: the boss you're on). Tiers 1-6 do
    plain damage; each tier after multiplies it by 1.35 (tier 10 x3.3,
    tier 15 x15). Junk is a scratch card: half are cursed, most of the rest
    +0, but one in ten is a hidden +2 to +4. Repair Kits drop about once in 21 kills of your own boss,
    and about once in 7 while you're stuck with a cursed weapon.
  - Mythic and better weapons roll a **unique effect** (Legendary two,
    Ultimate three):
    Double Tap (10% chance to hit twice), Executioner (+50% to a boss under
    25% HP), Weakspot (weaknesses triple instead of double), Thunderclap (5%
    chance to also deal 3% of the raid boss's HP), Plunder (your boss kills
    drop an extra item) or Midas (your boss kills pay slopcoin). They shine
    on the page, more the rarer they are.
  - Mythic and better are **Weapons of Power**, with 5 slots plus one a
    level for **power-ups**, slotted in for good: Damage, Super Damage,
    Poison, Super Poison, Poison+, Poison++, Vorpal (a tiny chance to kill
    your boss outright), Lucky, Super Lucky, Energy, Trophy, Vampire.
  - **Kits**: Repair Kit (lifts a curse), Upgrade Kit (+1 slot), Gold
    Upgrade Kit (makes a Weapon of Power).
  - **Adrenaline** fills as you chat; **artifacts** spend it: Double Damage
    (50) and Triple Damage (100), each for 10 minutes.
  - **Keys and chests**: Red Key and Artifact Chest, Orange Key and
    Power-up Chest, Crowbar and Weapons Crate.
  - Pets are cosmetic.
  - Anything in the bag but pets can be **sold for slopcoin**: weapons by
    rarity (Wikidle's coins per tier, 1 to 5,000, plus 10 a slotted
    power-up), the rest at set prices. Nothing to spend it on yet.
- The page's side bar shows everyone's gear and total damage.
- **Bosses** come from a roster (`SLOPMASTER_ROSTER`, a JSON file; this
  repository only has placeholders) with sprites in `SLOPMASTER_BOSS_DIR`
  (`<id>.png`, and `<id>-mecha.png` for Mecha). Any boss can spawn as a
  **variant** with more HP and better drops: Mega (15%, x1.5), Mecha (8%,
  x2), Nuclear (5%, x2.5) or Void (2%, x3).

Every roll is seeded by the message ID, so the same chat always plays out the
same way.

## How it fits together

```
Discord ──▶ evelyn (bot) ──▶ evelyn.messages.jsonl ──▶ slopmaster ──▶ slop page
                 ▲  /slop: signed login link                │
                 └──────── kill posts (internal API) ◀──────┘
```

- slopmaster follows the bot's JSON message log (one message per line, see
  `ingest.go`), remembering its place in the file and the newest message ID.
  It checks the file's size four times a second, and open pages hear about
  new hits at once over server-sent events (`GET /api/events`), so a message
  shows on the page well under a second after it's sent.
- `/slop` in Discord answers privately with a login link: an HMAC-signed
  token (`auth.go`) that the page swaps for a session cookie.
- A localhost-only API lists the kills worth announcing (`GET /kills?after=N`,
  with the database's ID in `X-Slop-DB`), and the bot posts them.

## Running it

```
go build -o slopmaster .
SLOPMASTER_LINK_KEY=<random secret> ./slopmaster
```

| Variable | Default | |
|---|---|---|
| `SLOPMASTER_LINK_KEY` | (required) | Signs login links; the bot needs the same key |
| `SLOPMASTER_LOG` | `/root/evelyn.messages.jsonl` | The bot's message log |
| `SLOPMASTER_GUILD`, `SLOPMASTER_CHANNEL` | | The server and channel that count (`all` for every channel) |
| `SLOPMASTER_DB` | `slopmaster.db` | SQLite database |
| `SLOPMASTER_ADDR` | `127.0.0.1:6230` | The page (put it behind HTTPS) |
| `SLOPMASTER_INTERNAL_ADDR` | `127.0.0.1:6231` | Kills API for the bot; never expose it |
| `SLOPMASTER_DEBUG` | | `1` adds `POST /debug/hit` to the internal API |

On its first run it starts at the end of the log, so old chat doesn't count.

## Tests

`go test ./...`

## Sprites

Item sprites are 32 x 32 pixel art, shown at whole multiples like
pixelfx's effects. They were generated with ComfyUI (SDXL base 1.0 and the
Pixel Art XL LoRA by nerijs) in an early-2000s arena-shooter style, then
cut down to real pixels by `tools/sprites/pixelate.py`; `gen.py` holds the
prompts. The minigun is mirrored and the rocket launcher turned a quarter
turn from their generated pictures.

## Credits

Effects are from [pixelfx](https://github.com/patch-gg/pixelfx) (MIT; licence
and notices in `web/pixelfx/`).
