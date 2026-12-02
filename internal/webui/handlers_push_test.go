package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/writers"
)

func sampleWriteResult(dryRun bool) writers.WriteResult {
	status := writers.OutcomeWritten
	if dryRun {
		status = writers.OutcomeSkipped
	}
	return writers.WriteResult{
		Stack:           "myorg/myproj/dev",
		StackVersion:    42,
		DryRun:          dryRun,
		UsageProfile:    "default",
		Currency:        "USD",
		AnnotationBytes: 512,
		ProjectedCoverage: engine.TotalCoverage{
			Priced:   2,
			Unpriced: 1,
		},
		ActualCoverage: engine.TotalCoverage{
			Priced:   2,
			Unpriced: 1,
		},
		Tags: map[string]string{
			"finfocus:projected": "173.61 USD",
			"finfocus:mtd":       "1.65 USD as of 2026-12-01",
			"finfocus:unpriced":  "1",
		},
		Outcomes: []writers.WriteOutcome{
			{Target: "finfocus:projected", Kind: "tag", Status: status, Value: "173.61 USD"},
			{Target: "finfocus:mtd", Kind: "tag", Status: status, Value: "1.65 USD as of 2026-12-01"},
			{Target: "finfocus:unpriced", Kind: "tag", Status: status, Value: "1"},
			{Target: "finfocus-cost", Kind: "annotation", Status: status, SizeBytes: 512},
		},
	}
}

func TestPushDisabledReturns403AndSnapshotHidden(t *testing.T) {
	t.Parallel()
	session := NewSession(context.Background(), SessionOptions{
		PushPreview: func(context.Context) (writers.WriteResult, error) {
			return sampleWriteResult(true), nil
		},
		PushExecute: func(context.Context) (writers.WriteResult, error) {
			return sampleWriteResult(false), nil
		},
	})
	session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
	session.Ready(overviewFixtureRows())

	s := newRunningServer(t, Options{Session: session, AllowPush: false})

	session.mu.Lock()
	snap := session.snapshotLocked()
	session.mu.Unlock()
	assert.False(t, snap.PushEnabled)
	assert.False(t, snap.PushAvailable)

	for _, path := range []string{"/api/overview/push/preview", "/api/overview/push"} {
		resp := overviewRequest(t, s, http.MethodPost, path, `{}`)
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		var errBody apiError
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&errBody))
		assert.Equal(t, "push_disabled", errBody.Code)
	}
}

func TestPushValidationLoadingUnavailableAndSingleFlight(t *testing.T) {
	t.Parallel()

	t.Run("rejects unknown JSON fields with 400", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{})
		s := newRunningServer(t, Options{Session: session, AllowPush: true})
		for _, path := range []string{"/api/overview/push/preview", "/api/overview/push"} {
			resp := overviewRequest(t, s, http.MethodPost, path, `{"extra":true}`)
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			var errBody apiError
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&errBody))
			assert.Equal(t, "invalid_request", errBody.Code)
		}
	})

	t.Run("not ready returns 409 not_ready", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{
			PushPreview: func(context.Context) (writers.WriteResult, error) { return writers.WriteResult{}, nil },
			PushExecute: func(context.Context) (writers.WriteResult, error) { return writers.WriteResult{}, nil },
		})
		s := newRunningServer(t, Options{Session: session, AllowPush: true})
		for _, path := range []string{"/api/overview/push/preview", "/api/overview/push"} {
			resp := overviewRequest(t, s, http.MethodPost, path, `{}`)
			assert.Equal(t, http.StatusConflict, resp.StatusCode)
			var errBody apiError
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&errBody))
			assert.Equal(t, "not_ready", errBody.Code)
		}
	})

	t.Run("ineligible returns 409 push_unavailable", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{
			PushPreview: func(context.Context) (writers.WriteResult, error) {
				return writers.WriteResult{}, writers.ErrPushUnavailable
			},
			PushExecute: func(context.Context) (writers.WriteResult, error) {
				return writers.WriteResult{}, writers.ErrPushUnavailable
			},
		})
		session.SetPushAvailability(false, "disabled with --filter")
		session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
		session.Ready(overviewFixtureRows())
		s := newRunningServer(t, Options{Session: session, AllowPush: true})

		session.mu.Lock()
		snap := session.snapshotLocked()
		session.mu.Unlock()
		assert.True(t, snap.PushEnabled)
		assert.False(t, snap.PushAvailable)
		assert.Equal(t, "disabled with --filter", snap.PushUnavailableReason)

		for _, path := range []string{"/api/overview/push/preview", "/api/overview/push"} {
			resp := overviewRequest(t, s, http.MethodPost, path, `{}`)
			assert.Equal(t, http.StatusConflict, resp.StatusCode)
			var errBody apiError
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&errBody))
			assert.Equal(t, "push_unavailable", errBody.Code)
		}
	})

	t.Run("single-flight blocks concurrent push with 409 push_in_progress", func(t *testing.T) {
		t.Parallel()
		started := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once

		session := NewSession(context.Background(), SessionOptions{
			PushPreview: func(context.Context) (writers.WriteResult, error) { return sampleWriteResult(true), nil },
			PushExecute: func(context.Context) (writers.WriteResult, error) {
				once.Do(func() { close(started) })
				<-release
				return sampleWriteResult(false), nil
			},
		})
		session.SetPushAvailability(true, "")
		session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
		session.Ready(overviewFixtureRows())
		s := newRunningServer(t, Options{Session: session, AllowPush: true})

		firstDone := make(chan int, 1)
		go func() {
			req, reqErr := http.NewRequest(http.MethodPost, s.BaseURL()+"/api/overview/push", strings.NewReader(`{}`))
			if reqErr != nil {
				firstDone <- 0
				return
			}
			req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.token})
			req.Header.Set("Origin", s.BaseURL())
			req.Header.Set("Content-Type", "application/json")
			resp, doErr := http.DefaultClient.Do(req)
			if doErr != nil {
				firstDone <- 0
				return
			}
			_ = resp.Body.Close()
			firstDone <- resp.StatusCode
		}()

		<-started
		second := overviewRequest(t, s, http.MethodPost, "/api/overview/push", `{}`)
		assert.Equal(t, http.StatusConflict, second.StatusCode)
		var errBody apiError
		require.NoError(t, json.NewDecoder(second.Body).Decode(&errBody))
		assert.Equal(t, "push_in_progress", errBody.Code)

		close(release)
		assert.Equal(t, http.StatusOK, <-firstDone)
	})
}

func TestPushSuccessAndMappedFailures(t *testing.T) {
	t.Parallel()

	t.Run("preview and execute succeed with RedactJSON", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{
			PushPreview: func(context.Context) (writers.WriteResult, error) {
				res := sampleWriteResult(true)
				res.Tags["finfocus:projected"] = "173.61 USD"
				return res, nil
			},
			PushExecute: func(context.Context) (writers.WriteResult, error) {
				return sampleWriteResult(false), nil
			},
		})
		session.SetPushAvailability(true, "")
		session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
		session.Ready(overviewFixtureRows())
		s := newRunningServer(t, Options{Session: session, AllowPush: true})

		prevResp := overviewRequest(t, s, http.MethodPost, "/api/overview/push/preview", `{}`)
		require.Equal(t, http.StatusOK, prevResp.StatusCode)
		var prev writers.WriteResult
		require.NoError(t, json.NewDecoder(prevResp.Body).Decode(&prev))
		assert.Equal(t, "173.61 USD", prev.Tags["finfocus:projected"])
		assert.Equal(t, 512, prev.AnnotationBytes)

		execResp := overviewRequest(t, s, http.MethodPost, "/api/overview/push", `{}`)
		require.Equal(t, http.StatusOK, execResp.StatusCode)
		var execRes writers.WriteResult
		require.NoError(t, json.NewDecoder(execResp.Body).Decode(&execRes))
		require.Len(t, execRes.Outcomes, 4)
		assert.Equal(t, writers.OutcomeWritten, execRes.Outcomes[0].Status)
	})

	t.Run("preview failure returns 502 push_preview_failed", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{
			PushPreview: func(context.Context) (writers.WriteResult, error) {
				return writers.WriteResult{}, errors.New("mixed currencies")
			},
			PushExecute: func(context.Context) (writers.WriteResult, error) { return sampleWriteResult(false), nil },
		})
		session.SetPushAvailability(true, "")
		session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
		session.Ready(overviewFixtureRows())
		s := newRunningServer(t, Options{Session: session, AllowPush: true})

		resp := overviewRequest(t, s, http.MethodPost, "/api/overview/push/preview", `{}`)
		assert.Equal(t, http.StatusBadGateway, resp.StatusCode)
		var errBody apiError
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&errBody))
		assert.Equal(t, "push_preview_failed", errBody.Code)
	})

	t.Run("preview reports the missing write permission", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{
			PushPreview: func(context.Context) (writers.WriteResult, error) {
				return writers.WriteResult{}, fmt.Errorf("%w for myorg/myproj/dev", writers.ErrPermissionDenied)
			},
			PushExecute: func(context.Context) (writers.WriteResult, error) { return sampleWriteResult(false), nil },
		})
		session.SetPushAvailability(true, "")
		session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
		session.Ready(overviewFixtureRows())
		s := newRunningServer(t, Options{Session: session, AllowPush: true})

		resp := overviewRequest(t, s, http.MethodPost, "/api/overview/push/preview", `{}`)
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		var errBody apiError
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&errBody))
		assert.Equal(t, "permission_denied", errBody.Code)
	})

	t.Run("error mappings", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			err        error
			res        writers.WriteResult
			wantStatus int
			wantCode   string
		}{
			{
				name:       "version drift",
				err:        writers.ErrStackVersionChanged,
				wantStatus: http.StatusConflict,
				wantCode:   "stack_changed",
			},
			{
				name:       "deployment in progress",
				err:        writers.ErrDeploymentInProgress,
				wantStatus: http.StatusConflict,
				wantCode:   "deployment_in_progress",
			},
			{
				name:       "permission denied",
				err:        fmt.Errorf("%w for myorg/myproj/dev", writers.ErrPermissionDenied),
				wantStatus: http.StatusForbidden,
				wantCode:   "permission_denied",
			},
			{
				name: "partial write failure returns 502 with outcomes",
				err:  errors.New("write failed"),
				res: writers.WriteResult{
					Stack:    "myorg/myproj/dev",
					Currency: "USD",
					Outcomes: []writers.WriteOutcome{
						{Target: "finfocus:projected", Kind: "tag", Status: writers.OutcomeWritten, Value: "10.00 USD"},
						{Target: "finfocus:mtd", Kind: "tag", Status: writers.OutcomeFailed, Reason: "timeout"},
					},
				},
				wantStatus: http.StatusBadGateway,
				wantCode:   "push_failed",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				session := NewSession(context.Background(), SessionOptions{
					PushPreview: func(context.Context) (writers.WriteResult, error) { return sampleWriteResult(true), nil },
					PushExecute: func(context.Context) (writers.WriteResult, error) { return tc.res, tc.err },
				})
				session.SetPushAvailability(true, "")
				session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
				session.Ready(overviewFixtureRows())
				s := newRunningServer(t, Options{Session: session, AllowPush: true})

				resp := overviewRequest(t, s, http.MethodPost, "/api/overview/push", `{}`)
				assert.Equal(t, tc.wantStatus, resp.StatusCode)
				raw, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				var decoded map[string]any
				require.NoError(t, json.Unmarshal(raw, &decoded))
				assert.Equal(t, tc.wantCode, decoded["code"])
				if tc.wantCode == "push_failed" {
					outcomes, ok := decoded["outcomes"].([]any)
					require.True(t, ok)
					assert.Len(t, outcomes, 2)
				}
			})
		}
	})
}

func TestPushMultiStackPropagationAndIsolation(t *testing.T) {
	t.Parallel()

	s := newRunningServer(t, Options{AllowPush: true})
	devSess := NewSession(context.Background(), SessionOptions{
		PushPreview: func(context.Context) (writers.WriteResult, error) { return sampleWriteResult(true), nil },
		PushExecute: func(context.Context) (writers.WriteResult, error) {
			res := sampleWriteResult(false)
			res.Stack = "myorg/myproj/dev"
			return res, nil
		},
	})
	devSess.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
	devSess.Ready(overviewFixtureRows())

	prodSess := NewSession(context.Background(), SessionOptions{
		PushPreview: func(context.Context) (writers.WriteResult, error) { return sampleWriteResult(true), nil },
		PushExecute: func(context.Context) (writers.WriteResult, error) {
			res := sampleWriteResult(false)
			res.Stack = "myorg/myproj/prod"
			return res, nil
		},
	})
	prodSess.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "prod")
	prodSess.Ready(overviewFixtureRows())

	require.NoError(t, s.AddStack("dev", StackOptions{Session: devSess}))
	require.NoError(t, s.AddStack("prod", StackOptions{Session: prodSess}))

	resp := overviewRequest(t, s, http.MethodPost, "/s/prod/api/overview/push", `{}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var got writers.WriteResult
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&got))
	assert.Equal(t, "myorg/myproj/prod", got.Stack)
	assert.True(t, strings.HasSuffix(got.Stack, "/prod"))
}
