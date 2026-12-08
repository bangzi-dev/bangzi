package market

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func serveIndex(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func statusHandler(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }
}

func indexClient(urls ...string) *IndexClient {
	return NewIndexClient(&http.Client{Timeout: 5 * time.Second}, urls...)
}

func fetchFailure(t *testing.T, client *IndexClient) *IndexError {
	t.Helper()
	_, err := client.Fetch(context.Background())
	if err == nil {
		t.Fatal("expected the fetch to fail")
	}
	var indexErr *IndexError
	if !errors.As(err, &indexErr) {
		t.Fatalf("Fetch must return an *IndexError, got %T (%v)", err, err)
	}
	return indexErr
}

func TestFetchClassifiesHTTPStatuses(t *testing.T) {
	cases := []struct {
		status int
		reason Reason
	}{
		{http.StatusBadRequest, ReasonStatus},
		{http.StatusNotFound, ReasonNotFound},
		{http.StatusUnauthorized, ReasonUnauthorized},
		{http.StatusForbidden, ReasonForbidden},
		{http.StatusTooManyRequests, ReasonRateLimited},
		{http.StatusInternalServerError, ReasonServerError},
		{http.StatusBadGateway, ReasonServerError},
	}

	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			failure := fetchFailure(t, indexClient(serveIndex(t, statusHandler(tc.status))))

			if failure.Code != tc.reason {
				t.Errorf("code = %q, want %q", failure.Code, tc.reason)
			}
			if len(failure.Attempts) != 1 {
				t.Fatalf("attempts = %d, want 1", len(failure.Attempts))
			}
			if failure.Attempts[0].Status != tc.status {
				t.Errorf("attempt status = %d, want %d", failure.Attempts[0].Status, tc.status)
			}
			if failure.Attempts[0].Reason != tc.reason {
				t.Errorf("attempt reason = %q, want %q", failure.Attempts[0].Reason, tc.reason)
			}
		})
	}
}

func TestFetchClassifiesUnusableResponses(t *testing.T) {
	t.Run("a body that is not an index", func(t *testing.T) {
		failure := fetchFailure(t, indexClient(serveIndex(t,
			func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte("<!doctype html><h1>gateway</h1>"))
			})))
		if failure.Code != ReasonParse {
			t.Errorf("code = %q, want %q", failure.Code, ReasonParse)
		}
	})

	t.Run("no address configured", func(t *testing.T) {
		failure := fetchFailure(t, indexClient("  "))
		if failure.Code != ReasonNotConfigured {
			t.Errorf("code = %q, want %q", failure.Code, ReasonNotConfigured)
		}
		if failure.Error() != "no plugin index URL is configured" {
			t.Errorf("message = %q", failure.Error())
		}
		if len(failure.Attempts) != 0 {
			t.Errorf("attempts = %d, want none", len(failure.Attempts))
		}
	})

	t.Run("a connection nobody accepts", func(t *testing.T) {
		closed := httptest.NewServer(statusHandler(http.StatusOK))
		closed.Close()

		failure := fetchFailure(t, indexClient(closed.URL))
		if failure.Code != ReasonRefused {
			t.Errorf("code = %q, want %q", failure.Code, ReasonRefused)
		}
	})

	t.Run("a client that gives up first", func(t *testing.T) {
		slow := serveIndex(t, func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(150 * time.Millisecond)
		})

		failure := fetchFailure(t, NewIndexClient(&http.Client{Timeout: 20 * time.Millisecond}, slow))
		if failure.Code != ReasonTimeout {
			t.Errorf("code = %q, want %q", failure.Code, ReasonTimeout)
		}
	})
}

// TestFetchReportsTheConfiguredAddressFirst is the reason Code exists: the
// mirror is only there to rescue a transient outage, so its failure must not
// redefine what the operator needs to fix.
func TestFetchReportsTheConfiguredAddressFirst(t *testing.T) {
	primary := serveIndex(t, statusHandler(http.StatusNotFound))
	secondary := serveIndex(t, statusHandler(http.StatusBadGateway))

	failure := fetchFailure(t, indexClient(primary, secondary))

	if failure.Code != ReasonNotFound {
		t.Errorf("code = %q, want the configured address's %q", failure.Code, ReasonNotFound)
	}
	if len(failure.Attempts) != 2 {
		t.Fatalf("attempts = %d, want 2", len(failure.Attempts))
	}
	if failure.Attempts[1].Reason != ReasonServerError {
		t.Errorf("second attempt = %q, want %q", failure.Attempts[1].Reason, ReasonServerError)
	}
	// The message is the fallback for anything that only has the string, such
	// as an install toast on an older host.
	for _, want := range []string{"could not load the plugin index", primary, secondary, "status 404", "status 502"} {
		if !strings.Contains(failure.Error(), want) {
			t.Errorf("message %q is missing %q", failure.Error(), want)
		}
	}
}

func TestFetchSucceedsWhenAFallbackAnswers(t *testing.T) {
	primary := serveIndex(t, statusHandler(http.StatusNotFound))
	secondary := serveIndex(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":1,"plugins":[{"id":"dingtalk"}]}`))
	})

	got, err := indexClient(primary, secondary).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if _, ok := got.Find("dingtalk"); !ok {
		t.Errorf("the fallback index did not arrive: %+v", got)
	}
}

// TestIndexErrorUnwrapsThePrimaryFailure keeps errors.Is working for callers
// that look for a sentinel rather than a code.
func TestIndexErrorUnwrapsThePrimaryFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := indexClient("https://index.example.test/registry.json").Fetch(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the primary failure must stay unwrapable, got %v", err)
	}

	var indexErr *IndexError
	if !errors.As(err, &indexErr) {
		t.Fatalf("expected *IndexError, got %T", err)
	}
	if indexErr.Code != ReasonCanceled {
		t.Errorf("code = %q, want %q", indexErr.Code, ReasonCanceled)
	}
}
