// Command slopmaster runs an idle boss game powered by Discord chat: every
// message in the game's channel hits the server's shared raid boss and the
// sender's own boss ladder for its length in characters. It follows
// evelyn's JSON message log; players open their page through Evelyn's /slop.
//
// The code is laid out as:
//
//   - game: the pure rules (damage, bosses, loot), no I/O
//   - internal/ingest: reading evelyn's message log and counting characters
//   - internal/store: the game's state in SQLite and every change to it
//   - internal/help: the Help and Changes pages' text
//   - internal/wiki: the Wiki's ready-made pages and their live numbers
//   - internal/web: the public site, its API and the internal API for Evelyn
//   - web: the page itself (HTML, CSS, ES modules, sprites), embedded here
//
// This package wires them together and runs the timers.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
	"github.com/seventy-two/slopmaster/internal/web"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	var (
		dbPath       = env("SLOPMASTER_DB", "slopmaster.db")
		logPath      = env("SLOPMASTER_LOG", "/root/evelyn.messages.jsonl")
		guildID      = env("SLOPMASTER_GUILD", "237647756049514498")
		channelID    = env("SLOPMASTER_CHANNEL", "848603390408654878") // #bot-garbage; "all" for every channel
		channelName  = env("SLOPMASTER_CHANNEL_NAME", "#bot-garbage")
		addr         = env("SLOPMASTER_ADDR", "127.0.0.1:6230")
		internalAddr = env("SLOPMASTER_INTERNAL_ADDR", "127.0.0.1:6231")
		linkKey      = os.Getenv("SLOPMASTER_LINK_KEY")
		debug        = os.Getenv("SLOPMASTER_DEBUG") == "1"
		rosterPath   = os.Getenv("SLOPMASTER_ROSTER")   // JSON game.Roster; placeholders if unset
		bossDir      = os.Getenv("SLOPMASTER_BOSS_DIR") // <id>.png and <id>-mecha.png sprites
		// Bots that play, by Discord user ID, comma-separated (Evelyn and Rosamund).
		bots = botSet(os.Getenv("SLOPMASTER_BOTS"))
	)
	store.ChannelName = channelName
	if channelID == "all" { // the whole server (9 Dec 2026, the user's ask)
		channelID = ""
	}
	if len(os.Args) > 1 && os.Args[1] == "newseason" {
		newSeasonMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "seed" {
		seedMain(dbPath, &ingest.Ingester{Path: logPath, GuildID: guildID, ChannelID: channelID, Bots: bots}, os.Args[2:])
		return
	}
	if linkKey == "" {
		log.Fatal("SLOPMASTER_LINK_KEY must be set")
	}
	if rosterPath != "" {
		if err := loadRoster(rosterPath); err != nil {
			log.Fatalf("roster %s: %v", rosterPath, err)
		}
		log.Printf("roster from %s", rosterPath)
	}
	if bossDir != "" {
		store.BossSprite = festive(bossSprites(bossDir), bossSprites(filepath.Join(bossDir, "xmas")), time.Now)
		store.BossAnim = festive(bossAnims(bossDir), bossAnims(filepath.Join(bossDir, "xmas")), time.Now)
		store.BossScene = bossScenes(bossDir)
		store.PetSprite = func(id string) string { return store.BossSprite(id, game.Normal) }
	}
	st, err := store.OpenStore(dbPath)
	if err != nil {
		log.Fatalf("opening %s: %v", dbPath, err)
	}
	defer st.Close()

	mu := &sync.Mutex{}
	hub := web.NewHub()
	in := &ingest.Ingester{Path: logPath, GuildID: guildID, ChannelID: channelID, Bots: bots}
	if _, err := ingestLog(st, in, mu); err != nil {
		log.Fatalf("ingesting %s: %v", logPath, err)
	}
	if n, err := st.EndWeaponListings(time.Now()); err != nil {
		log.Fatalf("ending weapon listings: %v", err)
	} else if n > 0 {
		log.Printf("took %d weapons off the Exchange", n)
	}
	if n, err := st.CatchUpLadders(time.Now()); err != nil {
		log.Fatalf("catching up ladders: %v", err)
	} else if n > 0 {
		log.Printf("caught up %d ladders", n)
	}
	// Check the log often (a stat is cheap) so hits reach the page while
	// people are still chatting; read it only when it has changed size.
	go func() {
		var lastSize int64 = -1
		for range time.Tick(250 * time.Millisecond) {
			info, err := os.Stat(logPath)
			if n, err := applyPoison(st, mu); err != nil {
				log.Printf("poison: %v", err)
			} else if n > 0 {
				hub.Notify()
			}
			mu.Lock()
			settled, serr := st.SettleExchange(time.Now())
			mu.Unlock()
			if serr != nil {
				log.Printf("exchange: %v", serr)
			} else if settled > 0 {
				hub.Notify()
			}
			if err != nil || info.Size() == lastSize {
				continue
			}
			lastSize = info.Size()
			n, err := ingestLog(st, in, mu)
			if err != nil {
				log.Printf("ingesting %s: %v", logPath, err)
				lastSize = -1 // try again
				continue
			}
			if n > 0 {
				hub.Notify()
			}
		}
	}()

	// The bots' gear, on autopilot.
	go func() {
		for range time.Tick(store.BotAutopilotEvery) {
			mu.Lock()
			n, err := st.RunBots(time.Now())
			mu.Unlock()
			if err != nil {
				log.Printf("bots: %v", err)
			}
			if n > 0 {
				hub.Notify()
			}
		}
	}()

	go func() {
		internal := &web.Internal{Store: st, Mu: mu, Hub: hub, Now: time.Now, AllowDebug: debug}
		log.Printf("internal API on %s (debug %v)", internalAddr, debug)
		log.Fatal(http.ListenAndServe(internalAddr, internal))
	}()

	srv := web.NewServer(&web.Server{Store: st, LinkKey: []byte(linkKey), Mu: mu, Hub: hub, BossDir: bossDir, Files: pageFiles()})
	log.Printf("serving on %s, channel %s", addr, channelID)
	log.Fatal(http.ListenAndServe(addr, srv))
}

// botSet reads a comma-separated list of bot user IDs.
func botSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, id := range strings.Split(s, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out[id] = true
		}
	}
	return out
}

// loadRoster reads who the bosses are from a JSON file.
func loadRoster(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var r game.Roster
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	return game.SetRoster(r)
}

// hatsOff is when Christmas 2026 ends: the start of New Year's Day. The page's
// own end is in web/index.html and web/js/xmas.js.
var hatsOff = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

// festive gives a boss's Christmas picture (the same file in the sprite
// folder's xmas folder, in a Santa hat) until hatsOff, and her usual one after
// it or where there's none.
func festive(usual, xmas func(string, game.Variant) string, now func() time.Time) func(string, game.Variant) string {
	return func(id string, v game.Variant) string {
		if now().Before(hatsOff) {
			if u := xmas(id, v); u != "" {
				return strings.Replace(u, "/bosses/", "/bosses/xmas/", 1)
			}
		}
		return usual(id, v)
	}
}

// bossSprites finds the boss pictures in dir: <id>.png, and <id>-<variant>.png
// for a variant's own art (mega, mecha, nuclear, void). A variant without
// its own picture shows the normal one, restyled on the page.
func bossSprites(dir string) func(string, game.Variant) string {
	// Each file's URL carries its modification time, so a redrawn sprite
	// isn't hidden behind a browser's cached copy.
	have := map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			have[e.Name()] = "/bosses/" + e.Name() + "?v=" + strconv.FormatInt(info.ModTime().Unix(), 36)
		}
	}
	return func(id string, v game.Variant) string {
		if u, ok := have[id+"-"+string(v)+".png"]; ok && v != game.Normal {
			return u
		}
		return have[id+".png"]
	}
}

// bossAnims finds the bosses with animation sheets (anim/<id>-idle.webp and the
// other clips in the sprite folder). A variant is a different picture, so it
// only moves if it has sheets of its own.
func bossAnims(dir string) func(string, game.Variant) string {
	have := map[string]string{}
	entries, _ := os.ReadDir(filepath.Join(dir, "anim"))
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), "-idle.webp")
		if info, err := e.Info(); ok && err == nil {
			have[id] = "/bosses/anim/" + id + "?v=" + strconv.FormatInt(info.ModTime().Unix(), 36)
		}
	}
	return func(id string, v game.Variant) string {
		if v != game.Normal {
			id += "-" + string(v)
		}
		return have[id]
	}
}

// bossScenes finds the backdrops painted for a boss (scene/<id>.png in the
// sprite folder). Variants have backdrops of their own, so they get none.
func bossScenes(dir string) func(string, game.Variant) string {
	have := map[string]string{}
	entries, _ := os.ReadDir(filepath.Join(dir, "scene"))
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".png")
		if info, err := e.Info(); ok && err == nil {
			have[id] = "/bosses/scene/" + e.Name() + "?v=" + strconv.FormatInt(info.ModTime().Unix(), 36)
		}
	}
	return func(id string, v game.Variant) string {
		if v != game.Normal {
			return ""
		}
		return have[id]
	}
}

// applyPoison deals the poison ticks that are due.
func applyPoison(st *store.Store, mu *sync.Mutex) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	return st.ApplyPoison(time.Now())
}

// ingestLog deals the hits written to the log since last time and says how many.
func ingestLog(st *store.Store, in *ingest.Ingester, mu *sync.Mutex) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	cur, ok, err := st.Cursor()
	if err != nil {
		return 0, err
	}
	hits, next, err := in.Read(cur, !ok)
	if err != nil {
		return 0, err
	}
	if !ok {
		log.Printf("first run: starting at byte %d of the log", next.Offset)
		return 0, st.SetCursor(next)
	}
	if len(hits) == 0 && next == cur {
		return 0, nil
	}
	return len(hits), st.Apply(hits, next)
}
