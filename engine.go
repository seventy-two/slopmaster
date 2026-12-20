package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// rngSalt is mixed into each message's seed: a message always rolls the same.
const rngSalt = 0x5105_3a57e2

// Poison is dealt in PoisonTicks ticks, PoisonEvery apart, after the hit.
const (
	PoisonTicks = 4
	PoisonEvery = 30 * time.Second
)

// Drop is one item a kill gave someone, for the kill feed and Evelyn's post.
// The rarity's name and colour, and whether it's rare enough to announce,
// are filled in when kills are read.
type Drop struct {
	Name       string      `json:"name"`
	Item       string      `json:"item"`
	Kind       game.Kind   `json:"kind"`
	Rarity     game.Rarity `json:"rarity"`
	RarityName string      `json:"rarity_name,omitempty"`
	Color      string      `json:"color,omitempty"`
	Notable    bool        `json:"notable,omitempty"`
}

func dropOf(name string, it game.Item) Drop {
	return Drop{Name: name, Item: it.Name(), Kind: it.Kind, Rarity: it.Rarity}
}

// TopHit is one player's damage on a boss.
type TopHit struct {
	Name string `json:"name"`
	Dmg  int64  `json:"dmg"`
}

// Apply deals the hits and saves the cursor with them, all in one
// transaction, so a crash never loses or repeats damage.
func (s *Store) Apply(hits []Hit, cur Cursor) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, h := range hits {
		if BotShadow && h.Bot {
			// A bot's own messages don't count (its shadows do), but still
			// mark it as a bot that plays.
			if err := touchUser(tx, h.UserID, h.Name); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE users SET bot = 1 WHERE id = ? AND bot = 0`, h.UserID); err != nil {
				return err
			}
			continue
		}
		if err := applyHit(tx, h); err != nil {
			return err
		}
		if BotShadow {
			if err := shadowHit(tx, h); err != nil {
				return err
			}
		}
	}
	if err := setCursor(tx, cur); err != nil {
		return err
	}
	if err := pruneHits(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// BotShadow (Season 3, 20 Dec 2026, the user's ask): the bots that play
// keep pace with an average player, quietly. Their own Discord messages no
// longer count; instead each person's message (or voice tick) is also a
// bot's, with a chance of one in the number of people who chatted in the
// last day, so each bot sends about what an average player does, with the
// same message lengths. The damage is then the bot's own gear's, so a bot
// climbs and gears up like a middling player, not like the top few.
var BotShadow = true

// ShadowWindow is how far back a person's last message counts them as
// chatting, for BotShadow.
const ShadowWindow = 24 * time.Hour

// shadowHit gives each bot its shadow of a person's hit h, by chance.
func shadowHit(tx *sql.Tx, h Hit) error {
	if h.Bot {
		return nil
	}
	var people int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE bot = 0 AND last_msg_at >= ?`, h.At.Add(-ShadowWindow).Unix()).Scan(&people); err != nil {
		return err
	}
	people = max(people, 1)
	rows, err := tx.Query(`SELECT id, name FROM users WHERE bot = 1 ORDER BY id`)
	if err != nil {
		return err
	}
	type bot struct{ id, name string }
	var bots []bot
	for rows.Next() {
		var b bot
		if err := rows.Scan(&b.id, &b.name); err != nil {
			rows.Close()
			return err
		}
		bots = append(bots, b)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, b := range bots {
		seed := shadowSeed(h.MsgID, b.id)
		if rand.New(rand.NewPCG(seed, rngSalt^0x5bad0)).IntN(people) != 0 {
			continue
		}
		sh := Hit{MsgID: seed, UserID: b.id, Name: b.name, Chars: h.Chars, Reply: h.Reply, At: h.At, Voice: h.Voice, Bot: true, Shadow: true}
		if err := applyHit(tx, sh); err != nil {
			return err
		}
	}
	return nil
}

// shadowSeed is a bot's shadow's message ID: the person's mixed with the
// bot's, so its dice differ from theirs and never repeat.
func shadowSeed(msgID uint64, bot string) uint64 {
	x := msgID ^ 0x9e3779b97f4a7c15
	for _, c := range []byte(bot) {
		x = (x ^ uint64(c)) * 0x100000001b3
	}
	return x
}

func pruneHits(tx *sql.Tx) error {
	_, err := tx.Exec(`DELETE FROM hits WHERE id <= (SELECT MAX(id) FROM hits) - ?`, keepHits)
	return err
}

// player is what a hit needs to know about its player.
type player struct {
	id, name   string
	ladder     int
	variant    game.Variant // of the current ladder boss
	traits     game.Traits  // of the current ladder boss
	ladderDmg  int64
	adrenaline float64
	boost      int
	boostUntil int64
	lastMsgAt  int64 // their last message (Opener)
	wall       int   // the ladder's wall now (game.Wall)
}

func loadPlayer(q querier, id string) (player, error) {
	p := player{id: id}
	var traits string
	err := q.QueryRow(`SELECT name, ladder, ladder_variant, ladder_traits, ladder_dmg, adrenaline, boost, boost_until, last_msg_at FROM users WHERE id = ?`, id).
		Scan(&p.name, &p.ladder, &p.variant, &traits, &p.ladderDmg, &p.adrenaline, &p.boost, &p.boostUntil, &p.lastMsgAt)
	p.traits = game.ParseTraits(traits)
	if err != nil {
		return p, err
	}
	p.wall, err = wallOf(q)
	return p, err
}

// wallOf is the ladder's wall now: it moves on with every raid kill.
func wallOf(q querier) (int, error) {
	var idx int
	if err := q.QueryRow(`SELECT COALESCE(MAX(idx), 0) FROM raids WHERE ended IS NULL`).Scan(&idx); err != nil {
		return 0, err
	}
	return wallAt(q, idx)
}

// wallAt is the ladder's wall while raid boss idx is up. When the wall's
// pace changed (T7, migration 25), meta "wall_base" kept where it was then
// ("<wall>,<raid idx>"), so it carries on from there and never jumps back.
func wallAt(q querier, idx int) (int, error) {
	v, ok, err := getMeta(q, "wall_base")
	if err != nil || !ok {
		return game.Wall(idx), err
	}
	var base, baseIdx int
	if _, err := fmt.Sscanf(v, "%d,%d", &base, &baseIdx); err != nil {
		return 0, fmt.Errorf("meta wall_base %q: %w", v, err)
	}
	return game.WallFrom(base, baseIdx, idx), nil
}

// boss is the player's current ladder boss, as it spawned.
func (p player) boss() game.Boss {
	b := game.Ladder(p.ladder, p.wall).With(p.variant)
	b.Traits = p.traits
	return b
}

// pastWall says whether the player's current boss is beyond the wall.
func (p player) pastWall() bool { return p.ladder+1 > p.wall }

// boostAt is the player's artefact multiplier at a time.
func (p player) boostAt(at time.Time) int {
	if at.Unix() < p.boostUntil {
		return max(1, p.boost)
	}
	return 1
}

func applyHit(tx *sql.Tx, h Hit) error {
	if err := touchUser(tx, h.UserID, h.Name); err != nil {
		return err
	}
	// A person's message moves the raid boss's chat clock on (R1).
	if !h.Bot && !h.Voice {
		if err := tickChatClock(tx, h.At); err != nil {
			return err
		}
	}
	if h.Bot {
		if _, err := tx.Exec(`UPDATE users SET bot = 1 WHERE id = ? AND bot = 0`, h.UserID); err != nil {
			return err
		}
	}
	// Anyone's first counted message: a Welcome Pack, as every player of 15
	// Dec 2026 got (bots that day; everyone new from 16 Dec, review 3).
	if res, err := tx.Exec(`UPDATE users SET welcomed = 1 WHERE id = ? AND welcomed = 0`, h.UserID); err != nil {
		return err
	} else if n, _ := res.RowsAffected(); n > 0 {
		if _, err := addItem(tx, h.UserID, game.Item{Kind: game.KindChest, Thing: "welcome"}, "a gift", h.At); err != nil {
			return err
		}
	}
	p, err := loadPlayer(tx, h.UserID)
	if err != nil {
		return err
	}
	weapon, err := wornWeapon(tx, h.UserID)
	if err != nil {
		return err
	}
	lo := game.LoadoutOf(weapon)
	raidIdx, raidDmg, raidBoss, err := raidAt(tx, h.At)
	if err != nil {
		return err
	}

	rng := rand.New(rand.NewPCG(h.MsgID, rngSalt))
	critRoll := rng.Float64()
	m := game.Msg{Chars: h.Chars, Reply: h.Reply}
	boost := p.boostAt(h.At)
	vit, err := loadVitals(tx, h.UserID, h.At)
	if err != nil {
		return err
	}
	lo.LevelMult = game.LevelMult(vit.level)
	// A raid boss's mutator (M3) bends the rules for the raid hit only: lr is
	// the loadout it uses (Arena: the gun without its power-ups).
	mut := raidBoss.Mutator
	lr := lo
	if mut == game.Arena {
		lr = game.LoadoutOf(game.ArenaWeapon(weapon))
		lr.LevelMult = lo.LevelMult
	}
	if h.Voice {
		return applyVoice(tx, h, lo, lr, raidBoss, vit, boost)
	}
	fx, err := effects(tx, h.UserID, h.At)
	if err != nil {
		return err
	}
	for _, l := range []*game.Loadout{&lo, &lr} {
		if fx[game.EffectLuck] > 0 {
			l.FindPct *= game.CharmMult
		}
		if fx[game.EffectVenom] > 0 {
			l.PoisonPct *= game.VenomMult
		}
		if fx[game.EffectFocus] > 0 {
			l.CritChanceMult = game.FocusMult
		}
		l.AlwaysCrit = fx[game.EffectDeadeye] > 0
		l.Analyser = fx[game.EffectAnalyse] > 0
	}
	// Instagib: every message crits, and poison and echoes do nothing.
	instagib := mut == game.Instagib
	if instagib {
		lr.AlwaysCrit, lr.PoisonPct = true, 0
	}
	// Weaknesses and resistances (rolled per boss): x2 (x3 with Weakspot)
	// or x0.5 on crits, echoes, poison and the Vorpal chance.
	rt, lt := raidBoss.Traits, p.traits
	rm := func(x game.Trait) float64 { return rt.MultFor(x, lr) }
	lm := func(x game.Trait) float64 { return lt.MultFor(x, lo) }
	// One crit roll for both hits; they differ only when a mutator changes
	// the raid hit's chance.
	rd, crit := game.Damage(m, lr, rm(game.TraitCrit), critRoll, boost)
	ld, lcrit := game.Damage(m, lo, lm(game.TraitCrit), critRoll, boost)
	var special []string
	// Opener: the first message after a quiet spell hits triple.
	if quiet := h.At.Unix()-p.lastMsgAt >= game.OpenerGapSecs; quiet && (lr.Opener || lo.Opener) {
		if lr.Opener {
			rd *= game.OpenerMult
		}
		if lo.Opener {
			ld *= game.OpenerMult
		}
		special = append(special, "opener")
	}

	// Unique effects (Mythic and better weapons). Their rolls only happen
	// for weapons that have them, so other players' hits roll as before.
	if lo.Executioner {
		executed := false
		if float64(raidBoss.HP-raidDmg) < game.ExecuteBelow*float64(raidBoss.HP) {
			rd += rd * game.ExecutePct / 100
			executed = true
		}
		if float64(p.boss().HP-p.ladderDmg) < game.ExecuteBelow*float64(p.boss().HP) {
			ld += ld * game.ExecutePct / 100
			executed = true
		}
		if executed {
			special = append(special, "execute")
		}
	}
	// Chain Crit: a crit may crit again, and again.
	if (crit || lcrit) && lo.ChainCrit {
		for i := 0; i < game.ChainCritMax && rng.Float64() < game.ChainCritOdds; i++ {
			if crit {
				rd *= 2
			}
			if lcrit {
				ld *= 2
			}
			special = append(special, "chain")
		}
	}
	if lo.DoubleTap && rng.Float64() < game.DoubleTapChance {
		rd, ld = rd*2, ld*2
		special = append(special, "double")
	}
	lineRd, lineLd := rd, ld // what an echo repeats a share of
	var bites int64          // Thunderclap and Vorpal's slices of the raid boss
	if lo.Thunder && rng.Float64() < game.ThunderChance {
		bites += raidBoss.HP * game.ThunderPct / 100
		special = append(special, "thunder")
	}

	// Vorpal: the player's own boss and the next die outright (past the
	// wall: just the one), and the raid boss loses a quarter.
	vorpalOf := func(l game.Loadout) float64 {
		c := game.VorpalChance * float64(l.Vorpal)
		if fx[game.EffectVorpal] > 0 {
			c += game.VorpalEdgeChance
		}
		return c
	}
	vorpalChance, raidChance := vorpalOf(lo), vorpalOf(lr)
	// One roll each, checked against each boss's own chance.
	vr := rng.Float64()
	raidVorpal := raidChance > 0 && vr < raidChance*rm(game.TraitVorpal)
	ladderVorpal := vorpalChance > 0 && vr < vorpalChance*lm(game.TraitVorpal)
	vorpal := raidVorpal || ladderVorpal
	// Mega Vorpal: six of your bosses (two past the wall) and half the raid
	// boss.
	mr := 2.0
	if lo.MegaVorpal {
		mr = rng.Float64()
	}
	raidMega := lr.MegaVorpal && mr < game.MegaVorpalChance*rm(game.TraitVorpal)
	megaVorpal := mr < game.MegaVorpalChance*lm(game.TraitVorpal)
	if raidMega || raidVorpal {
		bites += int64(float64(raidBoss.HP) * game.VorpalRaidShare(raidMega))
	}
	// Your own boss dies outright, before or past the wall; the extra kills
	// come after the hit lands. What Vorpal adds carries no poison (T1).
	var ldVorpal int64
	if megaVorpal || ladderVorpal {
		before := ld
		ld = max(ld, p.boss().HP-p.ladderDmg)
		ldVorpal = ld - before
	}
	if megaVorpal || raidMega {
		special = append(special, "megavorpal")
	}

	// Echo (the artefact and the power-ups): the message may echo for
	// 1-100% of its damage, and each echo may echo again. One chain of
	// rolls for both hits, each going on while its own chance holds.
	echoOf := func(l game.Loadout) float64 {
		c := l.EchoPct / 100
		if fx[game.EffectEcho] > 0 {
			c += game.EchoChance
		}
		return math.Min(game.EchoChanceMax, c)
	}
	echoL, echoR := echoOf(lo), echoOf(lr)
	var echoedR, echoedL int64 // what echoes added, for the ledger (M7)
	if instagib {
		echoR = 0
	}
	for i, onR, onL := 0, echoR > 0, echoL > 0; i < game.EchoMax && (onR || onL); i++ {
		u := rng.Float64()
		onR, onL = onR && u < echoR, onL && u < echoL
		if !onR && !onL {
			break
		}
		share := 0.01 + 0.99*rng.Float64()
		if onR {
			sr := share
			if lr.MegaEcho {
				sr = 1
			}
			e := int64(float64(lineRd) * sr * rm(game.TraitEcho))
			rd += e
			echoedR += e
		}
		if onL {
			sl := share
			if lo.MegaEcho {
				sl = 1
			}
			e := int64(float64(lineLd) * sl * lm(game.TraitEcho))
			ld += e
			echoedL += e
		}
		special = append(special, "echo")
	}

	// Critical Echo: a crit echoes in full.
	if lo.CritEcho && ((crit && !instagib) || lcrit) {
		if crit && !instagib {
			e := int64(float64(lineRd) * rm(game.TraitEcho))
			rd += e
			echoedR += e
		}
		if lcrit {
			e := int64(float64(lineLd) * lm(game.TraitEcho))
			ld += e
			echoedL += e
		}
		special = append(special, "echo")
	}
	// Berserk: everyone does half as much again to the raid boss.
	if mut == game.Berserk {
		rd = int64(float64(rd) * game.BerserkMult)
	}
	// Every message counts (R5): a person's message does at least a share
	// of the raid boss's full hit points for each character it counted.
	if !h.Bot || h.Shadow {
		_, _, full, err := currentRaid(tx)
		if err != nil {
			return err
		}
		rd = max(rd, game.MinRaidHit(full.HP, h.Chars))
	}

	// Rally (Season 2, S6): others in the fight raise your raid damage, and
	// the extra is booked to them (M1).
	ralliers, err := rallying(tx, raidIdx, h.UserID, h.At)
	if err != nil {
		return err
	}
	var rallyExtra int64
	if rally := game.Rally(len(ralliers)); rally > 0 {
		rallyExtra = int64(float64(rd) * rally)
		rd += rallyExtra
	}

	// Knocked out: the raid boss is out of reach until it dies (or a
	// Medkit); the player's own boss isn't.
	plain := rd // the message's own damage (echoes in, bites out), for Aftershock
	rd += bites
	arrived, err := raidArrived(tx, raidIdx, h.At)
	if err != nil {
		return err
	}
	if vit.out || !arrived { // or the next raid boss isn't here yet (T6)
		rd, plain, rallyExtra = 0, 0, 0
	}
	own := plain // what poison works on (T1): the message's own damage
	// Rally's extra goes under the names of those rallying, in equal parts
	// (the Season 2 review, M1): on the boss card, in the top three and in
	// their loot luck. The hitter keeps the rest, and the killing blow.
	// Vorpal and Thunderclap's slices are marked: they don't count towards
	// the next boss's size (R3).
	parts := []credit{{id: h.UserID, dmg: rd, slice: min(bites, rd)}}
	if rallyExtra > 0 {
		each := rallyExtra / int64(len(ralliers))
		for _, r := range ralliers {
			parts = append(parts, credit{id: r.id, dmg: each})
			parts[0].dmg -= each
		}
	}
	if rd > 0 { // a message that hit the raid boss, for the awards (M2)
		if err := raidStat(tx, raidIdx, h.UserID, `msgs = msgs + 1, best = MAX(best, ?)`, rd); err != nil {
			return err
		}
		// and the daily jobs (M6)
		if err := jobDone(tx, h.UserID, game.JobRaidMsgs, 1, h.At); err != nil {
			return err
		}
		if crit {
			if err := jobDone(tx, h.UserID, game.JobRaidCrits, 1, h.At); err != nil {
				return err
			}
		}
	}
	res, err := dealRaidHit(tx, parts, true, rng, h.At)
	if err != nil {
		return err
	}
	// What Overheat held back never hit the raid boss (R4): the feed and
	// the ledger count what got through, and the feed says it overheated.
	if res.overheat > 0 {
		rd = max(0, rd-res.overheat)
		special = append(special, "overheat")
	}
	// Lifesteal heals on what landed, not on damage lost past a kill (B7).
	if err := heal(tx, h.UserID, game.Heal(res.landed, raidBoss.HP, vit.max, lr), h.At); err != nil {
		return err
	}
	kills, err := dealLadder(tx, h.UserID, ld, rng, h.At)
	if err != nil {
		return err
	}
	if megaVorpal || ladderVorpal {
		// The first kill was the hit above; the rest go down outright. Once
		// past the wall, it stops at the past-the-wall count.
		extra, err := forceLadderKills(tx, h.UserID,
			game.VorpalKillCount(megaVorpal, p.pastWall())-1,
			game.VorpalKillCount(megaVorpal, true)-1, rng, h.At)
		if err != nil {
			return err
		}
		ld += extra
		ldVorpal += extra
	}
	// Aftershock: killing your own boss hits the raid boss again.
	if lo.Aftershock && kills > 0 && plain > 0 {
		landed, err := dealRaidAs(tx, h.UserID, plain, true, rng, h.At)
		if err != nil {
			return err
		}
		if err := heal(tx, h.UserID, game.Heal(landed, raidBoss.HP, vit.max, lr), h.At); err != nil {
			return err
		}
		rd += plain
		own += plain
		special = append(special, "aftershock")
	}

	// The season ledger (M7): this message's damage by where it came from.
	if err := ledgerHit(tx, h.UserID, h.At, rd, ld, bites, rallyExtra, echoedR, echoedL, ldVorpal, crit, lcrit); err != nil {
		return err
	}

	// Poison ticks later for a share of the message's own damage, crits and
	// echoes in. Since the Season 2 review (T1) it isn't worked out on the
	// slices of the raid boss Vorpal and Thunderclap take, nor on the bosses
	// Vorpal kills outright: with a big poison build one Mega Vorpal was
	// taking 225% of a raid boss, and a Vorpal past the wall killing three.
	if lo.PoisonPct > 0 || lr.PoisonPct > 0 {
		// In floats: rd x PoisonPct overflowed int64 for hits past ~7e15 (B3).
		pr := int64(float64(own) * float64(lr.PoisonPct) / 100 * rm(game.TraitPoison))
		pl := int64(float64(ld-ldVorpal) * float64(lo.PoisonPct) / 100 * lm(game.TraitPoison))
		for i := int64(1); i <= PoisonTicks; i++ {
			tr, tl := pr/PoisonTicks, pl/PoisonTicks
			if i == PoisonTicks { // the remainder on the last tick
				tr, tl = pr-tr*(PoisonTicks-1), pl-tl*(PoisonTicks-1)
			}
			if tr+tl == 0 {
				continue
			}
			// Each tick knows which raid boss it's for (B3).
			if _, err := tx.Exec(`INSERT INTO poison (user, raid, ladder, due, seed, raid_idx) VALUES (?, ?, ?, ?, ?, ?)`,
				h.UserID, tr, tl, h.At.Add(time.Duration(i)*PoisonEvery).Unix(), tickSeed(h.MsgID, uint64(i)), raidIdx); err != nil {
				return err
			}
		}
	}

	// A lucky find.
	found := ""
	addFind := func(it game.Item, source string) error {
		if _, err := addItem(tx, h.UserID, it, source, h.At); err != nil {
			return err
		}
		if found != "" {
			found += ", "
		}
		found += it.Name()
		if _, err := tx.Exec(`INSERT INTO finds (user, kind, thing, name, at) VALUES (?, ?, ?, ?, ?)`,
			h.UserID, it.Kind, it.Thing, it.Name(), h.At.Unix()); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM finds WHERE at < ?`, h.At.Add(-keepFinds).Unix())
		return err
	}
	if lo.FindPct > 0 && rng.Float64()*100 < lo.FindPct {
		n := 1
		if lo.MegaLucky {
			n = 2
		}
		for range n {
			if err := addFind(game.RollExtra(rng, lo.SuperLucky, weapon.Cursed()), "a lucky find"); err != nil {
				return err
			}
		}
	}
	// Energy: the same kind of chance, for an artefact.
	if lo.ArtefactPct > 0 && rng.Float64()*100 < lo.ArtefactPct {
		if err := addFind(game.RollArtefact(rng), "a surge of energy"); err != nil {
			return err
		}
	}

	// Adrenaline no longer fills from chat (18 Dec 2026): artefacts hold
	// their cost of the bar while they run (reserves).
	chars := max(h.Chars, lo.MinChars) // Padding counts here too
	coins := 0
	if fx[game.EffectMidas] > 0 {
		coins = chars / game.MidasCharsPerCoin
	}
	if _, err := tx.Exec(`UPDATE users SET messages = messages + 1, crits = crits + ?, slopcoin = slopcoin + ?, last_msg_at = ? WHERE id = ?`,
		boolInt(crit), coins, h.At.Unix(), h.UserID); err != nil {
		return err
	}
	if err := ledger(tx, h.UserID, h.At, "msgs", 1, "coins:earned", int64(coins)); err != nil {
		return err
	}
	// The Vorpal dry streak: messages that rolled for it since the last one.
	if vorpalChance > 0 {
		q := `UPDATE users SET vorpal_dry = vorpal_dry + 1 WHERE id = ?`
		if vorpal {
			q = `UPDATE users SET vorpal_dry = 0 WHERE id = ?`
		}
		if _, err := tx.Exec(q, h.UserID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, vorpal, found, special, kind, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'hit', ?)`,
		h.UserID, h.Name, rd, ld, boolInt(crit), boolInt(vorpal || megaVorpal), found, strings.Join(special, ","), h.At.Unix())
	return err
}

// applyVoice deals a voice tick: the weapon and any artefact count, but no
// crits, weaknesses, unique effects, poison, finds or adrenaline, and it
// isn't a message. The tick's own ID seeds the ladder's variant and loot
// rolls, as a message's does.
func applyVoice(tx *sql.Tx, h Hit, lo, lr game.Loadout, raidBoss game.Boss, vit vitals, boost int) error {
	rng := rand.New(rand.NewPCG(h.MsgID, rngSalt))
	m := game.Msg{Chars: h.Chars}
	rd, _ := game.Damage(m, lr, 1, 1, boost) // lr: the raid boss's mutator's loadout
	ld, _ := game.Damage(m, lo, 1, 1, boost)
	if raidBoss.Mutator == game.Berserk {
		rd = int64(float64(rd) * game.BerserkMult)
	}
	idx, _, _, err := currentRaid(tx)
	if err != nil {
		return err
	}
	if ok, err := raidArrived(tx, idx, h.At); err != nil {
		return err
	} else if vit.out || !ok {
		rd = 0
	}
	landed, err := dealRaidAs(tx, h.UserID, rd, true, rng, h.At)
	if err != nil {
		return err
	}
	if err := heal(tx, h.UserID, game.Heal(landed, raidBoss.HP, vit.max, lr), h.At); err != nil {
		return err
	}
	if _, err := dealLadder(tx, h.UserID, ld, rng, h.At); err != nil {
		return err
	}
	if err := ledger(tx, h.UserID, h.At, "raid:voice", rd, "ladder:voice", ld); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, kind, at) VALUES (?, ?, ?, ?, 0, 'voice', ?)`,
		h.UserID, h.Name, rd, ld, h.At.Unix())
	return err
}

// ApplyPoison deals the poison ticks that are due and says how many.
func (s *Store) ApplyPoison(now time.Time) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT p.id, p.user, u.name, p.raid, p.ladder, p.kind, p.due, p.seed, p.raid_idx FROM poison p JOIN users u ON u.id = p.user
		WHERE p.due <= ? ORDER BY p.due, p.id`, now.Unix())
	if err != nil {
		return 0, err
	}
	type tick struct {
		id               int64
		user, name, kind string
		raid, ladder     int64
		due, seed        int64
		raidIdx          int // the raid boss it was queued on (-1: from before B3)
	}
	var ticks []tick
	for rows.Next() {
		var t tick
		if err := rows.Scan(&t.id, &t.user, &t.name, &t.raid, &t.ladder, &t.kind, &t.due, &t.seed, &t.raidIdx); err != nil {
			rows.Close()
			return 0, err
		}
		ticks = append(ticks, t)
	}
	rows.Close()
	if len(ticks) == 0 {
		return 0, nil
	}
	for _, t := range ticks {
		// Each tick's dice come from the message (or attack) that queued it
		// and the tick's number. They used to come from the row's ID, which
		// starts again at 1 whenever the queue empties, so the same few
		// rolls (and the same Legendary gun) came up over and over (B1).
		seed := uint64(t.seed)
		if seed == 0 { // queued before seeds were kept
			seed = uint64(tickSeed(uint64(t.id), uint64(t.due)))
		}
		rng := rand.New(rand.NewPCG(seed, rngSalt^0xbad))
		if v, err := loadVitals(tx, t.user, now); err != nil {
			return 0, err
		} else if v.out {
			t.raid = 0
		}
		if idx, _, _, err := currentRaid(tx); err != nil {
			return 0, err
		} else if ok, err := raidArrived(tx, idx, now); err != nil {
			return 0, err
		} else if !ok {
			t.raid = 0 // the next raid boss isn't here yet (T6)
		} else if t.raidIdx >= 0 && t.raidIdx != idx {
			t.raid = 0 // queued on a raid boss that has since died (B3)
		}
		landed, err := dealRaidAs(tx, t.user, t.raid, t.kind != "thorns", rng, now)
		if err != nil {
			return 0, err
		}
		if _, err := dealLadder(tx, t.user, t.ladder, rng, now); err != nil {
			return 0, err
		}
		// Booked at what landed: a tick cut short by a kill only counts its
		// part (B6).
		if err := ledger(tx, t.user, now, "raid:"+t.kind, landed, "ladder:"+t.kind, t.ladder); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, kind, at) VALUES (?, ?, ?, ?, 0, ?, ?)`,
			t.user, t.name, landed, t.ladder, t.kind, now.Unix()); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`DELETE FROM poison WHERE id = ?`, t.id); err != nil {
			return 0, err
		}
	}
	if err := pruneHits(tx); err != nil {
		return 0, err
	}
	return len(ticks), tx.Commit()
}

// tickSeed mixes two numbers into a poison tick's seed (splitmix64), never 0.
func tickSeed(a, b uint64) int64 {
	x := a*0x9e3779b97f4a7c15 + b + 0x632be59bd9b4e019
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	x ^= x >> 31
	if x == 0 {
		x = 1
	}
	return int64(x)
}

// dealRaid hits the raid boss. Damage past a kill is lost (the Season 2
// review, T6: it used to carry on to the next boss, so one message or
// poison tick could kill several), and a new boss takes no damage until
// it arrives (raidArrival after the kill).
func dealRaid(tx *sql.Tx, user string, dmg int64, rng *rand.Rand, at time.Time) error {
	_, err := dealRaidAs(tx, user, dmg, true, rng, at)
	return err
}

// dealRaidAs is dealRaid; with attacks false, crossing a tenth sets off no
// attack. Thorns damage uses it (17 Dec 2026): it's itself a reply to an
// attack, and four Thorns each setting off the next attack knocked a raid
// boss from 90% to 30% in one second, its owner out and 8 bosses up their
// ladder past the wall. It returns the damage that landed.
func dealRaidAs(tx *sql.Tx, user string, dmg int64, attacks bool, rng *rand.Rand, at time.Time) (int64, error) {
	return dealRaidSplit(tx, []credit{{id: user, dmg: dmg}}, attacks, rng, at)
}

// credit is a share of a raid hit and whose name it goes under. slice is
// how much of it is Vorpal, Mega Vorpal or Thunderclap taking a fixed share
// of the boss (R3): luck, which shouldn't make the next boss bigger.
type credit struct {
	id    string
	dmg   int64
	slice int64
}

// dealRaidSplit is one hit on the raid boss booked to several players (Rally,
// M1): parts[0] is the hitter, who lands any killing blow. A hit bigger than
// the HP left is cut down evenly, the hitter taking what rounding leaves.
// It returns the damage that landed: none before the boss arrives, nothing
// past its last hit point and nothing past Overheat (R4).
func dealRaidSplit(tx *sql.Tx, parts []credit, attacks bool, rng *rand.Rand, at time.Time) (int64, error) {
	h, err := dealRaidHit(tx, parts, attacks, rng, at)
	return h.landed, err
}

// raidHit is what a hit on the raid boss did: the damage that landed, and
// how much Overheat held back (R4).
type raidHit struct {
	landed, overheat int64
}

// overheatOn says whether Overheat holds raid damage back (R4). A seam: most
// tests predate it; TestOverheat turns it on.
var overheatOn = true

// dealRaidHit is dealRaidSplit, saying how much Overheat held back too.
func dealRaidHit(tx *sql.Tx, parts []credit, attacks bool, rng *rand.Rand, at time.Time) (raidHit, error) {
	var res raidHit
	var total int64
	for _, c := range parts {
		total += c.dmg
	}
	if total <= 0 {
		return res, nil
	}
	raidIdx, raidDmg, boss, err := raidAt(tx, at)
	if err != nil {
		return res, err
	}
	if ok, err := raidArrived(tx, raidIdx, at); err != nil || !ok {
		return res, err
	}
	// Overheat (R4): each player's raid damage is capped at a share of the
	// boss's full hit points in any OverheatSecs; past that their gun has
	// overheated on the raid (their own boss still takes it all). Slices
	// cut through. A worn-out boss has nothing left to hold back.
	if overheatOn && raidDmg < boss.HP {
		_, _, full, err := currentRaid(tx)
		if err != nil {
			return res, err
		}
		limit := game.OverheatCap(full.HP)
		total = 0
		for i := range parts {
			held, err := overheat(tx, raidIdx, &parts[i], limit, at)
			if err != nil {
				return res, err
			}
			res.overheat += held
			total += parts[i].dmg
		}
		if total <= 0 {
			return res, nil
		}
	}
	// A tired boss may already have less HP than the damage on it: the next
	// hit kills it (it counts as 1 damage, so the finisher has a share).
	dealt := min(total, max(1, boss.HP-raidDmg))
	if dealt < total {
		left := dealt
		for i := len(parts) - 1; i > 0; i-- {
			parts[i].dmg = int64(float64(parts[i].dmg) * float64(dealt) / float64(total))
			left -= parts[i].dmg
		}
		parts[0].dmg = left
	}
	if slice := min(parts[0].slice, parts[0].dmg); slice > 0 {
		if _, err := tx.Exec(`UPDATE raids SET slices = slices + ? WHERE idx = ?`, slice, raidIdx); err != nil {
			return res, err
		}
	}
	for _, c := range parts {
		if c.dmg <= 0 {
			continue
		}
		if _, err := tx.Exec(`UPDATE users SET raid_dealt = raid_dealt + ? WHERE id = ?`, c.dmg, c.id); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`INSERT INTO raid_dmg (raid, user, dmg) VALUES (?, ?, ?)
			ON CONFLICT(raid, user) DO UPDATE SET dmg = dmg + excluded.dmg`, raidIdx, c.id, c.dmg); err != nil {
			return res, err
		}
	}
	// First Blood (M2): the first hit on this boss by a person.
	if _, err := tx.Exec(`UPDATE raids SET first_blood = ? WHERE idx = ? AND first_blood = ''
		AND NOT (SELECT bot FROM users WHERE id = ?)`, parts[0].id, raidIdx, parts[0].id); err != nil {
		return res, err
	}
	from := game.Step(boss.HP, raidDmg)
	raidDmg += dealt
	if raidDmg >= boss.HP {
		res.landed = dealt
		_, err := killRaid(tx, raidIdx, boss, parts[0].id, rng, at)
		return res, err
	}
	if _, err := tx.Exec(`UPDATE raids SET dmg = ? WHERE idx = ?`, raidDmg, raidIdx); err != nil {
		return res, err
	}
	// Each tenth of its HP gone, it hits back: once a hit, at the deepest
	// threshold crossed (Season 2, S3; a Mega Vorpal used to set off five
	// sweeps at once).
	res.landed = dealt
	if to := game.Step(boss.HP, raidDmg); attacks && to > from {
		return res, bossAttack(tx, raidIdx, boss, to, rng, at)
	}
	return res, nil
}

// overheat cuts a player's part of a raid hit to what Overheat lets through
// (R4) and says how much it held back. Their heat (raid_dmg.heat) counts
// the damage that got through since the window opened (heat_at): a window
// opens with the first hit after the last one closed.
func overheat(tx *sql.Tx, raidIdx int, c *credit, limit int64, at time.Time) (int64, error) {
	plain := c.dmg - min(c.slice, c.dmg)
	if plain <= 0 {
		return 0, nil
	}
	var heat, heatAt int64
	err := tx.QueryRow(`SELECT heat, heat_at FROM raid_dmg WHERE raid = ? AND user = ?`, raidIdx, c.id).Scan(&heat, &heatAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if at.Unix()-heatAt >= game.OverheatSecs {
		heat, heatAt = 0, at.Unix()
	}
	through := min(plain, max(0, limit-heat))
	if _, err := tx.Exec(`INSERT INTO raid_dmg (raid, user, dmg, heat, heat_at) VALUES (?, ?, 0, ?, ?)
		ON CONFLICT(raid, user) DO UPDATE SET heat = excluded.heat, heat_at = excluded.heat_at`, raidIdx, c.id, heat+through, heatAt); err != nil {
		return 0, err
	}
	c.dmg -= plain - through
	return plain - through, nil
}

// raidArrived says whether raid boss idx has arrived at a moment: a new one
// comes raidArrival seconds after the last died (its started time).
func raidArrived(q querier, idx int, at time.Time) (bool, error) {
	var started int64
	err := q.QueryRow(`SELECT started FROM raids WHERE idx = ?`, idx).Scan(&started)
	return at.Unix() >= started, err
}

// chatTime says whether raid bosses age on chat time (R1). A seam: most
// tests predate it and use the wall clock; TestChatClock turns it on.
var chatTime = true

// chatClock is the chat clock (seconds) at a moment, and when the last
// message from a person was.
func chatClock(q querier, at time.Time) (now, last int64, err error) {
	v, ok, err := getMeta(q, "chat_clock")
	if err != nil {
		return 0, 0, err
	}
	if !ok { // never set: the wall clock
		return at.Unix(), at.Unix(), nil
	}
	var clock int64
	if _, err := fmt.Sscanf(v, "%d,%d", &clock, &last); err != nil {
		return 0, 0, fmt.Errorf("meta chat_clock %q: %w", v, err)
	}
	return game.ChatClock(clock, last, at.Unix()), last, nil
}

func setChatClock(q querier, clock, last int64) error {
	return setMeta(q, "chat_clock", fmt.Sprintf("%d,%d", clock, last))
}

// tickChatClock moves the chat clock on for a message from a person at a
// moment: by the gap since the last one, ChatGapSecs at most.
func tickChatClock(q querier, at time.Time) error {
	clock, last, err := chatClock(q, at)
	if err != nil || at.Unix() <= last {
		return err
	}
	return setChatClock(q, clock, at.Unix())
}

// raidAge is how old raid boss idx is at a moment, in seconds of chat time
// (R1; the wall clock with chatTime off). It's what tiring and sizing go by.
func raidAge(q querier, idx int, at time.Time) (int64, error) {
	var started, clockStart int64
	if err := q.QueryRow(`SELECT started, COALESCE(clock_start, started) FROM raids WHERE idx = ?`, idx).Scan(&started, &clockStart); err != nil {
		return 0, err
	}
	if !chatTime {
		return at.Unix() - started, nil
	}
	clock, _, err := chatClock(q, at)
	return clock - clockStart, err
}

// raidArrival is how long after a raid kill the next boss arrives (a seam:
// most tests have it arrive at once).
var raidArrival = func() int64 { return game.RaidArrivalSecs }

// dealLadder hits the player's own boss, likewise, and says how many of
// their bosses died.
func dealLadder(tx *sql.Tx, user string, dmg int64, rng *rand.Rand, at time.Time) (int, error) {
	p, err := loadPlayer(tx, user)
	if err != nil {
		return 0, err
	}
	kills := 0
	// Damage already past the boss's HP (after a rebalance lowered it)
	// kills it too and carries on, like the overflow of a big hit.
	for left := dmg; ; {
		boss := p.boss()
		dealt := min(left, max(0, boss.HP-p.ladderDmg))
		p.ladderDmg += dealt
		left -= dealt
		if p.ladderDmg < boss.HP {
			break
		}
		left += p.ladderDmg - boss.HP
		if err := killLadder(tx, p, boss, rng, at); err != nil {
			return kills, err
		}
		kills++
		p.ladder, p.ladderDmg, p.variant = p.ladder+1, 0, game.RollVariant(rng)
		p.traits = rollTraits(rng)
	}
	_, err = tx.Exec(`UPDATE users SET ladder = ?, ladder_variant = ?, ladder_traits = ?, ladder_dmg = ?, dealt = dealt + ? WHERE id = ?`,
		p.ladder, p.variant, p.traits.Encode(), p.ladderDmg, dmg, user)
	return kills, err
}

// forceLadderKills kills a player's next n ladder bosses outright (Vorpal's
// extra kills), loot and all, and returns the HP they had left. Past the
// wall it stops after pastN.
func forceLadderKills(tx *sql.Tx, user string, n, pastN int, rng *rand.Rand, at time.Time) (int64, error) {
	var total int64
	for i := range n {
		p, err := loadPlayer(tx, user)
		if err != nil {
			return 0, err
		}
		if p.pastWall() && i >= pastN {
			break
		}
		left := max(0, p.boss().HP-p.ladderDmg)
		if _, err := dealLadder(tx, user, left, rng, at); err != nil {
			return 0, err
		}
		total += left
	}
	return total, nil
}

// raidAt is the raid boss at a moment: its number, the damage on it, and
// the boss as it is then (tired, if it's old enough).
func raidAt(q querier, at time.Time) (int, int64, game.Boss, error) {
	idx, dmg, b, err := currentRaid(q)
	if err != nil {
		return idx, dmg, b, err
	}
	age, err := raidAge(q, idx, at)
	if err != nil {
		return idx, dmg, b, err
	}
	return idx, dmg, b.Tired(age), nil
}

// rallier is someone raising a player's Rally.
type rallier struct{ id, name string }

// rallying is who counts towards a player's Rally on raid idx ("" for
// everyone in it; Season 2, S6): each other person (not a bot) who has
// hurt the boss, isn't knocked out and has chatted in the last
// game.RallyWindow. game.Rally turns them into the bonus.
func rallying(q querier, idx int, user string, at time.Time) ([]rallier, error) {
	rows, err := q.Query(`SELECT u.id, u.name, u.out, u.hp_at FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? AND r.dmg > 0 AND r.user != ? AND u.bot = 0 AND u.last_msg_at >= ? ORDER BY r.dmg DESC, u.name`,
		idx, user, at.Unix()-game.RallyWindow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rallier
	for rows.Next() {
		var r rallier
		var ko bool
		var koAt int64
		if err := rows.Scan(&r.id, &r.name, &ko, &koAt); err != nil {
			return nil, err
		}
		if !game.StillOut(ko, koAt, at.Unix()) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// currentRaid is the raid boss now: its number, the damage on it, and the
// boss as it spawned (raidAt has it as it is now).
func currentRaid(q querier) (int, int64, game.Boss, error) {
	var idx int
	var dmg int64
	var v game.Variant
	var power float64
	var traits string
	var mut game.Mutator
	err := q.QueryRow(`SELECT idx, dmg, variant, power, traits, mutator FROM raids WHERE ended IS NULL ORDER BY idx DESC LIMIT 1`).Scan(&idx, &dmg, &v, &power, &traits, &mut)
	b := game.Raid(idx).With(v).Scaled(power).Mutated(mut)
	b.Traits = game.ParseTraits(traits)
	return idx, dmg, b, err
}

// tierOf is the weapon tier a player's drops get: the ladder boss they're on.
func tierOf(q querier, user string) (int, error) {
	var ladder int
	err := q.QueryRow(`SELECT ladder FROM users WHERE id = ?`, user).Scan(&ladder)
	return ladder + 1, err
}

// loadout is what a player's worn weapon and level add up to, and whether
// the weapon is cursed.
func loadout(q querier, user string) (game.Loadout, bool, error) {
	w, err := wornWeapon(q, user)
	if err != nil {
		return game.Loadout{}, false, err
	}
	var xp int64
	if err := q.QueryRow(`SELECT xp FROM users WHERE id = ?`, user).Scan(&xp); err != nil {
		return game.Loadout{}, false, err
	}
	lo := game.LoadoutOf(w)
	lo.LevelMult = game.LevelMult(game.Level(xp))
	return lo, w.Cursed(), nil
}

// killRaid ends raid idx: everyone who hit it rolls loot by their share of
// the damage (a variant's luck on top), the finisher (whose hit killed it)
// gets one extra more, and the next boss arrives, perhaps as a variant. It
// returns the next boss.
func killRaid(tx *sql.Tx, idx int, boss game.Boss, finisher string, rng *rand.Rand, at time.Time) (game.Boss, error) {
	var firstBlood string
	var wasMut game.Mutator
	if err := tx.QueryRow(`SELECT first_blood, mutator FROM raids WHERE idx = ?`, idx).Scan(&firstBlood, &wasMut); err != nil {
		return game.Boss{}, err
	}
	// Only those who hurt it (a Medic's revives alone make a row too).
	rows, err := tx.Query(`SELECT r.user, u.name, r.dmg, u.bot, r.msgs, r.best, r.revives, r.sweeps FROM raid_dmg r JOIN users u ON u.id = r.user
		WHERE r.raid = ? AND r.dmg > 0 ORDER BY r.dmg DESC, r.user`, idx)
	if err != nil {
		return game.Boss{}, err
	}
	type hitter struct {
		id, name string
		dmg      int64
		bot      bool
	}
	var hitters []hitter
	var fighters []fighter // people, for the awards
	var total int64
	for rows.Next() {
		var h hitter
		var f fighter
		if err := rows.Scan(&h.id, &h.name, &h.dmg, &h.bot, &f.msgs, &f.best, &f.revives, &f.sweeps); err != nil {
			rows.Close()
			return game.Boss{}, err
		}
		hitters = append(hitters, h)
		total += h.dmg
		if !h.bot {
			f.id, f.name, f.dmg, f.first = h.id, h.name, h.dmg, h.id == firstBlood
			fighters = append(fighters, f)
		}
	}
	rows.Close()
	awards := raidAwards(fighters)
	if len(fighters) >= game.BigKillPlayers { // a daily job (M6)
		for _, f := range fighters {
			if err := jobDone(tx, f.id, game.JobBigKill, 1, at); err != nil {
				return game.Boss{}, err
			}
		}
	}
	// Last Man Standing (M3): everyone still on their feet at the kill.
	if wasMut == game.LastMan {
		for _, f := range fighters {
			v, err := loadVitals(tx, f.id, at)
			if err != nil {
				return game.Boss{}, err
			}
			if !v.out {
				awards = append(awards, Award{Award: AwardLastMan, Name: f.name, ID: f.id})
			}
		}
	}

	var top []TopHit
	var drops []Drop
	// A boss dead inside ten minutes of arriving pays a quarter of the XP
	// (T8). Ten minutes of chat time (R1), like its age.
	age, err := raidAge(tx, idx, at)
	if err != nil {
		return game.Boss{}, err
	}
	fast := age < game.FastKillSecs
	// How it ended (R2): killed, wounded or got away, by the share of it as
	// it spawned that players took off.
	var size float64
	var was game.Variant
	var slices int64
	if err := tx.QueryRow(`SELECT power, variant, slices FROM raids WHERE idx = ?`, idx).Scan(&size, &was, &slices); err != nil {
		return game.Boss{}, err
	}
	spawned := game.Raid(idx).With(was).Scaled(size).Mutated(wasMut)
	done := 1.0
	if spawned.HP > 0 {
		done = math.Min(1, float64(total)/float64(spawned.HP))
	}
	outcome := game.OutcomeOf(done)
	if outcome == game.Escaped {
		awards = nil // nothing is paid for a boss that got away
	}
	// The highest level among the hitters, for the catch-up XP.
	levels := map[string]int{}
	topLevel := 1
	for _, h := range hitters {
		var xp int64
		if err := tx.QueryRow(`SELECT xp FROM users WHERE id = ?`, h.id).Scan(&xp); err != nil {
			return game.Boss{}, err
		}
		levels[h.id] = game.Level(xp)
		topLevel = max(topLevel, levels[h.id])
	}
	rank := 0 // among people: a bot never takes a top-three bonus from one
	for i, h := range hitters {
		if i < 3 {
			top = append(top, TopHit{h.name, h.dmg})
		}
		lo, cursed, err := loadout(tx, h.id)
		if err != nil {
			return game.Boss{}, err
		}
		tier, err := tierOf(tx, h.id)
		if err != nil {
			return game.Boss{}, err
		}
		// Everyone who hit it gets the same XP, the top three people a
		// little more, anyone far behind double.
		place := -1
		if !h.bot {
			place = rank
			rank++
		}
		xp := outcome.XP(game.KillXP(place, levels[h.id], topLevel, fast), done)
		if _, err := tx.Exec(`UPDATE users SET xp = xp + ? WHERE id = ?`, xp, h.id); err != nil {
			return game.Boss{}, err
		}
		// A boss that got away gives one extra each and nothing more: no
		// weapon, and no Finisher or award extras (R2).
		if outcome == game.Escaped {
			for _, it := range game.EscapedLoot(rng, cursed) {
				if _, err := addItem(tx, h.id, it, boss.Name, at); err != nil {
					return game.Boss{}, err
				}
				drops = append(drops, dropOf(h.name, it))
			}
			continue
		}
		loot := game.RaidLoot(rng, float64(h.dmg)/float64(total), lo.Trophy, boss, cursed, tier)
		if h.id == finisher {
			// Finisher (16 Dec 2026, review 3): the killing blow, one extra more.
			loot = append(loot, game.RollExtra(rng, true, cursed))
		}
		for _, a := range awards { // and one more for each award (M2)
			if a.ID == h.id {
				loot = append(loot, game.RollExtra(rng, true, cursed))
			}
		}
		for _, it := range loot {
			if _, err := addItem(tx, h.id, it, boss.Name, at); err != nil {
				return game.Boss{}, err
			}
			drops = append(drops, dropOf(h.name, it))
		}
	}
	// Named in the kill post, unless a bot or someone on autopilot (the user:
	// they're only mentioned for Mythic+ raid loot).
	finishedBy := ""
	if q, err := isQuiet(tx, finisher); err != nil {
		return game.Boss{}, err
	} else if !q {
		finishedBy, _ = playerName(tx, finisher)
	}
	// A dead boss's dmg is its hit points as it spawned, not what was left
	// of it after tiring (B5), so the season's biggest boss reads true.
	if _, err := tx.Exec(`UPDATE raids SET dmg = ?, ended = ? WHERE idx = ?`, spawned.HP, at.Unix(), idx); err != nil {
		return game.Boss{}, err
	}
	if err := reviveAll(tx, at); err != nil {
		return game.Boss{}, err
	}
	// The wall moves by how it ended (R2): from here on it carries on from
	// where it stands, a kill at a time.
	wall, err := wallAt(tx, idx)
	if err != nil {
		return game.Boss{}, err
	}
	if err := setMeta(tx, "wall_base", fmt.Sprintf("%d,%d", wall+outcome.WallMove(), idx+1)); err != nil {
		return game.Boss{}, err
	}
	// The next raid boss is sized by how this fight went (Season 2, S5):
	// how long it took, and how much damage players did, in sizes of a
	// plain boss of this size (R3, B2: a Mecha killed on time shows the
	// players can take twice the boss), leaving out Vorpal and Thunderclap's
	// slices (R3: luck shouldn't make the next boss bigger).
	plain := game.Raid(idx).Scaled(size).HP
	power := max(1, size*game.NextRaidSize(age, float64(max(0, total-slices))/float64(plain)))
	power = min(power, game.HPCap/(game.RaidBaseHP*4)) // never near the int64 limit, even as a Void
	v := game.RollVariant(rng)
	if game.StrongRaid(idx + 1) {
		v = game.RollStrongVariant(rng)
	}
	traits := rollTraits(rng)
	mut := rollMutator(rng) // one in three bends the rules (M3)
	// It arrives a minute later (T6), and is counted from then, on the wall
	// clock and the chat clock.
	clock, _, err := chatClock(tx, at)
	if err != nil {
		return game.Boss{}, err
	}
	if _, err := tx.Exec(`INSERT INTO raids (idx, started, clock_start, variant, power, traits, mutator) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		idx+1, at.Unix()+raidArrival(), clock+raidArrival(), v, power, traits.Encode(), mut); err != nil {
		return game.Boss{}, err
	}
	next := game.Raid(idx + 1).With(v).Scaled(power).Mutated(mut)
	next.Traits = traits
	// Discord hears about every RaidPostEvery-th raid boss only (18 Dec
	// 2026, the user).
	loud := (idx+1)%game.RaidPostEvery == 0
	if err := addKill(tx, kill{"raid", idx, boss.Name, "", top, drops, loud, idx + 1, v, finishedBy, awards, outcome, done}, at); err != nil {
		return game.Boss{}, err
	}
	// The wall has moved on: bosses it made cheaper than the damage already
	// on them die now, loot and all.
	if _, err := catchUp(tx, at); err != nil {
		return game.Boss{}, err
	}
	return next, nil
}

// killLadder moves a player past their ladder boss with its loot. Ladder
// kills are never announced in Discord (15 Dec 2026, the user: with x1.05 a
// boss they come too often); raid kills still are.
func killLadder(tx *sql.Tx, p player, boss game.Boss, rng *rand.Rand, at time.Time) error {
	lo, cursed, err := loadout(tx, p.id)
	if err != nil {
		return err
	}
	if err := jobDone(tx, p.id, game.JobLadderKills, 1, at); err != nil { // a daily job (M6)
		return err
	}
	if lo.Midas {
		if _, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ?`,
			int64(game.MidasCoinsPerBoss*(p.ladder+1)), p.id); err != nil {
			return err
		}
	}
	fx, err := effects(tx, p.id, at)
	if err != nil {
		return err
	}
	// Second Wind is ready again after each of your own kills.
	if _, err := tx.Exec(`UPDATE users SET second_wind = 0 WHERE id = ? AND second_wind != 0`, p.id); err != nil {
		return err
	}
	var drops []Drop
	for _, it := range game.LadderLoot(rng, p.ladder, lo.Trophy, boss, cursed, boolInt(lo.Plunder)+boolInt(fx[game.EffectScavenge] > 0)) {
		if _, err := addItem(tx, p.id, it, boss.Name, at); err != nil {
			return err
		}
		drops = append(drops, dropOf(p.name, it))
	}
	return addKill(tx, kill{"ladder", p.ladder, boss.Name, p.id, []TopHit{{p.name, boss.HP}}, drops, false, -1, "", "", nil, "", 1}, at)
}

// kill is a boss kill to record. Next is the raid boss that came after a
// raid kill (-1 for none).
type kill struct {
	kind        string
	idx         int
	boss, user  string
	top         []TopHit
	drops       []Drop
	announce    bool
	nextIdx     int
	nextVariant game.Variant
	finisher    string // raid kills: who landed the killing blow ("" to leave unnamed)
	awards      []Award
	outcome     game.RaidOutcome // raid kills: killed, wounded or got away (R2)
	done        float64          // raid kills: the share of it players took off
}

func addKill(tx *sql.Tx, k kill, at time.Time) error {
	if k.top == nil {
		k.top = []TopHit{}
	}
	if k.drops == nil {
		k.drops = []Drop{}
	}
	if k.awards == nil {
		k.awards = []Award{}
	}
	t, _ := json.Marshal(k.top)
	d, _ := json.Marshal(k.drops)
	aw, _ := json.Marshal(k.awards)
	var u any
	if k.user != "" {
		u = k.user
	}
	_, err := tx.Exec(`INSERT INTO kills (kind, boss_idx, boss, user, top, drops, announce, next_idx, next_variant, finisher, awards, outcome, done, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.kind, k.idx, k.boss, u, string(t), string(d), boolInt(k.announce), k.nextIdx, k.nextVariant, k.finisher, string(aw), k.outcome, k.done, at.Unix())
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CatchUpLadders kills, at once, every ladder boss a player has already
// done more damage to than it has HP (after a rebalance lowers ladder HP),
// rather than waiting for their next message. It returns how many players
// moved.
func (s *Store) CatchUpLadders(now time.Time) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n, err := catchUp(tx, now)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// catchUp is CatchUpLadders inside a transaction.
func catchUp(tx *sql.Tx, now time.Time) (int, error) {
	wall, err := wallOf(tx)
	if err != nil {
		return 0, err
	}
	rows, err := tx.Query(`SELECT id, ladder, ladder_variant, ladder_dmg FROM users WHERE ladder_dmg > 0`)
	if err != nil {
		return 0, err
	}
	var due []string
	for rows.Next() {
		var id string
		var n int
		var v game.Variant
		var dmg int64
		if err := rows.Scan(&id, &n, &v, &dmg); err != nil {
			rows.Close()
			return 0, err
		}
		if dmg >= game.Ladder(n, wall).With(v).HP {
			due = append(due, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range due {
		h := fnv.New64a()
		h.Write([]byte(id))
		rng := rand.New(rand.NewPCG(uint64(now.Unix()), h.Sum64()))
		if _, err := dealLadder(tx, id, 0, rng, now); err != nil {
			return 0, err
		}
	}
	return len(due), nil
}

// rollTraits rolls a new boss's weaknesses and resistances (a seam: tests
// use neutral bosses unless they're testing traits).
// sweepKills is how many raid kills a raid boss's sweeps count for the
// early ramp (game.SweepRamp): its index. Tests pin it to full size.
var sweepKills = func(idx int) int { return idx }

var rollTraits = func(r game.RNG) game.Traits { return game.RollTraits(r) }

// rollMutator rolls a new raid boss's mutator (a seam: tests have none
// unless they're testing mutators).
var rollMutator = func(r game.RNG) game.Mutator { return game.RollMutator(r) }
