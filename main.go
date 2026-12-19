// Command slopmaster runs an idle boss game powered by Discord chat: every
// message in the game's channel hits the server's shared raid boss and the
// sender's own boss ladder for its length in characters. It follows
// evelyn's JSON message log; players open their page through Evelyn's /slop.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/seventy-two/slopmaster/game"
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
	ChannelName = channelName
	if channelID == "all" { // the whole server (9 Dec 2026, the user's ask)
		channelID = ""
	}
	if len(os.Args) > 1 && os.Args[1] == "newseason" {
		newSeasonMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "seed" {
		seedMain(dbPath, &Ingester{Path: logPath, GuildID: guildID, ChannelID: channelID, Bots: bots}, os.Args[2:])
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
		BossSprite = bossSprites(bossDir)
		PetSprite = func(id string) string { return BossSprite(id, game.Normal) }
	}
	store, err := OpenStore(dbPath)
	if err != nil {
		log.Fatalf("opening %s: %v", dbPath, err)
	}
	defer store.Close()

	mu := &sync.Mutex{}
	hub := NewHub()
	in := &Ingester{Path: logPath, GuildID: guildID, ChannelID: channelID, Bots: bots}
	if _, err := ingest(store, in, mu); err != nil {
		log.Fatalf("ingesting %s: %v", logPath, err)
	}
	if n, err := store.EndWeaponListings(time.Now()); err != nil {
		log.Fatalf("ending weapon listings: %v", err)
	} else if n > 0 {
		log.Printf("took %d weapons off the Exchange", n)
	}
	if n, err := store.CatchUpLadders(time.Now()); err != nil {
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
			if n, err := applyPoison(store, mu); err != nil {
				log.Printf("poison: %v", err)
			} else if n > 0 {
				hub.Notify()
			}
			mu.Lock()
			settled, serr := store.SettleExchange(time.Now())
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
			n, err := ingest(store, in, mu)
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
		for range time.Tick(BotAutopilotEvery) {
			mu.Lock()
			n, err := store.RunBots(time.Now())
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
		internal := &Internal{Store: store, Mu: mu, Hub: hub, Now: time.Now, AllowDebug: debug}
		log.Printf("internal API on %s (debug %v)", internalAddr, debug)
		log.Fatal(http.ListenAndServe(internalAddr, internal))
	}()

	srv := NewServer(&Server{Store: store, LinkKey: []byte(linkKey), Mu: mu, Hub: hub, BossDir: bossDir})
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

// applyPoison deals the poison ticks that are due.
func applyPoison(store *Store, mu *sync.Mutex) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	return store.ApplyPoison(time.Now())
}

// ingest deals the hits written to the log since last time and says how many.
func ingest(store *Store, in *Ingester, mu *sync.Mutex) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	cur, ok, err := store.Cursor()
	if err != nil {
		return 0, err
	}
	hits, next, err := in.Read(cur, !ok)
	if err != nil {
		return 0, err
	}
	if !ok {
		log.Printf("first run: starting at byte %d of the log", next.Offset)
		return 0, store.SetCursor(next)
	}
	if len(hits) == 0 && next == cur {
		return 0, nil
	}
	return len(hits), store.Apply(hits, next)
}
