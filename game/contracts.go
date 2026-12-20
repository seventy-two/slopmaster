package game

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"strings"
)

// Daily jobs (the Season 2 review, M6, the user's yes): three small jobs a
// day next to the daily deal, the same for everyone and rolled from the
// date like the deal: two of your own and one the whole server fills
// together. Most players send under 100 messages a season and the game
// showed them no goal; a personal job takes 10 to 20 ordinary messages.
type Job struct {
	Kind   JobKind `json:"kind"`
	Target int     `json:"target"`
	Group  bool    `json:"group,omitempty"`
	Text   string  `json:"text"`
	Reward Reward  `json:"reward"`
}

// JobKind is what a job counts.
type JobKind string

const (
	JobRaidMsgs    JobKind = "raidmsg"    // messages that hit the raid boss
	JobRaidCrits   JobKind = "raidcrit"   // crits on the raid boss
	JobLadderKills JobKind = "ladderkill" // your own bosses killed
	JobBigKill     JobKind = "bigkill"    // raid kills with BigKillPlayers or more
	JobArtefacts   JobKind = "artefact"   // artefacts used
)

// BigKillPlayers is how many people a raid kill needs for JobBigKill.
const BigKillPlayers = 4

// Reward is what a job pays: slopcoin, or things.
type Reward struct {
	Coins  int64    `json:"coins,omitempty"`
	Things []string `json:"things,omitempty"`
	Text   string   `json:"text"`
}

// personalJobs and groupJobs are the jobs a day picks from.
var personalJobs = []Job{
	{Kind: JobRaidMsgs, Target: 15, Text: "Hit the raid boss with %d messages"},
	{Kind: JobRaidCrits, Target: 3, Text: "Land %d crits on the raid boss"},
	{Kind: JobLadderKills, Target: 2, Text: "Kill %d of your own bosses"},
	{Kind: JobBigKill, Target: 1, Text: "Be in a raid kill with %d or more players"},
	{Kind: JobArtefacts, Target: 2, Text: "Use %d artefacts"},
}

var groupJobs = []Job{
	{Kind: JobRaidMsgs, Target: 250, Text: "Everyone: hit the raid boss with %d messages"},
	{Kind: JobRaidCrits, Target: 30, Text: "Everyone: land %d crits on the raid boss"},
	{Kind: JobLadderKills, Target: 25, Text: "Everyone: kill %d of your own bosses"},
}

// personalRewards are what a personal job may pay (one picked a job).
var personalRewards = []Reward{
	{Coins: 500}, {Coins: 1000}, {Coins: 1500},
	{Things: []string{"redkey"}}, {Things: []string{"orangekey"}}, {Things: []string{"crowbar"}},
}

// GroupReward is what the group job pays everyone who helped.
var GroupReward = Reward{Things: []string{"artchest", "redkey"}}

// DailyJobs are a day's ("2026-12-19") three jobs: two personal, then the
// group one.
func DailyJobs(day string) []Job {
	h := fnv.New64a()
	h.Write([]byte("jobs:" + day))
	r := rand.New(rand.NewPCG(h.Sum64(), 0x10b5))
	p := r.Perm(len(personalJobs))
	jobs := []Job{personalJobs[p[0]], personalJobs[p[1]], groupJobs[r.IntN(len(groupJobs))]}
	jobs[2].Group = true
	for i := range jobs {
		if i < 2 {
			jobs[i].Reward = personalRewards[r.IntN(len(personalRewards))]
		} else {
			jobs[i].Reward = GroupReward
		}
		jobs[i].Reward.Text = jobs[i].Reward.Describe()
		n := jobs[i].Target
		if jobs[i].Kind == JobBigKill {
			n = BigKillPlayers
		}
		jobs[i].Text = fmt.Sprintf(jobs[i].Text, n)
	}
	return jobs
}

// Describe says what a reward is ("1,000 slopcoin", "an Artefact Chest and a Red Key").
func (rw Reward) Describe() string {
	if rw.Coins > 0 {
		return fmt.Sprintf("%s slopcoin", commaInt(rw.Coins))
	}
	out := ""
	for i, t := range rw.Things {
		if i > 0 {
			out += " and "
		}
		name := Things[t].Name
		if strings.ContainsRune("AEIOU", rune(name[0])) {
			out += "an " + name
		} else {
			out += "a " + name
		}
	}
	return out
}

// commaInt writes n with thousands commas.
func commaInt(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// PersonalRewardsText says what a personal job may pay, for Help.
func PersonalRewardsText() string {
	var lo, hi int64
	var things []string
	for _, rw := range personalRewards {
		if rw.Coins > 0 {
			if lo == 0 || rw.Coins < lo {
				lo = rw.Coins
			}
			hi = max(hi, rw.Coins)
		} else {
			things = append(things, rw.Describe())
		}
	}
	last := len(things) - 1
	return fmt.Sprintf("%s to %s slopcoin, %s or %s", commaInt(lo), commaInt(hi), strings.Join(things[:last], ", "), things[last])
}
