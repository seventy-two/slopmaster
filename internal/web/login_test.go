package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJoinedOnlyAfterLogin(t *testing.T) {
	s := openTestStore(t)
	newcomers(t, s)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 10), hit(2, "b", 10)}, ingest.Cursor{}))
	srv := NewServer(&Server{Store: s, LinkKey: []byte("k"), Now: func() time.Time { return t0 }})
	tok := SignLink([]byte("k"), LinkClaims{User: "a", Name: "Name a", Expires: t0.Add(time.Minute).Unix()})
	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/login?t="+tok, nil))
	st, err := s.State("", t0)
	require.NoError(t, err)
	joined := map[string]bool{}
	for _, p := range st.Players {
		joined[p.ID] = p.Joined
	}
	assert.Equal(t, map[string]bool{"a": true, "b": false}, joined)
}

func TestWebLoginAndEquip(t *testing.T) {
	s := openTestStore(t)
	key := []byte("k")
	srv := NewServer(&Server{Store: s, LinkKey: key, Now: func() time.Time { return t0 }})

	// No login: the raid is visible, there's no "me".
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	require.Equal(t, 200, rec.Code)
	var st store.State
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &st))
	assert.Nil(t, st.Me)
	assert.Equal(t, "Raid boss 1", st.Raid.Name)

	// A bad link goes back to the page.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/login?t=junk", nil))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "/?login=expired", rec.Header().Get("Location"))
	assert.Empty(t, rec.Result().Cookies())

	// A good one logs in.
	tok := SignLink(key, LinkClaims{User: "a", Name: "Ann", Expires: t0.Add(time.Minute).Unix()})
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/login?t="+tok, nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	srv.ServeHTTP(rec, req)
	require.Equal(t, http.StatusSeeOther, rec.Code)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.True(t, cookies[0].HttpOnly)
	assert.True(t, cookies[0].Secure)

	get := func() store.State {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/state", nil)
		req.AddCookie(cookies[0])
		srv.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code)
		var st store.State
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &st))
		return st
	}
	st = get()
	require.NotNil(t, st.Me)
	assert.Equal(t, "Ann", st.Me.Name)

	id := give(t, s, "a", weapon(2, false))
	post := func(path, body, origin string, withCookie bool) (int, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Host = "slop.example"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if withCookie {
			req.AddCookie(cookies[0])
		}
		srv.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	use := fmt.Sprintf(`{"id":%d}`, id)
	code, _ := post("/api/use", use, "https://evil.example", true)
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = post("/api/use", use, "https://slop.example", false)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = post("/api/use", `{"id":9999}`, "https://slop.example", true)
	assert.Equal(t, http.StatusNotFound, code)
	code, body := post("/api/use", use, "https://slop.example", true)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"message":"The Heroic Minigun is a Minigun +2."`)
	assert.True(t, get().Me.Items[0].Equipped)
	code, body = post("/api/unequip", `{"slot":"weapon"}`, "https://slop.example", true)
	assert.Equal(t, http.StatusOK, code)
	assert.False(t, get().Me.Items[0].Equipped)
	code, body = post("/api/unequip", `{"slot":"weapon"}`, "https://slop.example", true)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "You aren't wearing anything there.")

	code, _ = post("/api/logout", ``, "https://slop.example", true)
	assert.Equal(t, http.StatusNoContent, code)
	assert.Nil(t, get().Me)
}
