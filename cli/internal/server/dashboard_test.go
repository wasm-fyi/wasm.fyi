package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDashboardAuthEndpointsAndTelemetry(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	dataDir := t.TempDir()
	analyticsDir := t.TempDir()
	seedFixtureData(t, dataDir)

	t.Setenv("WASMFYI_DEV_ADMIN", "0")
	t.Setenv("WASMFYI_DASHBOARD_ORIGIN", "https://wasm.fyi")
	t.Setenv("WASMFYI_ADMIN_GITHUB_LOGINS", "JairusSW")
	t.Setenv("WASMFYI_GITHUB_CLIENT_ID", "test-client-id")
	t.Setenv("WASMFYI_GITHUB_CLIENT_SECRET", "test-client-secret")

	srv, err := New(Config{
		ListenAddr:     "127.0.0.1:8090",
		TrustedProxies: "127.0.0.1/32",
		DataDir:        dataDir,
		AnalyticsDir:   analyticsDir,
		AdaptersDir:    filepath.Join(root, "adapters"),
		CorporaDir:     filepath.Join(root, "corpora"),
		FrontendDir:    seedFixtureFrontend(t),
		SchedulesPath:  filepath.Join(root, "schedules.json"),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	defer srv.Close()
	h := srv.Handler()

	// 1. Unauthenticated /auth/me returns 401 with configured:true
	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.RemoteAddr = "127.0.0.1:43210"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /auth/me unauth: status %d, want 401", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"configured":true`) {
		t.Fatalf("GET /auth/me body=%s, want configured:true", rec.Body.String())
	}

	// 2. Unauthenticated /api/admin/analytics returns 401
	req = httptest.NewRequest(http.MethodGet, "/api/admin/analytics?range=7d", nil)
	req.RemoteAddr = "127.0.0.1:43210"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/admin/analytics unauth: status %d, want 401", rec.Code)
	}

	// 3. Record pageview via /api/event (with trusted proxy X-Forwarded-For) and API requests
	evReq := httptest.NewRequest(http.MethodPost, "/api/event", strings.NewReader(`{"path":"/bench/kernels/image-blur","referrer":"github.com","screen":"Desktop"}`))
	evReq.RemoteAddr = "127.0.0.1:43211"
	evReq.Header.Set("Origin", "https://wasm.fyi")
	evReq.Header.Set("X-Forwarded-For", "198.51.100.42")
	evReq.Header.Set("User-Agent", "Mozilla/5.0 Chrome/131.0")
	evRec := httptest.NewRecorder()
	h.ServeHTTP(evRec, evReq)
	if evRec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/event: status %d, want 204", evRec.Code)
	}

	// Cross-origin /api/event rejected
	badEv := httptest.NewRequest(http.MethodPost, "/api/event", strings.NewReader(`{"path":"/","referrer":"","screen":"Desktop"}`))
	badEv.RemoteAddr = "127.0.0.1:43212"
	badEv.Header.Set("Origin", "https://evil.example")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badEv)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin /api/event: status %d, want 403", badRec.Code)
	}

	// Programmatic API call & Bot call to /llms.txt
	apiReq := httptest.NewRequest(http.MethodGet, "/api/v1/results/darwin-arm64/wago-railshot.json", nil)
	apiReq.RemoteAddr = "127.0.0.1:43213"
	apiReq.Header.Set("X-Forwarded-For", "203.0.113.7")
	apiReq.Header.Set("User-Agent", "curl/8.7.1")
	apiRec := httptest.NewRecorder()
	h.ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/results: status %d", apiRec.Code)
	}

	botReq := httptest.NewRequest(http.MethodGet, "/llms.txt", nil)
	botReq.RemoteAddr = "127.0.0.1:43214"
	botReq.Header.Set("X-Forwarded-For", "203.0.113.8")
	botReq.Header.Set("User-Agent", "ClaudeBot/1.0")
	botRec := httptest.NewRecorder()
	h.ServeHTTP(botRec, botReq)
	if botRec.Code != http.StatusOK {
		t.Fatalf("GET /llms.txt: status %d", botRec.Code)
	}

	srv.dash.analytics.Flush()

	// 4. Mock GitHub OAuth flow end-to-end
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "gho_test", "scope": ""})
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 12345, "login": "JairusSW", "avatar_url": "https://avatars.githubusercontent.com/u/12345"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer gh.Close()
	srv.dash.authorizeURL = gh.URL + "/authorize"
	srv.dash.tokenURL = gh.URL + "/token"
	srv.dash.userURL = gh.URL + "/user"

	loginReq := httptest.NewRequest(http.MethodGet, "/auth/github/login", nil)
	loginReq.RemoteAddr = "127.0.0.1:43215"
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusFound {
		t.Fatalf("GET /auth/github/login: status %d, want 302", loginRec.Code)
	}
	loc, _ := loginRec.Result().Location()
	stateParam := loc.Query().Get("state")
	var stateCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == hostStateCookie {
			stateCookie = c
		}
	}
	if stateCookie == nil || stateParam == "" {
		t.Fatalf("missing OAuth state cookie or param")
	}

	cbReq := httptest.NewRequest(http.MethodGet, "/auth/github/callback?code=abc&state="+stateParam, nil)
	cbReq.RemoteAddr = "127.0.0.1:43216"
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	h.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusSeeOther {
		t.Fatalf("GET /auth/github/callback: status %d, body=%s", cbRec.Code, cbRec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == hostSessionCookie {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatalf("missing admin session cookie")
	}

	// 5. Authenticated /auth/me, /api/admin/analytics, bandwidth, totals, system, refresh
	for _, ep := range []string{
		"/auth/me",
		"/api/admin/totals",
		"/api/admin/analytics?range=1h",
		"/api/admin/analytics?range=24h",
		"/api/admin/bandwidth?window=1d",
		"/api/admin/system",
	} {
		r := httptest.NewRequest(http.MethodGet, ep, nil)
		r.RemoteAddr = "127.0.0.1:43217"
		r.AddCookie(sessionCookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d, body=%s", ep, w.Code, w.Body.String())
		}
	}

	// Verify analytics recorded our pageview, curl client, bot, runtime, and workload
	anReq := httptest.NewRequest(http.MethodGet, "/api/admin/analytics?range=24h", nil)
	anReq.RemoteAddr = "127.0.0.1:43218"
	anReq.AddCookie(sessionCookie)
	anRec := httptest.NewRecorder()
	h.ServeHTTP(anRec, anReq)
	body := anRec.Body.String()
	for _, want := range []string{`"curl/8"`, `"ClaudeBot/1"`, `"/llms.txt"`, `"wago-railshot"`, `"kernels/image-blur"`} {
		if !strings.Contains(body, want) {
			t.Errorf("analytics JSON missing %s (got %.400s)", want, body)
		}
	}

	// Verify authenticated POST /api/admin/refresh
	refReq := httptest.NewRequest(http.MethodPost, "/api/admin/refresh", nil)
	refReq.RemoteAddr = "127.0.0.1:43219"
	refReq.Header.Set("Origin", "https://wasm.fyi")
	refReq.AddCookie(sessionCookie)
	refRec := httptest.NewRecorder()
	h.ServeHTTP(refRec, refReq)
	if refRec.Code != http.StatusOK || !strings.Contains(refRec.Body.String(), `"ok":true`) {
		t.Fatalf("POST /api/admin/refresh: status %d body=%s", refRec.Code, refRec.Body.String())
	}

	// 6. Verify /api/admin/live SSE streams immediately without gzip buffering!
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	liveReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/admin/live", nil)
	liveReq.Header.Set("Accept-Encoding", "gzip")
	liveReq.Header.Set("Accept", "text/event-stream")
	liveReq.AddCookie(sessionCookie)
	liveResp, err := http.DefaultClient.Do(liveReq)
	if err != nil {
		t.Fatalf("GET /api/admin/live: %v", err)
	}
	defer liveResp.Body.Close()
	if liveResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/admin/live status=%d", liveResp.StatusCode)
	}
	if ct := liveResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("GET /api/admin/live Content-Type=%q", ct)
	}
	line, err := bufio.NewReader(liveResp.Body).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "data: ") || !strings.Contains(line, `"rate"`) {
		t.Fatalf("unexpected SSE first line: %q err=%v", line, err)
	}
	cancel()

	// 7. Logout revokes session
	outReq := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	outReq.RemoteAddr = "127.0.0.1:43220"
	outReq.Header.Set("Origin", "https://wasm.fyi")
	outReq.AddCookie(sessionCookie)
	outRec := httptest.NewRecorder()
	h.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusNoContent {
		t.Fatalf("POST /auth/logout: status %d", outRec.Code)
	}

	// Old cookie is now rejected
	afterReq := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	afterReq.RemoteAddr = "127.0.0.1:43221"
	afterReq.AddCookie(sessionCookie)
	afterRec := httptest.NewRecorder()
	h.ServeHTTP(afterRec, afterReq)
	if afterRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked cookie should return 401, got %d", afterRec.Code)
	}
}

func TestDashboardDevModeLoopbackOnly(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	t.Setenv("WASMFYI_DEV_ADMIN", "1")
	t.Setenv("WASMFYI_DASHBOARD_ORIGIN", "")

	srv, err := New(Config{
		ListenAddr:   "127.0.0.1:8788",
		DataDir:      t.TempDir(),
		AnalyticsDir: t.TempDir(),
		AdaptersDir:  filepath.Join(root, "adapters"),
		CorporaDir:   filepath.Join(root, "corpora"),
		FrontendDir:  seedFixtureFrontend(t),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	defer srv.Close()
	h := srv.Handler()

	// Loopback request succeeds in dev mode
	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"development":true`) {
		t.Fatalf("dev loopback /auth/me: status %d body=%s", rec.Code, rec.Body.String())
	}

	// Non-loopback client IP via trusted proxy is rejected even in dev mode
	remoteReq := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	remoteReq.RemoteAddr = "127.0.0.1:50001"
	remoteReq.Header.Set("X-Forwarded-For", "198.51.100.99")
	remoteRec := httptest.NewRecorder()
	h.ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusUnauthorized {
		t.Fatalf("dev non-loopback /auth/me: status %d, want 401", remoteRec.Code)
	}
}
