// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

package api_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"testing"
)

func gzipped(t *testing.T, r io.Reader) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := io.Copy(zw, r); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	return buf.Bytes()
}

func postGzip(t *testing.T, url string, body []byte) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Encoding", "gzip")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestGzipBody(t *testing.T) {
	srv := newTestServer(t)
	url := srv.URL + "/validate?target=pypsa"

	if code := postGzip(t, url, gzipped(t, bytes.NewReader(sampleBytes(t)))); code != http.StatusOK {
		t.Errorf("gzip sample: status %d, want 200", code)
	}
	if code := postGzip(t, url, []byte("not gzip")); code != http.StatusBadRequest {
		t.Errorf("broken gzip: status %d, want 400", code)
	}
	// zeros pack tiny, so this passes the 32 MiB cap and only the unzipped one stops it
	bomb := gzipped(t, io.LimitReader(zeroReader{}, 300<<20))
	if code := postGzip(t, url, bomb); code != http.StatusRequestEntityTooLarge {
		t.Errorf("gzip bomb: status %d, want 413", code)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
