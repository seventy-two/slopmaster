package web

import (
	"net/http"

	"github.com/seventy-two/slopmaster/internal/help"
)

// help sends the help page's sections (see Help): the rules and odds only.
// The season's numbers have their own tab since Season 3 (U14, /api/season).
func (s *Server) help(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, help.Help())
}

// changes sends the changelog, newest first.
func (s *Server) changes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, help.Changelog)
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
