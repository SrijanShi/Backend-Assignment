package ratelimit_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"source-asia/ratelimit"
)

func newServer() http.Handler {
	store := ratelimit.NewStore()
	h := ratelimit.NewHandler(store)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /request", h.HandleRequest)
	mux.HandleFunc("GET /stats", h.HandleStats)
	return mux
}

func postRequest(t *testing.T, srv http.Handler, userID string, payload any) int {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"user_id": userID, "payload": payload})
	req := httptest.NewRequest(http.MethodPost, "/request", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	return rr.Code
}

// First 5 requests must be accepted; the 6th must be rejected.
func TestRateLimit_BasicWindow(t *testing.T) {
	srv := newServer()
	for i := 0; i < 5; i++ {
		if got := postRequest(t, srv, "alice", 1); got != http.StatusCreated {
			t.Fatalf("request %d: want 201, got %d", i+1, got)
		}
	}
	if got := postRequest(t, srv, "alice", 1); got != http.StatusTooManyRequests {
		t.Fatalf("request 6: want 429, got %d", got)
	}
}

// Different user_ids must have independent limits.
func TestRateLimit_IndependentUsers(t *testing.T) {
	srv := newServer()
	for i := 0; i < 5; i++ {
		postRequest(t, srv, "alice", 1)
	}
	// bob should still be accepted
	if got := postRequest(t, srv, "bob", 1); got != http.StatusCreated {
		t.Fatalf("bob's first request: want 201, got %d", got)
	}
}

// 20 parallel goroutines all firing for the same user must result in
// exactly 5 accepted and 15 rejected — never more than 5 accepted.
func TestRateLimit_ConcurrentSameUser(t *testing.T) {
	srv := newServer()
	const workers = 20

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		accepted int
		rejected int
	)

	// Barrier so all goroutines fire simultaneously.
	ready := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-ready
			code := postRequest(t, srv, "concurrent-user", map[string]int{"x": 1})
			mu.Lock()
			if code == http.StatusCreated {
				accepted++
			} else {
				rejected++
			}
			mu.Unlock()
		}()
	}

	close(ready) // release all goroutines at once
	wg.Wait()

	if accepted > 5 {
		t.Errorf("concurrency violation: %d requests accepted, want at most 5", accepted)
	}
	if accepted+rejected != workers {
		t.Errorf("total responses %d, want %d", accepted+rejected, workers)
	}
}

// Missing user_id must return 400.
func TestRateLimit_MissingUserID(t *testing.T) {
	srv := newServer()
	body := `{"payload": 42}`
	req := httptest.NewRequest(http.MethodPost, "/request", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
}

// Empty user_id must return 400.
func TestRateLimit_EmptyUserID(t *testing.T) {
	srv := newServer()
	body := `{"user_id": "", "payload": 42}`
	req := httptest.NewRequest(http.MethodPost, "/request", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
}

// Missing payload must return 400.
func TestRateLimit_MissingPayload(t *testing.T) {
	srv := newServer()
	body := `{"user_id": "alice"}`
	req := httptest.NewRequest(http.MethodPost, "/request", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
}

// null payload must return 400.
func TestRateLimit_NullPayload(t *testing.T) {
	srv := newServer()
	body := `{"user_id": "alice", "payload": null}`
	req := httptest.NewRequest(http.MethodPost, "/request", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
}

// Invalid JSON must return 400.
func TestRateLimit_InvalidJSON(t *testing.T) {
	srv := newServer()
	req := httptest.NewRequest(http.MethodPost, "/request", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
}

// GET /stats must reflect accepted and rejected counts.
func TestStats(t *testing.T) {
	srv := newServer()
	for i := 0; i < 7; i++ {
		postRequest(t, srv, "alice", 1)
	}

	req := httptest.NewRequest(http.MethodGet, "/stats", nil)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rr.Code)
	}

	var resp struct {
		Users map[string]struct {
			AcceptedCurrentWindow int `json:"accepted_current_window"`
			RejectedTotal         int `json:"rejected_total"`
		} `json:"users"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	alice := resp.Users["alice"]
	if alice.AcceptedCurrentWindow != 5 {
		t.Errorf("accepted_current_window: want 5, got %d", alice.AcceptedCurrentWindow)
	}
	if alice.RejectedTotal != 2 {
		t.Errorf("rejected_total: want 2, got %d", alice.RejectedTotal)
	}
}
