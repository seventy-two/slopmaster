package store

import (
	"database/sql"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
)

// rngSalt is mixed into each message's seed: a message always rolls the same.
const rngSalt = 0x5105_3a57e2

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
func (s *Store) Apply(hits []ingest.Hit, cur ingest.Cursor) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, h := range hits {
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

func applyHit(tx *sql.Tx, h ingest.Hit) error {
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
	grid := vit.grid
	lo = lo.WithGrid(grid)
	// A raid boss's mutator (M3) bends the rules for the raid hit only: lr is
	// the loadout it uses (Arena: the gun without its power-ups).
	mut := raidBoss.Mutator
	lr := lo
	if mut == game.Arena {
		lr = game.LoadoutOf(game.ArenaWeapon(weapon)).WithGrid(grid)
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
		if fx[game.EffectDeadeye] > 0 {
			l.AlwaysCrit = true
			l.CritDmgPct += game.DeadeyeCritDmg
		}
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
	// The Slop Grid's conditional damage: raid bosses (Giant Killer), your own
	// (Climber), either below a fifth of its HP (Finisher), and the first
	// message on each raid boss (First Strike).
	times := func(n int64, m float64) int64 { return int64(math.Round(float64(n) * m)) }
	if grid.Has(game.GiantKiller) {
		rd = times(rd, game.GiantKillerMult)
	}
	if grid.Has(game.Climber) {
		ld = times(ld, game.ClimberMult)
	}
	if grid.Has(game.Finisher) {
		if float64(raidBoss.HP-raidDmg) < game.FinisherBelow*float64(raidBoss.HP) {
			rd = times(rd, game.FinisherMult)
		}
		if float64(p.boss().HP-p.ladderDmg) < game.FinisherBelow*float64(p.boss().HP) {
			ld = times(ld, game.FinisherMult)
		}
	}
	if grid.Has(game.FirstStrike) && !vit.out {
		var before int
		if err := tx.QueryRow(`SELECT COALESCE(SUM(msgs), 0) FROM raid_dmg WHERE raid = ? AND user = ?`, raidIdx, h.UserID).Scan(&before); err != nil {
			return err
		}
		arrived, err := raidArrived(tx, raidIdx, h.At)
		if err != nil {
			return err
		}
		if before == 0 && arrived {
			rd *= 2
			special = append(special, "firststrike")
		}
	}
	lineRd, lineLd := rd, ld // what an echo repeats a share of
	var bites int64          // Thunderclap and Vorpal's slices of the raid boss
	var thunder int64        // Thunderclap's part of bites
	if lo.Thunder && rng.Float64() < game.ThunderChance {
		thunder = raidBoss.HP * game.ThunderPct / 100
		bites += thunder
		special = append(special, "thunder")
	}

	// Vorpal: the player's own boss and the next die outright (past the
	// wall: just the one), and the raid boss loses a quarter. One roll for
	// both, its chance going by both bosses' traits; by your own's alone
	// while the raid boss is out of reach (knocked out, or not here yet) or
	// its Arena rules Vorpal out.
	arrived, err := raidArrived(tx, raidIdx, h.At)
	if err != nil {
		return err
	}
	odds := func(onRaid bool) float64 {
		if !onRaid || vit.out || !arrived {
			return lm(game.TraitVorpal)
		}
		return game.VorpalMult(rm(game.TraitVorpal), lm(game.TraitVorpal))
	}
	vorpalOf := func(l game.Loadout) float64 {
		edge := 0.0
		if fx[game.EffectVorpal] > 0 {
			edge = game.VorpalEdgeChance
		}
		return l.VorpalOdds(edge)
	}
	vorpalChance, raidChance := vorpalOf(lo), vorpalOf(lr)
	vr, vm := rng.Float64(), odds(raidChance > 0)
	// How many Vorpals the message is, on each boss: its own, and its echoes'.
	raidVorpals := boolInt(raidChance > 0 && vr < raidChance*vm)
	ladderVorpals := boolInt(vorpalChance > 0 && vr < vorpalChance*vm)
	// Mega Vorpal: six of your bosses (two past the wall) and half the raid
	// boss.
	mr := 2.0
	if lo.MegaVorpal {
		mr = rng.Float64()
	}
	mm := odds(lr.MegaVorpal)
	raidMega := lr.MegaVorpal && mr < lr.MegaOdds()*mm
	megaVorpal := mr < lo.MegaOdds()*mm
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
	// Each echo has a small chance of its own to be a Vorpal (23 Dec 2026, the
	// user), hitting both bosses as the message's would. They add up, however
	// many there are. There's none for Mega Vorpal.
	echoVorpal := func() {
		if raidChance <= 0 && vorpalChance <= 0 {
			return
		}
		u := rng.Float64() / game.EchoVorpalShare
		onRaid, onLadder := boolInt(raidChance > 0 && u < raidChance*vm), boolInt(vorpalChance > 0 && u < vorpalChance*vm)
		raidVorpals += onRaid
		ladderVorpals += onLadder
		if onRaid+onLadder > 0 {
			special = append(special, "evorpal")
		}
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
		boon := echoBoon(rng, lo)
		if onR {
			sr := share
			if lr.MegaEcho {
				sr = 1
			}
			e := int64(float64(lineRd) * sr * boon * rm(game.TraitEcho))
			echoedR += e
		}
		if onL {
			sl := share
			if lo.MegaEcho {
				sl = 1
			}
			e := int64(float64(lineLd) * sl * boon * lm(game.TraitEcho))
			echoedL += e
		}
		special = append(special, "echo")
		echoVorpal()
	}

	// Critical Echo: a crit echoes in full.
	if lo.CritEcho && ((crit && !instagib) || lcrit) {
		loud := 1.0
		if grid.Has(game.LoudEcho) {
			loud = game.LoudEchoMult
		}
		if crit && !instagib {
			e := int64(float64(lineRd) * loud * rm(game.TraitEcho))
			echoedR += e
		}
		if lcrit {
			e := int64(float64(lineLd) * loud * lm(game.TraitEcho))
			echoedL += e
		}
		special = append(special, "echo")
		echoVorpal()
	}
	vorpals := max(raidVorpals, ladderVorpals)
	// A long dry streak makes them stronger (22 Dec 2026, the user).
	power, megaPower := 1.0, 1.0
	if vorpals > 0 || megaVorpal || raidMega {
		var dry, megaDry int64
		if err := tx.QueryRow(`SELECT vorpal_dry, mega_dry FROM users WHERE id = ?`, h.UserID).Scan(&dry, &megaDry); err != nil {
			return err
		}
		power, megaPower = game.VorpalPower(false, dry), game.VorpalPower(true, megaDry)
	}
	// Every one of them counts, up to the whole boss. The dry streak makes the
	// first Vorpal stronger; the rest are plain, so each adds 1 to the power.
	var megaBites int64 // Mega Vorpal's part of bites
	if raidMega || raidVorpals > 0 {
		var share, megaShare float64
		if raidMega {
			megaShare = min(1, game.VorpalRaidShare(true)*megaPower)
		}
		if raidVorpals > 0 {
			share = min(1-megaShare, game.VorpalRaidShare(false)*(power+float64(raidVorpals-1)))
		}
		megaBites = int64(float64(raidBoss.HP) * megaShare)
		bites += megaBites + int64(float64(raidBoss.HP)*share)
	}
	// Your own boss dies outright, before or past the wall; the extra kills
	// come after the hit lands. What Vorpal adds carries no poison (T1).
	var ldVorpal int64
	// How many bosses' worth it is, here and past the wall, and whose.
	var bars, pastBars float64
	// With both kinds, the ledger books it all to the bigger. More than one
	// plain Vorpal's worth is spent as a dry one's is.
	var ladderMega, carry bool
	if megaVorpal || ladderVorpals > 0 {
		before := ld
		if ladderVorpals > 0 {
			total := power + float64(ladderVorpals-1)
			bars = float64(game.VorpalKillCount(false, p.pastWall())) * total
			pastBars = float64(game.VorpalKillCount(false, true)) * total
			carry = total > 1
		}
		if megaVorpal {
			m := float64(game.VorpalKillCount(true, p.pastWall())) * megaPower
			ladderMega = m >= bars
			carry = megaPower > 1 || ladderVorpals > 0
			bars += m
			pastBars += float64(game.VorpalKillCount(true, true)) * megaPower
		}
		if hp := p.boss().HP; hp > 0 {
			bars -= float64(max(0, hp-p.ladderDmg)) / float64(hp) // spent on this one
		}
		ld = max(ld, p.boss().HP-p.ladderDmg)
		ldVorpal = ld - before
	}
	if megaVorpal || raidMega {
		special = append(special, "megavorpal")
	}

	// The echoes land on top of whatever Vorpal did.
	rd += echoedR
	ld += echoedL
	// Berserk: everyone does half as much again to the raid boss.
	if mut == game.Berserk {
		rd = int64(float64(rd) * game.BerserkMult)
	}
	gunRd := rd // what the gun did; the minimum below isn't poison's to multiply
	resizing, err := raidResizing(tx)
	if err != nil {
		return err
	}
	// Every message counts (R5): a person's message does at least a share
	// of the raid boss's full hit points for each character it counted.
	if !h.Bot || h.Shadow {
		_, _, full, err := currentRaid(tx)
		if err != nil {
			return err
		}
		least := game.MinRaidHit(full.HP, h.Chars)
		if resizing {
			least *= 100
		}
		rd = max(rd, least)
	}
	fill := 0.0 // how much of the hit is that minimum, not the gun
	if resizing {
		gunRd = rd
	} else if rd > gunRd {
		fill = 1 - float64(gunRd)/float64(rd)
	}

	// Rally (Season 2, S6): others in the fight raise your raid damage, and
	// the extra is booked to them (M1).
	ralliers, err := rallying(tx, raidIdx, h.UserID, h.At)
	if err != nil {
		return err
	}
	var rallyExtra int64
	if rally := grid.Rally(len(ralliers)); rally > 0 {
		rallyExtra = int64(float64(rd) * rally)
		rd += rallyExtra
		gunRd += int64(float64(gunRd) * rally)
	}

	// Knocked out: the raid boss is out of reach until it dies (or a
	// Medkit); the player's own boss isn't.
	plain := gunRd // the message's own damage (echoes in, bites and the minimum out), for Aftershock
	rd += bites
	if vit.out || !arrived { // or the next raid boss isn't here yet (T6)
		rd, plain, rallyExtra = 0, 0, 0
	}
	own := plain // what poison works on (T1): the message's own damage
	// Rally's extra goes under the names of those rallying, in equal parts
	// (the Season 2 review, M1): on the boss card, in the top three and in
	// their loot luck. The hitter keeps the rest, and the killing blow.
	// Vorpal and Thunderclap's slices are marked: they don't count towards
	// the next boss's size (R3).
	parts := []credit{{id: h.UserID, dmg: rd, slice: min(bites, rd), fill: fill}}
	if rallyExtra > 0 {
		each := rallyExtra / int64(len(ralliers))
		for _, r := range ralliers {
			parts = append(parts, credit{id: r.id, dmg: each, fill: fill})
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
	if rallyExtra > 0 { // each rallier's part, under their name
		for _, r := range ralliers {
			if err := bookRaidDmg(tx, raidIdx, r.id, []sourceDmg{{"rally", 1}}); err != nil {
				return err
			}
		}
	}
	// What Overheat held back never hit the raid boss (R4): the feed and
	// the ledger count what got through, and the feed says it overheated.
	if res.overheat > 0 {
		rd = max(0, rd-res.overheat)
		special = append(special, "overheat")
	}
	// Lifesteal heals on what landed, not on damage lost past a kill (B7),
	// but what Overheat held back still heals (21 Dec 2026, the user: an
	// overheated gun shouldn't stop Vampire).
	if err := heal(tx, h.UserID, game.Heal(res.landed+res.overheat, raidBoss.HP, vit.base, lr), h.At); err != nil {
		return err
	}
	kills, err := dealLadder(tx, h.UserID, ld, rng, h.At)
	if err != nil {
		return err
	}
	if megaVorpal || ladderVorpals > 0 {
		// The first kill was the hit above; the rest go down outright. Once
		// past the wall, it stops at the past-the-wall count.
		// A dry one, or several, carry on until their power is spent.
		var extra int64
		if carry {
			extra, err = vorpalCarry(tx, h.UserID, bars, pastBars, rng, h.At)
		} else {
			extra, err = forceLadderKills(tx, h.UserID,
				game.VorpalKillCount(ladderMega, p.pastWall())-1,
				game.VorpalKillCount(ladderMega, true)-1, rng, h.At)
		}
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
		if err := heal(tx, h.UserID, game.Heal(landed, raidBoss.HP, vit.base, lr), h.At); err != nil {
			return err
		}
		rd += plain
		own += plain
		special = append(special, "aftershock")
	}

	// The season ledger (M7): this message's damage by where it came from.
	if err := ledgerHit(tx, raidIdx, h.UserID, h.At, rd, ld, bites, megaBites, thunder, rallyExtra, echoedR, echoedL, ldVorpal, ladderMega, crit, lcrit); err != nil {
		return err
	}

	// Poison ticks later for a share of the message's own damage, crits and
	// echoes in. Since the Season 2 review (T1) it isn't worked out on the
	// slices of the raid boss Vorpal and Thunderclap take, nor on the bosses
	// Vorpal kills outright: with a big poison build one Mega Vorpal was
	// taking 225% of a raid boss, and a Vorpal past the wall killing three.
	if lo.PoisonPct > 0 || lr.PoisonPct > 0 {
		// In floats: rd x PoisonPct overflowed int64 for hits past ~7e15 (B3).
		pr := int64(float64(own) * float64(lr.PoisonPct) / 100 * lr.PoisonMult() * rm(game.TraitPoison))
		pl := int64(float64(ld-ldVorpal) * float64(lo.PoisonPct) / 100 * lo.PoisonMult() * lm(game.TraitPoison))
		ticks := int64(PoisonTicks)
		if grid.Has(game.Lingering) {
			ticks *= 2
		}
		for i := int64(1); i <= ticks; i++ {
			tr, tl := pr/ticks, pl/ticks
			if i == ticks { // the remainder on the last tick
				tr, tl = pr-tr*(ticks-1), pl-tl*(ticks-1)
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
		coins = int(grid.CoinsFor(int64(chars / game.MidasCharsPerCoin)))
	}
	if _, err := tx.Exec(`UPDATE users SET messages = messages + 1, crits = crits + ?, slopcoin = slopcoin + ?, last_msg_at = ? WHERE id = ?`,
		boolInt(crit), coins, h.At.Unix(), h.UserID); err != nil {
		return err
	}
	if err := ledger(tx, h.UserID, h.At, "msgs", 1, "coins:earned", int64(coins)); err != nil {
		return err
	}
	// The dry streaks: messages that rolled for one since the last.
	if lo.MegaVorpal {
		if err := countVorpal(tx, h.UserID, true, boolInt(megaVorpal || raidMega)); err != nil {
			return err
		}
	}
	if vorpalChance > 0 {
		if err := countVorpal(tx, h.UserID, false, vorpals); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, vorpal, found, special, kind, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'hit', ?)`,
		h.UserID, h.Name, rd, ld, boolInt(crit), boolInt(vorpals > 0 || megaVorpal), found, strings.Join(special, ","), h.At.Unix())
	return err
}

// echoBoon is what the Slop Grid does to one echo: Loud Echo makes it hit
// harder, and with Loaded Dice it rolls a crit of its own.
func echoBoon(rng *rand.Rand, lo game.Loadout) float64 {
	m := 1.0
	if lo.Grid.Has(game.LoudEcho) {
		m = game.LoudEchoMult
	}
	if lo.Grid.Has(game.LoadedDice) && rng.Float64()*100 < game.CritChance(lo) {
		m *= lo.CritDamageMult()
	}
	return m
}

// applyVoice deals a voice tick: the weapon and any artefact count, but no
// crits, weaknesses, unique effects, poison, finds or adrenaline, and it
// isn't a message. The tick's own ID seeds the ladder's variant and loot
// rolls, as a message's does.
func applyVoice(tx *sql.Tx, h ingest.Hit, lo, lr game.Loadout, raidBoss game.Boss, vit vitals, boost int) error {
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
	if err := heal(tx, h.UserID, game.Heal(landed, raidBoss.HP, vit.base, lr), h.At); err != nil {
		return err
	}
	if _, err := dealLadder(tx, h.UserID, ld, rng, h.At); err != nil {
		return err
	}
	if err := ledger(tx, h.UserID, h.At, "raid:voice", rd, "ladder:voice", ld); err != nil {
		return err
	}
	if err := bookRaidDmg(tx, idx, h.UserID, []sourceDmg{{"voice", landed}}); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO hits (user, name, raid, ladder, crit, kind, at) VALUES (?, ?, ?, ?, 0, 'voice', ?)`,
		h.UserID, h.Name, rd, ld, h.At.Unix())
	return err
}
