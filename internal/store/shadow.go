package store

import (
	"database/sql"
	"math/rand/v2"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
)

// BotShadow (Season 3, 20 Dec 2026, the user's ask): the bots that play
// keep pace with an average player, quietly. Their own Discord messages
// still count, and on top of them each person's message (or voice tick) is
// also a bot's, with a chance of one in the number of people who chatted in
// the last day, so each bot sends at least what an average player does, with
// the same message lengths. The damage is then the bot's own gear's, so a bot
// climbs and gears up like a middling player, not like the top few.
var BotShadow = true

// ShadowWindow is how far back a person's last message counts them as
// chatting, for BotShadow.
const ShadowWindow = 24 * time.Hour

// shadowHit gives each bot its shadow of a person's hit h, by chance.
func shadowHit(tx *sql.Tx, h ingest.Hit) error {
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
		sh := ingest.Hit{MsgID: seed, UserID: b.id, Name: b.name, Chars: h.Chars, Reply: h.Reply, At: h.At, Voice: h.Voice, Bot: true, Shadow: true}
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
