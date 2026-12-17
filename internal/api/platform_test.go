// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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
