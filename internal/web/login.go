package web

import (
	"net/http"
	"net/url"

	"github.com/seventy-two/slopmaster/internal/store"
)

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
		MaxAge: int(store.SessionLife.Seconds()), HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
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
