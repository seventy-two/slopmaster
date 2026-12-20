package main

import (
	"compress/gzip"
	"embed"
	"encoding/json"
	"errors"
	"github.com/seventy-two/slopmaster/game"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed all:web
var webFiles embed.FS

const cookieName = "slop_sid"

// Server is the public site: the page, its API and the login link.
type Server struct {
	Store   *Store
	LinkKey []byte
	Now     func() time.Time // time.Now if nil (tests pin it)
	// Mu serialises game writes (ingest, equip) with each other.
	Mu *sync.Mutex
	// Hub pushes "changed" to open pages (GET /api/events).
	Hub *Hub
	// BossDir holds the roster's boss sprites, served at /bosses/ ("" for none).
	BossDir string

	mux *http.ServeMux
}

// NewServer wires up the public routes.
func NewServer(s *Server) *Server {
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Mu == nil {
		s.Mu = &sync.Mutex{}
	}
	if s.Hub == nil {
		s.Hub = NewHub()
	}
	static, _ := fs.Sub(webFiles, "web")
	s.mux = http.NewServeMux()
	s.mux.Handle("GET /", noCache(http.FileServerFS(static)))
	if s.BossDir != "" {
		s.mux.Handle("GET /bosses/", http.StripPrefix("/bosses/", http.FileServer(http.Dir(s.BossDir))))
	}
	s.mux.HandleFunc("GET /login", s.login)
	s.mux.HandleFunc("POST /api/logout", s.logout)
	s.mux.HandleFunc("GET /api/state", s.state)
	s.mux.HandleFunc("GET /api/help", s.help)
	s.mux.HandleFunc("GET /api/changes", s.changes)
	s.mux.HandleFunc("GET /api/season", s.season)
	s.mux.HandleFunc("GET /api/cast", s.cast)
	s.mux.Handle("GET /api/events", s.Hub)
	s.mux.HandleFunc("POST /api/use", s.use)
	s.mux.HandleFunc("POST /api/deactivate", s.deactivate)
	s.mux.HandleFunc("POST /api/unequip", s.unequip)
	s.mux.HandleFunc("POST /api/sell", s.sell)
	s.mux.HandleFunc("POST /api/buy", s.buy)
	s.mux.HandleFunc("POST /api/pot/add", s.potAdd)
	s.mux.HandleFunc("POST /api/pot/melt", s.potMelt)
	s.mux.HandleFunc("POST /api/exchange/list", s.list)
	s.mux.HandleFunc("POST /api/exchange/buy", s.buyListing)
	s.mux.HandleFunc("POST /api/exchange/withdraw", s.withdraw)
	// Review 3 (16 Dec 2026).
	s.mux.HandleFunc("POST /api/revive", s.revive)
	s.mux.HandleFunc("POST /api/extract", s.extract)
	s.mux.HandleFunc("POST /api/tryon", s.tryOn)
	s.mux.HandleFunc("POST /api/sellunknown", s.sellUnknown)
	s.mux.HandleFunc("POST /api/sellbare", s.sellBare)
	return s
}

// revive uses a Medkit on a knocked-out friend (body.user is their ID).
func (s *Server) revive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		User string `json:"user"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.Revive(user, body.User, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

// extract uses an Extractor: slot is the power-up to take out (from 0).
func (s *Server) extract(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   int64 `json:"id"`
		Slot int   `json:"slot"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.Extract(user, body.ID, body.Slot, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

// tryOn tries on one unidentified weapon (id), or all of them (id 0).
func (s *Server) tryOn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID int64 `json:"id"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.TryOn(user, body.ID, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

// sellUnknown sells every unidentified weapon up to a rarity.
func (s *Server) sellUnknown(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UpTo game.Rarity `json:"up_to"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.SellUnknown(user, body.UpTo)
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

// sellBare sells every bag weapon with no power-ups slotted.
func (s *Server) sellBare(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.SellBare(user)
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The page's JSON goes gzipped (B6, 19 Dec 2026: /api/state averaged
	// 223 KB, 1.8 GB a day, sent whole on every message). Not the event
	// stream, which has to flush as it goes.
	if r.URL.Path != "/api/events" && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		gw := &gzipJSON{ResponseWriter: w}
		defer gw.Close()
		w = gw
	}
	s.mux.ServeHTTP(w, r)
}

// gzipJSON gzips a response if it turns out to be JSON (decided when the
// header is written), and passes anything else through untouched.
type gzipJSON struct {
	http.ResponseWriter
	gz      *gzip.Writer
	decided bool
}

func (g *gzipJSON) WriteHeader(code int) {
	if !g.decided {
		g.decided = true
		h := g.Header()
		h.Add("Vary", "Accept-Encoding")
		if strings.HasPrefix(h.Get("Content-Type"), "application/json") && h.Get("Content-Encoding") == "" {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			g.gz = gzipPool.Get().(*gzip.Writer)
			g.gz.Reset(g.ResponseWriter)
		}
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipJSON) Write(b []byte) (int, error) {
	if !g.decided {
		g.WriteHeader(http.StatusOK)
	}
	if g.gz != nil {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

// Close finishes the gzip stream, if there is one.
func (g *gzipJSON) Close() {
	if g.gz != nil {
		g.gz.Close()
		gzipPool.Put(g.gz)
		g.gz = nil
	}
}

var gzipPool = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
	return w
}}

// noCache makes browsers check for a new page or script each time (the files
// are tiny), so a deploy shows up without a hard refresh.
func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

// login swaps a link from Evelyn's /slop for a session cookie.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	c, err := VerifyLink(s.LinkKey, r.URL.Query().Get("t"), s.Now())
	if err != nil {
		http.Redirect(w, r, "/?login="+url.QueryEscape("expired"), http.StatusSeeOther)
		return
	}
	s.Mu.Lock()
	err = s.Store.Join(c.User, c.Name)
	s.Mu.Unlock()
	if err != nil {
		serverError(w, err)
		return
	}
	token, err := s.Store.NewSession(c.User, s.Now())
	if err != nil {
		serverError(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/",
		MaxAge: int(SessionLife.Seconds()), HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "bad origin", http.StatusForbidden)
		return
	}
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.Store.EndSession(c.Value); err != nil {
			serverError(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) user(r *http.Request) (string, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return "", nil
	}
	return s.Store.SessionUser(c.Value, s.Now())
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return
	}
	s.writeState(w, user, "")
}

// writeState sends the game, with a message about the action just taken.
func (s *Server) writeState(w http.ResponseWriter, user, message string) {
	st, err := s.Store.State(user, s.Now())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, struct {
		*State
		Message string `json:"message,omitempty"`
	}{st, message})
}

// actionResult answers an action: the game and what happened, a 409 with
// the reason when the rules say no, or a 404 for someone else's item.
func (s *Server) actionResult(w http.ResponseWriter, user, msg string, err error) {
	if why, ok := isRefused(err); ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"message": why})
		return
	}
	if errors.Is(err, ErrNotYours) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	s.Hub.Notify() // gear shows in everyone's side bar
	s.writeState(w, user, msg)
}

func (s *Server) use(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID int64 `json:"id"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.Use(user, body.ID, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) sell(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID int64 `json:"id"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.Sell(user, body.ID)
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

// list puts a power-up on the Slop Exchange at a fixed price.
func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID    int64 `json:"id"`
		Price int64 `json:"price"`
		Hours int   `json:"hours"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.List(user, body.ID, body.Price, body.Hours, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

// exchangeAction runs a Store call on one listing.
func (s *Server) exchangeAction(do func(user string, id int64, now time.Time) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID int64 `json:"id"`
		}
		user, ok := s.player(w, r, &body)
		if !ok {
			return
		}
		s.Mu.Lock()
		msg, err := do(user, body.ID, s.Now())
		s.Mu.Unlock()
		s.actionResult(w, user, msg, err)
	}
}

// buyListing buys a listing at its price.
func (s *Server) buyListing(w http.ResponseWriter, r *http.Request) {
	s.exchangeAction(s.Store.BuyListing)(w, r)
}

// withdraw takes the seller's own listing down.
func (s *Server) withdraw(w http.ResponseWriter, r *http.Request) {
	s.exchangeAction(s.Store.Withdraw)(w, r)
}

func (s *Server) buy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Thing string `json:"thing"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.Buy(user, body.Thing, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) potAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Thing string `json:"thing"`
		N     int    `json:"n"` // 0: every copy
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.PotAdd(user, body.Thing, body.N, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) potMelt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind game.Kind `json:"kind"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.PotMelt(user, body.Kind, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) deactivate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Effect game.Effect `json:"effect"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.Deactivate(user, body.Effect, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) unequip(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Slot string `json:"slot"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.Unequip(user, body.Slot, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

// player checks a game action: same origin, logged in, a JSON body.
func (s *Server) player(w http.ResponseWriter, r *http.Request, body any) (string, bool) {
	if !sameOrigin(r) {
		http.Error(w, "bad origin", http.StatusForbidden)
		return "", false
	}
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return "", false
	}
	if user == "" {
		http.Error(w, "not logged in", http.StatusUnauthorized)
		return "", false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return "", false
	}
	return user, true
}

// sameOrigin refuses writes from other sites (the cookie is SameSite=Lax as well).
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("Sec-Fetch-Site") != "cross-site"
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	http.Error(w, "server error", http.StatusInternalServerError)
}

// Internal is the localhost-only API for Evelyn and for tests: the kills to
// announce, and a way to deal a made-up hit.
type Internal struct {
	Store *Store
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
			BossView
			Channel string `json:"channel"`
		}{b, ChannelName})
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
		h := Hit{MsgID: uint64(now.UnixNano()), UserID: body.User, Name: body.Name, Chars: body.Chars, Reply: body.Reply, At: now}
		if err := in.Store.Apply([]Hit{h}, cur); err != nil {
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

// help sends the help page's sections (see Help): the rules and odds only.
// The season's numbers have their own tab since Season 3 (U14, /api/season).
func (s *Server) help(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, Help())
}

// changes sends the changelog, newest first.
func (s *Server) changes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, Changelog)
}

// season sends the Season tab: scoreboard, ledger, past seasons, raid awards
// and the bestiary (U14).
func (s *Server) season(w http.ResponseWriter, r *http.Request) {
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return
	}
	sv, err := s.Store.SeasonData(user, s.Now())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, sv)
}

// cast sends the season's bosses as the viewer knows them (U8, U19).
func (s *Server) cast(w http.ResponseWriter, r *http.Request) {
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return
	}
	c, err := s.Store.Cast(user, s.Now())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, c)
}
