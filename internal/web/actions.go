package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/seventy-two/slopmaster/game"
	"github.com/seventy-two/slopmaster/internal/store"
)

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

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return
	}
	s.writeState(w, user, "")
}

// timeline sends the logged-in player's own timeline: ?n= is how many
// entries (100 unless asked for more).
func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return
	}
	if user == "" {
		http.Error(w, "log in first", http.StatusUnauthorized)
		return
	}
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	if err != nil {
		n = 100
	}
	t, err := s.Store.Timeline(user, min(max(n, 1), 2000))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, t)
}

// writeState sends the game, with a message about the action just taken.
func (s *Server) writeState(w http.ResponseWriter, user, message string) {
	st, err := s.Store.State(user, s.Now())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, struct {
		*store.State
		Message string `json:"message,omitempty"`
	}{st, message})
}

// actionResult answers an action: the game and what happened, a 409 with
// the reason when the rules say no, or a 404 for someone else's item.
func (s *Server) actionResult(w http.ResponseWriter, user, msg string, err error) {
	if why, ok := store.IsRefused(err); ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"message": why})
		return
	}
	if errors.Is(err, store.ErrNotYours) {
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
		N     *int   `json:"n"` // one without it
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	n := 1
	if body.N != nil {
		n = *body.N
	}
	s.Mu.Lock()
	msg, err := s.Store.BuyMany(user, body.Thing, n, s.Now())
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

func (s *Server) potWeapons(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   int64       `json:"id"`    // one weapon, or 0:
		UpTo game.Rarity `json:"up_to"` // every one without power-ups up to this
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.PotWeapons(user, body.ID, body.UpTo)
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
