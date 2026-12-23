# Slopmaster

An idle boss game powered by Discord chat. Every message in the game's channel
hits two bosses for its length in characters: the server's shared **raid
boss** and the sender's own **boss ladder**. Bosses drop loot that changes how
hard your messages hit. It's a proof of concept: the bosses and items are
placeholders for now.

Inspired by [Idle Bosses](https://github.com/joshsomers/idle-bosses), where XP
gained in Old School RuneScape is the only way to fight.

## How it plays

The page's Help tab is the full, always-current rulebook (it's built from the
game's own numbers). In short:

- **Damage** is the message's length times your weapon's DPC. Each link,
  upload (image, video, file) and sticker counts as 15 characters; custom
  emoji, mentions and timestamps don't count, and runs of spaces count as
  one. Messages of more than 4 lines or 300 characters do nothing (rows
  inside a code block don't count as lines). Slash-command replies from the
  bots that play count; other bots and `!` commands don't.
- **Voice**: talking in a voice channel with at least one other person
  deals about 1,000 damage an hour, times your DPC (plain damage).
- **Raid**: one boss for everyone. When it dies, everyone who hit it gets a
  weapon (raid weapons are four times likelier to be rare), 2 to 4 extras
  and XP; the top three by damage get double XP, and whoever landed the
  killing blow one extra more. Each raid boss has 40% more HP than the last,
  times how strong its killers were. Raid bosses hit back each time they
  lose a tenth of their HP; at 0 HP you're knocked out of that raid.
- **Ladder**: your own endless line of bosses with a weapon per kill (rarer
  further up) and the odd pet. The first seven are quick; from then on each
  has 5% more HP than the last.
- **Levels** come only from raid kills; each is +10% damage and +10 HP.
  Weapons from later ladder bosses also hit harder (3.5% a boss, hidden but
  included in DPC).
- **Bosses** roll their own weaknesses and resistances (poison, crits,
  echoes, Vorpal) and can spawn as a **variant** with more HP and better
  drops: Mega (x1.5), Mecha (x2), Nuclear (x2.5) or Void (x3).
- **Rarities** are [Wikidle](https://github.com/seventy-two/wikidle)'s ten
  tiers and colours, Junk to Ultimate. A Mythic or better raid drop is
  announced in the channel.
- **Loot** follows the Weapons of Power on the old Monster Madness UT2004
  RPG server:
  - **Weapons** drop unidentified; wear one (or "Try on") to find out its
    level (+20% damage a level, -10% a cursed level) and attribute (Energy,
    Lucky, Poison, Vampiric or Keen, each adding its own bonus). Cursed
    weapons stick to your hand until you use a Repair Kit.
  - Mythic and better are **Weapons of Power**, with power-up slots and
    unique effects (Double Tap, Executioner, Weakspot, Thunderclap, Plunder,
    Midas, Overkill, Chain Crit, Critical Echo, Opportunist, Aftershock).
  - **Power-ups** are slotted in for good (an Extractor can take one back
    out): damage, poison, crits, echoes, Vorpal, finds, adrenaline,
    lifesteal and a few very rare Megas.
  - **Adrenaline** fills as you chat; **artefacts** spend it for an hour of
    something: more damage, crits, echoes, poison, finds, a Shield, a Taunt
    and more.
  - **Kits, keys and chests**, and **pets** (cosmetic).
  - **Slopcoin** comes from selling loot. It buys kits and keys in the shop,
    one daily deal, and other players' Weapons of Power on the **Slop
    Exchange**, an auction house.
- **Bots that play** (listed in `SLOPMASTER_BOTS`) run their bags on
  autopilot. Players who have never opened the page get a smaller autopilot
  that only wears their best weapon that can't be cursed.
- **Bosses** come from a roster (`SLOPMASTER_ROSTER`, a JSON file; this
  repository only has placeholders) with sprites in `SLOPMASTER_BOSS_DIR`
  (`<id>.png`, and `<id>-mecha.png` for Mecha).

Every roll is seeded by the message ID, so the same chat always plays out the
same way.

## How it fits together

```
Discord ──▶ evelyn (bot) ──▶ evelyn.messages.jsonl ──▶ slopmaster ──▶ slop page
                 ▲  /slop: signed login link                │
                 └──────── kill posts (internal API) ◀──────┘
```

- slopmaster follows the bot's JSON message log (one message per line, see
  `internal/ingest`), remembering its place in the file and the newest message ID.
  It checks the file's size four times a second, and open pages hear about
  new hits at once over server-sent events (`GET /api/events`), so a message
  shows on the page well under a second after it's sent.
- `/slop` in Discord answers privately with a login link: an HMAC-signed
  token (`internal/web/auth.go`) that the page swaps for a session cookie.
- A localhost-only API lists the kills worth announcing (`GET /kills?after=N`,
  with the database's ID in `X-Slop-DB`), and the bot posts them.

## Layout

| | |
|---|---|
| `main.go`, `cli.go`, `assets.go` | The command: wiring, timers, `seed` and `newseason`, the embedded page |
| `game/` | The rules: damage, bosses, loot. Pure: no I/O, every roll from the caller's RNG |
| `internal/ingest/` | Reading the bot's message log; what a message is worth in characters |
| `internal/store/` | The game's state in SQLite and everything that changes it, file by subject |
| `internal/wiki/` | The Wiki's ready-made pages (`pages/*.md`) and the live numbers they use |
| `internal/help/` | The Help and Changes pages' text, built from the game's numbers |
| `internal/web/` | The page's API, login links, live updates and the internal API |
| `web/` | The page: `index.html`, `styles.css`, ES modules in `js/`, sprites, pixelfx |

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

Item sprites are 64 x 64 pixel art, shown at whole multiples like
pixelfx's effects: hand-drawn sheets cut down to real pixels by
`tools/sprites/sheetcut.py` (`pixelate.py` and `gen.py` are the older
ComfyUI pipeline). A few of the newest items use recoloured stand-ins.

## Credits

Effects are from [pixelfx](https://github.com/patch-gg/pixelfx) (MIT; licence
and notices in `web/pixelfx/`).
