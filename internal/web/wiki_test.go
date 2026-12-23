package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/internal/store"
	"github.com/seventy-two/slopmaster/internal/wiki"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWiki reads and edits over HTTP, and checks who may.
func TestWiki(t *testing.T) {
	s := openTestStore(t)
	key := []byte("k")
	srv := NewServer(&Server{Store: s, LinkKey: key, Now: func() time.Time { return t0 }})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/login?t="+SignLink(key, LinkClaims{User: "a", Name: "Ann", Expires: t0.Add(time.Minute).Unix()}), nil))
	require.Len(t, rec.Result().Cookies(), 1)
	cookie := rec.Result().Cookies()[0]
	call := func(method, path, origin string, body any, in bool) (int, string) {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(string(b)))
		req.Host = "slop.example"
		req.Header.Set("Origin", origin)
		if in {
			req.AddCookie(cookie)
		}
		srv.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	const here, save = "https://slop.example", "/api/wiki/save"
	view := func(in bool) (v store.WikiView) {
		code, body := call("GET", "/api/wiki", here, nil, in)
		require.Equal(t, 200, code)
		require.NoError(t, json.Unmarshal([]byte(body), &v))
		return v
	}
	assert.False(t, view(false).CanEdit)
	assert.Len(t, view(false).Pages, len(wiki.BuiltIn), "anyone can read")
	assert.True(t, view(true).CanEdit)

	page := map[string]any{"title": "My guide", "body": strings.Repeat("\"é\n", 6000), "note": "new"}
	code, _ := call("POST", save, here, page, false)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = call("POST", save, "https://elsewhere.example", page, true)
	assert.Equal(t, http.StatusForbidden, code)
	code, body := call("POST", save, here, page, true)
	assert.Equal(t, 200, code, "a long page fits: "+body)
	assert.JSONEq(t, `{"slug":"my-guide"}`, body)
	code, body = call("POST", save, here, page, true)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "already a page")
	page["body"] = strings.Repeat("x", wikiBodyBytes)
	code, _ = call("POST", save, here, page, true)
	assert.Equal(t, http.StatusBadRequest, code)

	var h []store.WikiEdit
	code, body = call("GET", "/api/wiki/history?slug=my-guide", here, nil, false)
	require.Equal(t, 200, code)
	require.NoError(t, json.Unmarshal([]byte(body), &h))
	require.Len(t, h, 1)
	code, _ = call("GET", "/api/wiki/version?slug=my-guide&version=999", here, nil, false)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = call("GET", "/api/wiki/version?slug=my-guide&version=x", here, nil, false)
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = call("POST", "/api/wiki/delete", here, map[string]any{"slug": "my-guide", "base": h[0].Version}, false)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = call("POST", "/api/wiki/delete", here, map[string]any{"slug": "my-guide", "base": h[0].Version}, true)
	assert.Equal(t, 200, code)
	assert.Len(t, view(true).Pages, len(wiki.BuiltIn))
}
