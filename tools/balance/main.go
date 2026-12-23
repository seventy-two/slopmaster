// Balance tries gun setups on real players' chat, to see what is too strong
// and what is too weak.
//
//	balance tape -log evelyn.messages.jsonl -guild ID -bots IDS -out tapes.json
//	balance run -tapes tapes.json [-only text] [-out now.json] [-against before.json]
//
// A tape is when a player sent each message and how long it was, nothing
// else. A run plays every tape with every setup in setups.json through the
// game's own code, with the bosses held still, and prints a table. Keep a
// run's -out and pass it to a later one as -against to see what a rule
// change did.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"runtime/pprof"
	"strings"
	"sync"

	"github.com/seventy-two/slopmaster/game"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		log.Fatal("usage: balance tape|run [flags]")
	}
	switch os.Args[1] {
	case "tape":
		tapeMain(os.Args[2:])
	case "run":
		runMain(os.Args[2:])
	default:
		log.Fatalf("no command %q", os.Args[1])
	}
}

func readJSON(path string, v any) {
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		log.Fatalf("%s: %v", path, err)
	}
}

func runMain(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	tapesPath := fs.String("tapes", "tapes.json", "tapes to play")
	setupsPath := fs.String("setups", "", "setups to try (the built-in ones if empty)")
	only := fs.String("only", "", "only setups whose group or name has this in it")
	out := fs.String("out", "", "write the results here as JSON")
	against := fs.String("against", "", "an earlier run's -out to compare with")
	limit := fs.Int("msgs", 0, "play only this many beats of each tape (0: all)")
	repeat := fs.Int("repeat", 1, "play each tape this many times, with other dice")
	jobs := fs.Int("jobs", 4, "how many to run at once")
	dir := fs.String("dir", "/dev/shm", "where the throwaway databases go")
	prof := fs.String("cpuprofile", "", "write a CPU profile here")
	w := World{}
	fs.IntVar(&w.Boss, "boss", 128, "the player's own boss")
	fs.IntVar(&w.Wall, "wall", 75, "the ladder's wall")
	fs.IntVar(&w.Tier, "tier", 120, "the gun's tier")
	fs.IntVar(&w.Level, "level", 130, "the player's level")
	fs.Float64Var(&w.Raid, "raid", 248000, "the raid boss's size")
	fs.Parse(args)

	var tapes []Tape
	readJSON(*tapesPath, &tapes)
	setups, err := loadSetups(*setupsPath)
	if err != nil {
		log.Fatal(err)
	}
	var picked []Setup
	for _, s := range setups {
		if strings.Contains(strings.ToLower(s.Group+" "+s.Name), strings.ToLower(*only)) {
			picked = append(picked, s)
		}
	}
	tmp, err := os.MkdirTemp(*dir, "balance")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	if *prof != "" {
		f, err := os.Create(*prof)
		if err != nil {
			log.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}

	results := make([]Result, len(picked))
	type job struct{ setup, tape, round int }
	todo := make(chan job)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, s := range picked {
		results[i] = Result{Group: s.Group, Name: s.Name, Rarity: s.rarity(), Ladder: map[string]float64{}, Raid: map[string]float64{}, Players: make([]float64, len(tapes))}
	}
	tapeMsgs := make([][]int, len(picked))
	for i := range tapeMsgs {
		tapeMsgs[i] = make([]int, len(tapes))
	}
	for range *jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sub, err := os.MkdirTemp(tmp, "w")
			if err != nil {
				log.Fatal(err)
			}
			for j := range todo {
				t := tapes[j.tape]
				if *limit > 0 && len(t.Beats) > *limit {
					t.Beats = t.Beats[:*limit]
				}
				kills, msgs, dmg, err := run(sub, w, picked[j.setup], t, uint64(j.round*100+j.tape+1))
				if err != nil {
					os.RemoveAll(tmp)
					log.Fatalf("%s, player %s: %v", picked[j.setup].Name, t.Player, err)
				}
				mu.Lock()
				r := &results[j.setup]
				r.Kills += kills
				r.Msgs += msgs
				tapeMsgs[j.setup][j.tape] += msgs
				for k, n := range dmg {
					if src, ok := strings.CutPrefix(k, "ladder:"); ok {
						r.Ladder[src] += n
						r.Players[j.tape] += n
					} else {
						r.Raid[strings.TrimPrefix(k, "raid:")] += n
					}
				}
				mu.Unlock()
			}
		}()
	}
	for r := range *repeat {
		for s := range picked {
			for t := range tapes {
				todo <- job{s, t, r}
			}
		}
	}
	close(todo)
	wg.Wait()
	for i := range results { // to a message each
		r := &results[i]
		for _, m := range []map[string]float64{r.Ladder, r.Raid} {
			for k := range m {
				m[k] /= float64(max(1, r.Msgs))
			}
		}
		for t := range r.Players {
			r.Players[t] /= float64(max(1, tapeMsgs[i][t]))
		}
	}
	var before []Result
	if *against != "" {
		readJSON(*against, &before)
	}
	print(w, results, before)
	if *out != "" {
		b, _ := json.MarshalIndent(results, "", " ")
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

// print writes the table: damage against the group's first setup, and what
// share of it each source did.
func print(w World, rs, before []Result) {
	fmt.Printf("own boss %d: %.3g HP (wall %d); raid boss: %.3g HP; tier %d gun, level %d\n",
		w.Boss, float64(game.LadderHP(w.Boss, w.Wall)), w.Wall, float64(game.Raid(0).Scaled(w.Raid).HP), w.Tier, w.Level)
	old := map[string]Result{}
	for _, r := range before {
		old[r.Name] = r
	}
	group, base, raidBase := "", 0.0, 0.0
	for _, r := range rs {
		l, d := sum(r.Ladder), sum(r.Raid)
		if r.Group != group {
			group, base, raidBase = r.Group, l, d
			fmt.Printf("\n%-34s %8s %6s %6s %7s | %5s %5s %5s %5s %5s %5s | %6s\n", strings.ToUpper(group), "own/msg", "x", "raid x", "kills/k", "gun", "crit", "echo", "pois", "vorp", "thorn", "drops")
		}
		part := func(keys ...string) string {
			n := 0.0
			for _, k := range keys {
				n += r.Ladder[k]
			}
			if n == 0 {
				return "-"
			}
			return fmt.Sprintf("%.0f%%", 100*n/l)
		}
		fmt.Printf("%-34s %8.3g %6.2f %6.2f %7.1f | %5s %5s %5s %5s %5s %5s | %6.0f", r.Name, l, l/base, d/raidBase, 1000*float64(r.Kills)/float64(max(1, r.Msgs)),
			part("direct", "voice"), part("crit"), part("echo"), part("poison"), part("vorpal", "megavorpal"), part("thorns"), r.Rarity)
		if o, ok := old[r.Name]; ok {
			fmt.Printf("   was %.3g: own %+.0f%%, raid %+.0f%%", sum(o.Ladder), 100*(l/sum(o.Ladder)-1), 100*(d/math.Max(1, sum(o.Raid))-1))
		}
		fmt.Println()
	}
}
