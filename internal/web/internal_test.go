package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/seventy-two/slopmaster/internal/ingest"
	"github.com/seventy-two/slopmaster/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewsForEvelyn(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.TouchUser("a", "Name a"))
	require.NoError(t, s.AddEventForTest("attack", "quiet", false, t0))
	require.NoError(t, s.AddEventForTest("knockout", "☠️ loud", true, t0))
	in := &Internal{Store: s, Mu: &sync.Mutex{}, Now: func() time.Time { return t0 }}
	rec := httptest.NewRecorder()
	in.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/news?after=0", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("X-Slop-DB"))
	var es []store.EventView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &es))
	require.Len(t, es, 1)
	assert.Equal(t, "☠️ loud", es[0].Text)
}

func TestRaidKillRemembersTheNextBoss(t *testing.T) {
	s := openTestStore(t)
	require.NoError(t, s.Apply([]ingest.Hit{hit(1, "a", 3000), hit(2, "b", 3000)}, ingest.Cursor{}))
	ann, err := s.Announcements(0)
	require.NoError(t, err)
	var raid *store.KillView
	for i := range ann {
		if ann[i].Kind == "raid" {
			raid = &ann[i]
		}
	}
	require.NotNil(t, raid)
	require.NotNil(t, raid.Next)
	now, err := s.RaidNow()
	require.NoError(t, err)
	assert.Equal(t, now.Name, raid.Next.Name)
	assert.Equal(t, now.HP, raid.Next.HP)

	in := &Internal{Store: s, Mu: &sync.Mutex{}}
	rec := httptest.NewRecorder()
	in.ServeHTTP(rec, httptest.NewRequest("GET", "/raid", nil))
	require.Equal(t, 200, rec.Code)
	assert.Contains(t, rec.Body.String(), `"name":"`+now.Name+`"`)
	assert.Contains(t, rec.Body.String(), `"channel":"`)
	assert.NotEmpty(t, rec.Header().Get("X-Slop-DB"))
}

func TestInternal(t *testing.T) {
	s := openTestStore(t)
	mu := &sync.Mutex{}
	in := &Internal{Store: s, Mu: mu, Now: func() time.Time { return t0 }}
	post := func(body string) int {
		rec := httptest.NewRecorder()
		in.ServeHTTP(rec, httptest.NewRequest("POST", "/debug/hit", strings.NewReader(body)))
		return rec.Code
	}
	assert.Equal(t, http.StatusNotFound, post(`{"user":"a","name":"A","chars":10}`), "debug is off")

	in.AllowDebug = true
	assert.Equal(t, http.StatusInternalServerError, post(`{"user":"a","name":"A","chars":10}`), "no cursor yet")
	require.NoError(t, s.SetCursor(ingest.Cursor{Offset: 7, LastID: 3}))
	assert.Equal(t, http.StatusBadRequest, post(`{"user":"a"}`))
	assert.Equal(t, http.StatusNoContent, post(`{"user":"a","name":"A","chars":6000}`))
	cur, _, _ := s.Cursor()
	assert.Equal(t, ingest.Cursor{Offset: 7, LastID: 3}, cur, "the cursor is kept")

	rec := httptest.NewRecorder()
	in.ServeHTTP(rec, httptest.NewRequest("GET", "/kills?after=0", nil))
	require.Equal(t, 200, rec.Code)
	db, _ := s.DBID()
	assert.Len(t, db, 16)
	assert.Equal(t, db, rec.Header().Get("X-Slop-DB"))
	var ks []store.KillView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ks))
	require.NotEmpty(t, ks)
	assert.Equal(t, "raid", ks[0].Kind)
}
