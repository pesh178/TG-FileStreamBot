package routes

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gotd/td/tgerr"
)

func TestWriteUpstreamErrorFloodWait(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
		code int
	}{
		{"short", tgerr.New(420, "FLOOD_WAIT_42"), "42", http.StatusTooManyRequests},
		{"above cap", tgerr.New(420, "FLOOD_WAIT_600"), "600", http.StatusTooManyRequests},
		{"sub second", tgerr.New(420, "FLOOD_WAIT_1"), "1", http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeUpstreamError(rec, tc.err)

			if rec.Code != tc.code {
				t.Fatalf("status = %d, want %d", rec.Code, tc.code)
			}
			if got := rec.Header().Get("Retry-After"); got != tc.want {
				t.Fatalf("Retry-After = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWriteUpstreamErrorOtherRPC(t *testing.T) {
	rec := httptest.NewRecorder()
	writeUpstreamError(rec, tgerr.New(400, "CONNECTION_NOT_INITED"))

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadGateway)
	}
	if got := rec.Header().Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After = %q, want 1", got)
	}
}

// A wrapped transport failure is not an RPC error and must not be reported as
// the caller's fault.
func TestWriteUpstreamErrorTransportFailure(t *testing.T) {
	rec := httptest.NewRecorder()
	err := fmt.Errorf("upload file: %w", errors.New("pool: connection dead"))
	writeUpstreamError(rec, err)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if got := rec.Header().Get("Retry-After"); got != "" {
		t.Fatalf("Retry-After = %q, want none", got)
	}
}

func TestRetryAfterSeconds(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want int
	}{
		{0, 1},
		{time.Nanosecond, 1},
		{time.Second, 1},
		{1001 * time.Millisecond, 2},
		{600 * time.Second, 600},
	} {
		if got := retryAfterSeconds(tc.d); got != tc.want {
			t.Fatalf("retryAfterSeconds(%v) = %d, want %d", tc.d, got, tc.want)
		}
	}
}
