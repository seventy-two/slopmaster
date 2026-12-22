package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGrid picks a class, walks and resets over HTTP, and checks who may.
func TestGrid(t *testing.T) {
	s := openTestStore(t)
	key := []byte("k")
	srv := NewServer(&Server{Store: s, LinkKey: key, Now: func() time.Time { return t0 }})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/login?t="+SignLink(key, LinkClaims{User: "a", Name: "Ann", Expires: t0.Add(time.Minute).Unix()}), nil))
	require.Len(t, rec.Result().Cookies(), 1)
	cookie := rec.Result().Cookies()[0]
	call := func(method, path, body string, in bool) (int, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "slop.example"
		req.Header.Set("Origin", "https://slop.example")
		if in {
			req.AddCookie(cookie)
		}
		srv.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	grid := func(in bool) (v store.GridView) {
		code, body := call("GET", "/api/grid", "", in)
		require.Equal(t, 200, code)
		require.NoError(t, json.Unmarshal([]byte(body), &v))
		return v
	}
	code, body := call("GET", "/api/grid/board", "", false)
	assert.Equal(t, 200, code)
	assert.Contains(t, body, `"classes"`)
	assert.Nil(t, grid(false).Me)
	assert.Equal(t, "", grid(true).Me.Class)

	code, _ = call("POST", "/api/grid/pick", `{"class":"gunner"}`, false)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = call("POST", "/api/grid/walk", `{"to":3}`, true)
	assert.Equal(t, http.StatusConflict, code, "no class yet")
	code, _ = call("POST", "/api/grid/pick", `{"class":"gunner"}`, true)
	assert.Equal(t, 200, code)
	assert.Equal(t, "gunner", grid(true).Me.Class)
	assert.Len(t, grid(false).Pieces, 1)
	code, _ = call("POST", "/api/grid/walk", `{}`, true)
	assert.Equal(t, http.StatusConflict, code, "nowhere to go")
	code, _ = call("POST", "/api/grid/reset", `{}`, true)
	assert.Equal(t, 200, code)
	assert.Equal(t, "", grid(true).Me.Class)
}
