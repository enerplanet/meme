// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/enerplanet/meme/internal/api"
	"github.com/enerplanet/meme/internal/service"
)

// withField sets one top-level field of a payload.
func withField(t *testing.T, payload []byte, key string, value any) []byte {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(payload, &doc); err != nil {
		t.Fatal(err)
	}
	doc[key], _ = json.Marshal(value)
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSimulateSession(t *testing.T) {
	store := service.NewJobStore()
	srv := httptest.NewServer(api.NewServer(api.Server{Store: store}))
	t.Cleanup(srv.Close)

	code, body := postStatus(t, srv.URL+"/simulate?target=pypsa", withField(t, sampleBytes(t), "session_id", 42))
	if code != http.StatusAccepted || body["session_id"] != float64(42) {
		t.Fatalf("status %d body %v, want 202 with session_id 42", code, body)
	}
	if rec, ok := store.BySession(42); !ok || rec.ID() != body["id"] {
		t.Errorf("session 42 should map to job %v", body["id"])
	}

	_, body = postStatus(t, srv.URL+"/simulate?target=pypsa", sampleBytes(t))
	if _, ok := body["session_id"]; ok {
		t.Errorf("no session_id sent, none expected back: %v", body)
	}
}

func TestSimulateCallback(t *testing.T) {
	got := make(chan *http.Request, 1)
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(32 << 20)
		got <- r
	}))
	t.Cleanup(platform.Close)
	srv := httptest.NewServer(api.NewServer(api.Server{CallbackSecret: "s3cret"}))
	t.Cleanup(srv.Close)

	payload := withField(t, withField(t, sampleBytes(t), "session_id", 9), "callback_url", platform.URL+"/callback/9")
	if code, body := postStatus(t, srv.URL+"/simulate?target=pypsa", payload); code != http.StatusAccepted {
		t.Fatalf("status %d body %v", code, body)
	}
	select {
	case r := <-got:
		if r.URL.Path != "/callback/9" || r.Header.Get("X-Callback-Secret") != "s3cret" || r.FormValue("session_id") != "9" {
			t.Errorf("callback to %s, secret %q, session %q", r.URL.Path, r.Header.Get("X-Callback-Secret"), r.FormValue("session_id"))
		}
		if _, _, err := r.FormFile("file"); err != nil {
			t.Errorf("no bundle in the callback: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no callback")
	}
}

func TestSimulateBadCallback(t *testing.T) {
	srv := newTestServer(t)
	for _, bad := range []string{"not a url", "ftp://host/x", "/relative"} {
		code, _ := postStatus(t, srv.URL+"/simulate?target=pypsa", withField(t, sampleBytes(t), "callback_url", bad))
		if code != http.StatusBadRequest {
			t.Errorf("callback_url %q: status %d, want 400", bad, code)
		}
	}
}

func TestCancelSession(t *testing.T) {
	var callbacks atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callbacks.Add(1)
	}))
	t.Cleanup(platform.Close)
	// never released, so only the cancel ends the run
	runner := blockingRunner{release: make(chan struct{})}
	store := service.NewJobStore()
	srv := httptest.NewServer(api.NewServer(api.Server{Store: store, Executor: service.NewExecutor(runner, 1)}))
	t.Cleanup(srv.Close)

	payload := withField(t, withField(t, sampleBytes(t), "session_id", 5), "callback_url", platform.URL)
	if code, body := postStatus(t, srv.URL+"/simulate?target=pypsa", payload); code != http.StatusAccepted {
		t.Fatalf("status %d body %v", code, body)
	}
	rec, _ := store.BySession(5)
	waitFor(t, func() bool { return rec.View(false).State == service.StateRunning })

	code, body := deleteStatus(t, srv.URL+"/cancel/5")
	if code != http.StatusOK || body["cancelled"] != true {
		t.Fatalf("cancel: status %d body %v", code, body)
	}
	waitFor(t, func() bool { return rec.View(false).State.Done() })
	time.Sleep(100 * time.Millisecond)
	if callbacks.Load() != 0 {
		t.Error("a cancelled job sends no callback")
	}

	if code, body = deleteStatus(t, srv.URL+"/cancel/5"); code != http.StatusOK || body["cancelled"] != false {
		t.Errorf("second cancel: status %d body %v", code, body)
	}
	if code, _ = deleteStatus(t, srv.URL+"/cancel/99"); code != http.StatusNotFound {
		t.Errorf("unknown session: status %d, want 404", code)
	}
	if code, _ = deleteStatus(t, srv.URL+"/cancel/abc"); code != http.StatusBadRequest {
		t.Errorf("bad session: status %d, want 400", code)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}

func deleteStatus(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}
