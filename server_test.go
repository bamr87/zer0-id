package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	mux().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func decode(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not a JSON object: %v (%q)", err, rr.Body.String())
	}
	return body
}

func TestHealthz(t *testing.T) {
	rr := get(t, "/healthz")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if body := decode(t, rr); body["status"] != "ok" {
		t.Fatalf(`status field = %v, want "ok"`, body["status"])
	}
}

func TestReadyz(t *testing.T) {
	rr := get(t, "/readyz")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := decode(t, rr)
	if body["status"] != "ok" {
		t.Fatalf(`status field = %v, want "ok"`, body["status"])
	}
	if _, ok := body["checks"].(map[string]any); !ok {
		t.Fatalf("checks = %#v, want a JSON object", body["checks"])
	}
}

func TestVersion(t *testing.T) {
	rr := get(t, "/version")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := decode(t, rr)
	for _, k := range []string{"name", "version"} {
		if s, _ := body[k].(string); s == "" {
			t.Errorf("%s = %#v, want a non-empty string", k, body[k])
		}
	}
	for _, k := range []string{"commit", "built_at"} {
		if _, ok := body[k]; !ok {
			t.Errorf("key %q missing", k)
		}
	}
}

func TestBuildInfo(t *testing.T) {
	stamped := []debug.BuildSetting{
		{Key: "vcs.revision", Value: "abc123"},
		{Key: "vcs.time", Value: "2020-01-02T03:04:05Z"},
	}
	for name, c := range map[string]struct {
		bi                  *debug.BuildInfo
		version, commit, at string // ldflags values
		wantV, wantC        string
		wantAt              string
	}{
		"no build info":        {bi: nil, wantV: "dev"},
		"devel is unset":       {bi: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, wantV: "dev"},
		"commit time not used": {bi: &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}, Settings: stamped}, wantV: "v1.2.3", wantC: "abc123"},
		"ldflags win": {
			bi:      &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}, Settings: stamped},
			version: "v9.0.0", commit: "def456", at: "2026-01-01T00:00:00Z",
			wantV: "v9.0.0", wantC: "def456", wantAt: "2026-01-01T00:00:00Z",
		},
	} {
		t.Run(name, func(t *testing.T) {
			oldV, oldC, oldAt := version, commit, builtAt
			t.Cleanup(func() { version, commit, builtAt = oldV, oldC, oldAt })
			version, commit, builtAt = c.version, c.commit, c.at
			v, rev, at := buildInfo(c.bi)
			if v != c.wantV || rev != c.wantC || at != c.wantAt {
				t.Fatalf("buildInfo() = %q, %q, %q, want %q, %q, %q", v, rev, at, c.wantV, c.wantC, c.wantAt)
			}
		})
	}
}

func TestRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, newServer("127.0.0.1:0", mux())) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() after cancel = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not return after cancel")
	}

	if err := run(context.Background(), newServer("127.0.0.1:not-a-port", mux())); err == nil {
		t.Fatal("run() on an invalid address = nil, want an error")
	}
}

func TestAddr(t *testing.T) {
	t.Setenv("ZID_ADDR", "")
	if got := addr(); got != ":8080" {
		t.Fatalf("addr() with ZID_ADDR unset = %q, want :8080", got)
	}
	t.Setenv("ZID_ADDR", ":9090")
	if got := addr(); got != ":9090" {
		t.Fatalf("addr() = %q, want :9090", got)
	}
}

func TestNewServerTimeouts(t *testing.T) {
	srv := newServer(":0", mux())
	if srv.Addr != ":0" {
		t.Fatalf("Addr = %q, want :0", srv.Addr)
	}
	for name, c := range map[string]struct{ got, want time.Duration }{
		"ReadHeaderTimeout": {srv.ReadHeaderTimeout, 5 * time.Second},
		"ReadTimeout":       {srv.ReadTimeout, 10 * time.Second},
		"WriteTimeout":      {srv.WriteTimeout, 15 * time.Second},
		"IdleTimeout":       {srv.IdleTimeout, 60 * time.Second},
	} {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
}
