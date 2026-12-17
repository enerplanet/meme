// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/enerplanet/meme/internal/model"
	"github.com/enerplanet/meme/internal/service"
)

// notify posts a finished job to its callback_url and notes the outcome in the
// job log.
func (s Server) notify(rec *service.JobRecord, job model.Job) {
	if err := sendCallback(s.JobContext, job.CallbackURL, s.CallbackSecret, job.SessionID, rec); err != nil {
		rec.AppendLog("callback failed: " + err.Error())
		log.Printf("job %s: callback failed: %v", rec.ID(), err)
		return
	}
	rec.AppendLog("callback sent")
}

// waits before each try; the platform may be restarting when a long run ends
var callbackDelays = []time.Duration{0, 10 * time.Second, time.Minute, 5 * time.Minute}

var callbackClient = &http.Client{Timeout: 5 * time.Minute}

// sendCallback posts a finished job to the platform. Network errors and 5xx
// are retried, a 4xx is final.
func sendCallback(ctx context.Context, to, secret string, sessionID int64, rec *service.JobRecord) error {
	var err error
	for _, delay := range callbackDelays {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
		var retry bool
		retry, err = postCallback(ctx, to, secret, sessionID, rec)
		if err == nil || !retry {
			return err
		}
	}
	return err
}

func postCallback(ctx context.Context, to, secret string, sessionID int64, rec *service.JobRecord) (retry bool, err error) {
	body, contentType, err := callbackBody(sessionID, rec)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to, body)
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", contentType)
	if secret != "" {
		req.Header.Set("X-Callback-Secret", secret)
	}
	resp, err := callbackClient.Do(req)
	if err != nil {
		// url.Error repeats the url, which may carry the platform's ?secret=
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 {
		return false, nil
	}
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return resp.StatusCode >= 500, fmt.Errorf("callback status %d: %s", resp.StatusCode, msg)
}

// callbackBody is the form the platform's backend reads: the bundle as "file",
// or status=failed with error_message, plus session_id.
func callbackBody(sessionID int64, rec *service.JobRecord) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if sessionID != 0 {
		_ = mw.WriteField("session_id", strconv.FormatInt(sessionID, 10))
	}
	view := rec.View(false)
	if view.State == service.StateFailed {
		_ = mw.WriteField("status", "failed")
		_ = mw.WriteField("error_message", view.Error)
	} else {
		fw, err := mw.CreateFormFile("file", view.ID+".zip")
		if err != nil {
			return nil, "", err
		}
		if err := service.WriteBundle(fw, rec); err != nil {
			return nil, "", err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return &buf, mw.FormDataContentType(), nil
}
