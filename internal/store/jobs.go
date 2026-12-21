package store

import (
	"database/sql"
	"time"

	"github.com/seventy-two/slopmaster/game"
)

// dailyJobs are a day's jobs (a seam: tests have none unless they're
// testing jobs, so job rewards don't land in their coin counts).
var dailyJobs = game.DailyJobs

// jobDone counts n more of kind towards today's daily jobs (M6) for a
// player, and pays out a job when it's finished: a personal one to the
// player, the group one to everyone who helped (and anyone who helps after
// it's done that day). Bots don't take jobs.
func jobDone(tx querier, user string, kind game.JobKind, n int, at time.Time) error {
	if n <= 0 {
		return nil
	}
	day := dealDay(at)
	jobs := dailyJobs(day)
	var bot bool
	checked := false
	for i, j := range jobs {
		if j.Kind != kind {
			continue
		}
		if !checked {
			if err := tx.QueryRow(`SELECT bot FROM users WHERE id = ?`, user).Scan(&bot); err != nil {
				return err
			}
			checked = true
		}
		if bot {
			return nil
		}
		var have int
		var paid bool
		if err := tx.QueryRow(`INSERT INTO jobs (day, job, user, n) VALUES (?, ?, ?, ?)
			ON CONFLICT(day, job, user) DO UPDATE SET n = n + excluded.n RETURNING n, paid`, day, i, user, n).Scan(&have, &paid); err != nil {
			return err
		}
		if !j.Group {
			if have >= j.Target && !paid {
				if err := payJob(tx, day, i, user, j.Reward, at); err != nil {
					return err
				}
			}
			continue
		}
		var total int
		if err := tx.QueryRow(`SELECT SUM(n) FROM jobs WHERE day = ? AND job = ?`, day, i).Scan(&total); err != nil {
			return err
		}
		if total < j.Target {
			continue
		}
		rows, err := tx.Query(`SELECT user FROM jobs WHERE day = ? AND job = ? AND paid = 0 AND n > 0`, day, i)
		if err != nil {
			return err
		}
		var unpaid []string
		for rows.Next() {
			var u string
			if err := rows.Scan(&u); err != nil {
				rows.Close()
				return err
			}
			unpaid = append(unpaid, u)
		}
		rows.Close()
		for _, u := range unpaid {
			if err := payJob(tx, day, i, u, j.Reward, at); err != nil {
				return err
			}
		}
	}
	return nil
}

// payJob pays a job's reward and marks it paid.
func payJob(tx querier, day string, job int, user string, rw game.Reward, at time.Time) error {
	if _, err := tx.Exec(`UPDATE jobs SET paid = 1 WHERE day = ? AND job = ? AND user = ?`, day, job, user); err != nil {
		return err
	}
	if rw.Coins > 0 {
		if _, err := tx.Exec(`UPDATE users SET slopcoin = slopcoin + ? WHERE id = ?`, rw.Coins, user); err != nil {
			return err
		}
		if err := ledger(tx, user, at, "coins:earned", rw.Coins); err != nil {
			return err
		}
	}
	for _, t := range rw.Things {
		if _, err := addItem(tx, user, game.Item{Kind: game.Things[t].Kind, Thing: t}, "a daily job", at); err != nil {
			return err
		}
	}
	return nil
}

// JobView is one of today's jobs as the page shows it.
type JobView struct {
	game.Job
	Have  int  `json:"have"`            // your part
	Total int  `json:"total,omitempty"` // the group job: everyone's
	Paid  bool `json:"paid,omitempty"`  // you've had the reward
}

// jobViews are today's jobs with a player's progress.
func jobViews(q querier, user string, now time.Time) ([]JobView, error) {
	day := dealDay(now)
	var out []JobView
	for i, j := range dailyJobs(day) {
		v := JobView{Job: j}
		err := q.QueryRow(`SELECT n, paid FROM jobs WHERE day = ? AND job = ? AND user = ?`, day, i, user).Scan(&v.Have, &v.Paid)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if j.Group {
			if err := q.QueryRow(`SELECT COALESCE(SUM(n), 0) FROM jobs WHERE day = ? AND job = ?`, day, i).Scan(&v.Total); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, nil
}
