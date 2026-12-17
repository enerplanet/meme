// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

package api

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/enerplanet/meme/internal/model"
	"github.com/enerplanet/meme/internal/service"
)

func finishedJob(t *testing.T, err error) *service.JobRecord {
	t.Helper()
	rec := service.NewJobStore().Create(model.TargetPyPSA, t.TempDir(), nil)
	rec.Start()
	rec.Finish(nil, nil, err)
	return rec
}

// platform answers with the given statuses in turn and keeps the last request
func platform(t *testing.T, statuses ...int) (*httptest.Server, *atomic.Int32, *http.Request) {
	t.Helper()
	var calls atomic.Int32
	last := &http.Request{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1))
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			t.Errorf("not a multipart form: %v", err)
		}
		*last = *r
		w.WriteHeader(statuses[min(n, len(statuses))-1])
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, last
}

func noWait(t *testing.T) {
	old := callbackDelays
	callbackDelays = []time.Duration{0, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { callbackDelays = old })
}

func TestCallbackSendsBundle(t *testing.T) {
	noWait(t)
	srv, calls, last := platform(t, http.StatusServiceUnavailable, http.StatusOK)
	rec := finishedJob(t, nil)

	if err := sendCallback(context.Background(), srv.URL, "s3cret", 42, rec); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("%d calls, want a retry after the 503", calls.Load())
	}
	if last.Header.Get("X-Callback-Secret") != "s3cret" || last.FormValue("session_id") != "42" {
		t.Errorf("secret %q session %q", last.Header.Get("X-Callback-Secret"), last.FormValue("session_id"))
	}
	file, header, err := last.FormFile("file")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(file)
	if _, err := zip.NewReader(bytes.NewReader(data), header.Size); err != nil {
		t.Errorf("file is not a zip: %v", err)
	}
}

func TestCallbackSendsFailure(t *testing.T) {
	noWait(t)
	srv, _, last := platform(t, http.StatusOK)
	rec := finishedJob(t, errors.New("solver blew up"))

	if err := sendCallback(context.Background(), srv.URL, "", 0, rec); err != nil {
		t.Fatal(err)
	}
	if last.FormValue("status") != "failed" || last.FormValue("error_message") != "solver blew up" {
		t.Errorf("status %q error %q", last.FormValue("status"), last.FormValue("error_message"))
	}
	if _, _, err := last.FormFile("file"); err == nil {
		t.Error("a failed job sends no file")
	}
}

func TestCallbackNoRetryOn4xx(t *testing.T) {
	noWait(t)
	srv, calls, _ := platform(t, http.StatusUnauthorized)

	if err := sendCallback(context.Background(), srv.URL, "wrong", 1, finishedJob(t, nil)); err == nil {
		t.Fatal("a 401 should be an error")
	}
	if calls.Load() != 1 {
		t.Errorf("%d calls, a 4xx is final", calls.Load())
	}
}
