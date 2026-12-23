package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/seventy-two/slopmaster/internal/store"
	"github.com/seventy-two/slopmaster/internal/wiki"
)

// wiki sends every page of the wiki. Anyone can read it.
func (s *Server) wiki(w http.ResponseWriter, r *http.Request) {
	user, err := s.user(r)
	if err != nil {
		serverError(w, err)
		return
	}
	v, err := s.Store.Wiki(user)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, v)
}

// wikiHistory sends a page's versions (?slug=), without their text.
func (s *Server) wikiHistory(w http.ResponseWriter, r *http.Request) {
	h, err := s.Store.WikiHistory(r.URL.Query().Get("slug"))
	s.wikiResult(w, h, err)
}

// wikiVersion sends one version of a page (?slug=&version=) and the one before it.
func (s *Server) wikiVersion(w http.ResponseWriter, r *http.Request) {
	version, err := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, before, err := s.Store.WikiVersion(r.URL.Query().Get("slug"), version)
	s.wikiResult(w, map[string]any{"page": p, "before": before}, err)
}

// wikiBodyBytes is room for the longest page, escaped as JSON.
const wikiBodyBytes = 256 << 10

// wikiSave saves a page, or a new one (no slug), and answers with its slug.
func (s *Server) wikiSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		wiki.Page
		Base int64  `json:"base"`
		Note string `json:"note"`
	}
	user, ok := s.playerUpTo(w, r, &body, wikiBodyBytes)
	if !ok {
		return
	}
	s.Mu.Lock()
	slug, err := s.Store.SaveWiki(user, body.Page, body.Base, body.Note, s.Now())
	s.Mu.Unlock()
	s.wikiResult(w, map[string]string{"slug": slug}, err)
}

// wikiDelete takes a player's page off the wiki.
func (s *Server) wikiDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Slug string `json:"slug"`
		Base int64  `json:"base"`
	}
	user, ok := s.player(w, r, &body)
	if !ok {
		return
	}
	s.Mu.Lock()
	err := s.Store.DeleteWiki(user, body.Slug, body.Base, s.Now())
	s.Mu.Unlock()
	s.wikiResult(w, map[string]string{}, err)
}

// wikiResult sends v, or why not. It doesn't send the game's state or nudge
// open pages, as actionResult does: the wiki changes nothing in the game.
func (s *Server) wikiResult(w http.ResponseWriter, v any, err error) {
	if why, ok := store.IsRefused(err); ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"message": why})
		return
	}
	if errors.Is(err, store.ErrNotYours) {
		http.Error(w, "no such page", http.StatusNotFound)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, v)
}
