// Command slopmaster runs an idle boss game powered by Discord chat: every
// message in the game's channel hits the server's shared raid boss and the
// sender's own boss ladder for its length in characters. It follows
// evelyn's JSON message log; players open their page through Evelyn's /slop.
package main

import (
	"log"
	"net/http"
	"os"
	"sync"
	"time"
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
		channelID    = env("SLOPMASTER_CHANNEL", "848603390408654878") // #bot-garbage
		addr         = env("SLOPMASTER_ADDR", "127.0.0.1:6230")
		internalAddr = env("SLOPMASTER_INTERNAL_ADDR", "127.0.0.1:6231")
		linkKey      = os.Getenv("SLOPMASTER_LINK_KEY")
		debug        = os.Getenv("SLOPMASTER_DEBUG") == "1"
	)
	if linkKey == "" {
		log.Fatal("SLOPMASTER_LINK_KEY must be set")
	}
	store, err := OpenStore(dbPath)
	if err != nil {
		log.Fatalf("opening %s: %v", dbPath, err)
	}
	defer store.Close()

	mu := &sync.Mutex{}
	in := &Ingester{Path: logPath, GuildID: guildID, ChannelID: channelID}
	if err := ingest(store, in, mu); err != nil {
		log.Fatalf("ingesting %s: %v", logPath, err)
	}
	go func() {
		for range time.Tick(3 * time.Second) {
			if err := ingest(store, in, mu); err != nil {
				log.Printf("ingesting %s: %v", logPath, err)
			}
		}
	}()

	go func() {
		internal := &Internal{Store: store, Mu: mu, Now: time.Now, AllowDebug: debug}
		log.Printf("internal API on %s (debug %v)", internalAddr, debug)
		log.Fatal(http.ListenAndServe(internalAddr, internal))
	}()

	srv := NewServer(&Server{Store: store, LinkKey: []byte(linkKey), Mu: mu})
	log.Printf("serving on %s, channel %s", addr, channelID)
	log.Fatal(http.ListenAndServe(addr, srv))
}

// ingest deals the hits written to the log since last time.
func ingest(store *Store, in *Ingester, mu *sync.Mutex) error {
	mu.Lock()
	defer mu.Unlock()
	cur, ok, err := store.Cursor()
	if err != nil {
		return err
	}
	hits, next, err := in.Read(cur, !ok)
	if err != nil {
		return err
	}
	if !ok {
		log.Printf("first run: starting at byte %d of the log", next.Offset)
		return store.SetCursor(next)
	}
	if len(hits) == 0 && next == cur {
		return nil
	}
	if len(hits) > 0 {
		log.Printf("dealt %d hits", len(hits))
	}
	return store.Apply(hits, next)
}
