package web

import (
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/seventy-two/slopmaster/internal/store"
)

const cookieName = "slop_sid"

// Server is the public site: the page, its API and the login link.
type Server struct {
	Store   *store.Store
	LinkKey []byte
	Now     func() time.Time // time.Now if nil (tests pin it)
	// Mu serialises game writes (ingest, equip) with each other.
	Mu *sync.Mutex
	// Hub pushes "changed" to open pages (GET /api/events).
	Hub *Hub
	// BossDir holds the roster's boss sprites, served at /bosses/ ("" for none).
	BossDir string
	// Files is the page itself (index.html, scripts, sprites), served at /:
	// the binary's embedded web folder (see the main package). Nil serves no
	// page, only the API (some tests).
	Files fs.FS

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
	s.mux = http.NewServeMux()
	if s.Files != nil {
		s.mux.Handle("GET /", noCache(http.FileServerFS(s.Files)))
	}
	if s.BossDir != "" {
		s.mux.Handle("GET /bosses/", http.StripPrefix("/bosses/", http.FileServer(http.Dir(s.BossDir))))
	}
	s.mux.HandleFunc("GET /login", s.login)
	s.mux.HandleFunc("POST /api/logout", s.logout)
	s.mux.HandleFunc("GET /api/state", s.state)
	s.mux.HandleFunc("GET /api/timeline", s.timeline)
	s.mux.HandleFunc("GET /api/help", s.help)
	s.mux.HandleFunc("GET /api/changes", s.changes)
	s.mux.HandleFunc("GET /api/season", s.season)
	s.mux.HandleFunc("GET /api/wiki", s.wiki)
	s.mux.HandleFunc("GET /api/wiki/history", s.wikiHistory)
	s.mux.HandleFunc("GET /api/wiki/version", s.wikiVersion)
	s.mux.HandleFunc("POST /api/wiki/save", s.wikiSave)
	s.mux.HandleFunc("POST /api/wiki/delete", s.wikiDelete)
	s.mux.HandleFunc("GET /api/cast", s.cast)
	s.mux.HandleFunc("GET /api/grid", s.grid)
	s.mux.HandleFunc("GET /api/grid/board", s.gridBoard)
	s.mux.HandleFunc("POST /api/grid/pick", s.gridPick)
	s.mux.HandleFunc("POST /api/grid/walk", s.gridWalk)
	s.mux.HandleFunc("POST /api/grid/reset", s.gridReset)
	s.mux.Handle("GET /api/events", s.Hub)
	s.mux.HandleFunc("POST /api/use", s.use)
	s.mux.HandleFunc("POST /api/deactivate", s.deactivate)
	s.mux.HandleFunc("POST /api/unequip", s.unequip)
	s.mux.HandleFunc("POST /api/sell", s.sell)
	s.mux.HandleFunc("POST /api/buy", s.buy)
	s.mux.HandleFunc("POST /api/pot/add", s.potAdd)
	s.mux.HandleFunc("POST /api/pot/weapons", s.potWeapons)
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

// noCache makes browsers check for a new page or script each time (the files
// are tiny), so a deploy shows up without a hard refresh.
func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

// player checks a game action: same origin, logged in, a JSON body.
func (s *Server) player(w http.ResponseWriter, r *http.Request, body any) (string, bool) {
	return s.playerUpTo(w, r, body, 4096)
}

// playerUpTo is player for a body of at most limit bytes.
func (s *Server) playerUpTo(w http.ResponseWriter, r *http.Request, body any, limit int64) (string, bool) {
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(body); err != nil {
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
