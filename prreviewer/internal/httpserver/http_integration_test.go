package httpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"prreviewer/internal/storage"
)

func TestCreateTeamAndPRFlow(t *testing.T) {
	dsn := os.Getenv("DB_DSN")
	if dsn == "" {
		t.Skip("DB_DSN is not set; skipping integration test")
	}

	store, err := storage.NewStorage(dsn)
	if err != nil {
		t.Fatalf("failed to init storage: %v", err)
	}

	handler := NewHandler(store)
	srv := httptest.NewServer(handler)
	defer srv.Close()

	teamBody := map[string]any{
		"team_name": "team-1",
		"members": []map[string]any{
			{"user_id": "u1", "username": "User 1", "is_active": true},
			{"user_id": "u2", "username": "User 2", "is_active": true},
		},
	}
	b, _ := json.Marshal(teamBody)
	resp, err := http.Post(srv.URL+"/team/add", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("team add request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("team add status=%d", resp.StatusCode)
	}

	prBody := map[string]any{
		"pull_request_id":   "pr-1",
		"pull_request_name": "Test PR",
		"author_id":         "u1",
	}
	b, _ = json.Marshal(prBody)
	resp, err = http.Post(srv.URL+"/pullRequest/create", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("create PR request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create PR status=%d", resp.StatusCode)
	}
}
