package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
)

// Internal is the localhost-only API for Evelyn and for tests: the kills to
// announce, and a way to deal a made-up hit.
type Internal struct {
	Store *store.Store
	Mu    *sync.Mutex
	Hub   *Hub // told about debug hits; may be nil
	Now   func() time.Time
	// AllowDebug turns on POST /debug/hit.
	AllowDebug bool
}

func (in *Internal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/raid":
		b, err := in.Store.RaidNow()
		if err != nil {
			serverError(w, err)
			return
		}
		id, err := in.Store.DBID()
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("X-Slop-DB", id)
		writeJSON(w, struct {
			store.BossView
			Channel string `json:"channel"`
		}{b, store.ChannelName})
	case r.Method == http.MethodGet && r.URL.Path == "/kills":
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		ks, err := in.Store.Announcements(after)
		if err != nil {
			serverError(w, err)
			return
		}
		id, err := in.Store.DBID()
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("X-Slop-DB", id)
		writeJSON(w, ks)
	case r.Method == http.MethodGet && r.URL.Path == "/news":
		// Boss rages and knockouts, for Evelyn's one-liners.
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		es, err := in.Store.News(after)
		if err != nil {
			serverError(w, err)
			return
		}
		id, err := in.Store.DBID()
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("X-Slop-DB", id)
		writeJSON(w, es)
	case r.Method == http.MethodPost && r.URL.Path == "/debug/hit" && in.AllowDebug:
		var body struct {
			User  string `json:"user"`
			Name  string `json:"name"`
			Chars int    `json:"chars"`
			Reply bool   `json:"reply"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.User == "" || body.Chars <= 0 {
			http.Error(w, "need user, name, chars", http.StatusBadRequest)
			return
		}
		in.Mu.Lock()
		defer in.Mu.Unlock()
		cur, ok, err := in.Store.Cursor()
		if err != nil || !ok {
			serverError(w, errors.Join(err, errors.New("no cursor yet")))
			return
		}
		now := in.Now()
		// A made-up message ID that stays clear of real ones' rolls.
		h := ingest.Hit{MsgID: uint64(now.UnixNano()), UserID: body.User, Name: body.Name, Chars: body.Chars, Reply: body.Reply, At: now}
		if err := in.Store.Apply([]ingest.Hit{h}, cur); err != nil {
			serverError(w, err)
			return
		}
		if in.Hub != nil {
			in.Hub.Notify()
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}
