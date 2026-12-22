package client

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckSessionStatus(t *testing.T) {
	tests := []struct {
		name        string
		statusCode  int
		location    string
		body        string
		wantErr     bool
		wantExpired bool
		wantText    string
	}{
		{name: "logged in with empty 200", statusCode: http.StatusOK, body: " \n\t"},
		{
			name:        "logged out by redirect",
			statusCode:  http.StatusFound,
			location:    "/xtgl/login_slogin.html",
			wantErr:     true,
			wantExpired: true,
			wantText:    "[风控-会话]",
		},
		{
			name:       "redirect to another endpoint is not a session expiry",
			statusCode: http.StatusFound,
			location:   "/xtgl/index_cxGxDlztxx.html",
			wantErr:    true,
			wantText:   "HTTP 302",
		},
		{
			name:       "redirect to canonical path is not a session expiry",
			statusCode: http.StatusMovedPermanently,
			location:   "/xtgl/index_cxGxDlztxx.html",
			wantErr:    true,
			wantText:   "HTTP 301",
		},
		{
			name:        "logged out by login page body",
			statusCode:  http.StatusOK,
			body:        `<form><input type="password"><button>登录</button></form><a href="/xtgl/login_slogin.html"></a>`,
			wantErr:     true,
			wantExpired: true,
			wantText:    "Session 已失效",
		},
		{
			name:       "unexpected non-empty body",
			statusCode: http.StatusOK,
			body:       `{"unexpected":true}`,
			wantErr:    true,
			wantText:   "响应体非空",
		},
		{
			name:       "http error",
			statusCode: http.StatusServiceUnavailable,
			wantErr:    true,
			wantText:   "HTTP 503",
		},
		{
			name:       "rate limited",
			statusCode: http.StatusTooManyRequests,
			wantErr:    true,
			wantText:   "[风控-限流]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.location != "" {
					w.Header().Set("Location", tt.location)
				}
				w.WriteHeader(tt.statusCode)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			client := NewClient("节点1（推荐）")
			client.baseURL = server.URL

			err := client.checkSessionStatus(client.buildURL(pathLoginCheck))
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				if gotExpired := errors.Is(err, ErrSessionExpired); gotExpired != tt.wantExpired {
					t.Fatalf("errors.Is(err, ErrSessionExpired) = %t, want %t (err: %v)", gotExpired, tt.wantExpired, err)
				}
				if tt.wantText != "" && !strings.Contains(err.Error(), tt.wantText) {
					t.Fatalf("error %q does not contain %q", err, tt.wantText)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestCheckSessionStatusHonorsCircuitBreaker(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClient("节点1（推荐）")
	client.baseURL = server.URL
	for range 5 {
		client.CircuitBreaker().RecordFailure()
	}

	err := client.checkSessionStatus(client.buildURL(pathLoginCheck))
	if err == nil || !strings.Contains(err.Error(), "熔断器") {
		t.Fatalf("expected circuit breaker error, got %v", err)
	}
	if requests != 0 {
		t.Fatalf("probe sent %d requests while circuit breaker was open", requests)
	}
}
