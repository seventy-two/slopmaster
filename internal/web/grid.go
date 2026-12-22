package web

import (
	"encoding/json"
	"net/http"

	"github.com/seventy-two/slopmaster/game"
)

// grid sends the Slop Grid as the viewer sees it: their board and everyone's pieces.
func (s *Server) grid(w http.ResponseWriter, r *http.Request) {
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return
	}
	v, err := s.Store.GridData(user)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, v)
}

// gridBoard sends the board itself, the same for everyone.
func (s *Server) gridBoard(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"board": json.RawMessage(game.GridJSON),
		"stats": game.GridStats, "abilities": game.GridAbilities, "classes": game.GridStarts,
		"mega_sphere": game.MegaSphereChance, "sphere_share": game.WoundedShare, "reset_price": game.GridResetPrice})
}

func (s *Server) gridPick(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Class string `json:"class"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.GridPick(user, body.Class)
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) gridWalk(w http.ResponseWriter, r *http.Request) {
	body := struct {
		To int `json:"to"`
	}{-1}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.GridWalk(user, body.To)
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}

func (s *Server) gridReset(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	msg, err := s.Store.GridReset(user, s.Now())
	s.Mu.Unlock()
	s.actionResult(w, user, msg, err)
}
