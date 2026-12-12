package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wasm-fyi/wasm.fyi/cli/internal/analytics"
)

const (
	hostSessionCookie  = "__Host-wasmfyi-admin"
	hostStateCookie    = "__Host-wasmfyi-oauth-state"
	localSessionCookie = "wasmfyi-admin"
	localStateCookie   = "wasmfyi-oauth-state"
)

type dashboard struct {
	analytics                       *analytics.Store
	secret                          []byte
	origin                          string
	secureCookie                    bool
	clientID, clientSecret          string
	aliases                         []string
	client                          *http.Client
	authorizeURL, tokenURL, userURL string
	mu                              sync.Mutex
	states                          map[string]int64
	streams                         chan struct{}
	activeStreams                   atomic.Int64
	development                     bool
	trustedProxies                  []*net.IPNet
	limiter                         *ipLimiter
}

type adminSession struct {
	ID      int64  `json:"id"`
	Login   string `json:"login"`
	Avatar  string `json:"avatarUrl"`
	Expires int64  `json:"exp"`
	Nonce   string `json:"nonce"`
}

type oauthState struct {
	Verifier string `json:"verifier"`
	Nonce    string `json:"nonce"`
	Expires  int64  `json:"exp"`
}

type ipBucket struct {
	tokens float64
	last   time.Time
}

type ipLimiter struct {
	mu      sync.Mutex
	buckets map[string]*ipBucket
	rate    float64
	burst   float64
}

func newIPLimiter(rate, burst float64) *ipLimiter {
	return &ipLimiter{buckets: map[string]*ipBucket{}, rate: rate, burst: burst}
}

func (l *ipLimiter) allow(ip string, now time.Time) (bool, int) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) > 4096 {
		for k, b := range l.buckets {
			if now.Sub(b.last) > 5*time.Minute {
				delete(l.buckets, k)
			}
		}
	}
	b := l.buckets[ip]
	if b == nil {
		b = &ipBucket{tokens: l.burst, last: now}
		l.buckets[ip] = b
	} else {
		elapsed := now.Sub(b.last).Seconds()
		if elapsed > 0 {
			b.tokens += elapsed * l.rate
			if b.tokens > l.burst {
				b.tokens = l.burst
			}
			b.last = now
		}
	}
	if b.tokens < 1 {
		retry := int((1-b.tokens)/l.rate) + 1
		return false, retry
	}
	b.tokens--
	return true, 0
}

func parseTrustedProxies(spec string) []*net.IPNet {
	var nets []*net.IPNet
	for _, raw := range strings.Split(spec, ",") {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			ip := net.ParseIP(s)
			if ip == nil {
				continue
			}
			if ip.To4() != nil {
				s += "/32"
			} else {
				s += "/128"
			}
		}
		if _, ipNet, err := net.ParseCIDR(s); err == nil {
			nets = append(nets, ipNet)
		}
	}
	return nets
}

func peerIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return ""
	}
	return ip.String()
}

func (d *dashboard) isTrustedProxy(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, n := range d.trustedProxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (d *dashboard) clientIP(r *http.Request) (string, error) {
	peer := peerIP(r.RemoteAddr)
	if peer == "" {
		return "", fmt.Errorf("invalid remote address")
	}
	if !d.isTrustedProxy(peer) {
		return peer, nil
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			ip := net.ParseIP(cand)
			if ip == nil {
				return peer, nil
			}
			if !d.isTrustedProxy(ip.String()) {
				return ip.String(), nil
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if ip := net.ParseIP(xri); ip != nil {
			return ip.String(), nil
		}
	}
	return peer, nil
}

func resolveAnalyticsDir(cfg Config) string {
	if cfg.AnalyticsDir != "" {
		return cfg.AnalyticsDir
	}
	if env := strings.TrimSpace(os.Getenv("WASMFYI_ANALYTICS_DIR")); env != "" {
		return env
	}
	if cfg.DataDir != "" {
		abs, err := filepath.Abs(cfg.DataDir)
		if err != nil {
			abs = cfg.DataDir
		}
		if st, err := os.Stat(filepath.Join(abs, "analytics.sqlite")); err == nil && !st.IsDir() {
			return abs
		}
		parent := filepath.Dir(abs)
		if st, err := os.Stat(filepath.Join(parent, "analytics.sqlite")); err == nil && !st.IsDir() {
			return parent
		}
		// Never place analytics.sqlite inside a git data checkout directory.
		if _, err := os.Stat(filepath.Join(abs, ".git")); err == nil {
			if _, err := os.Stat(filepath.Join(parent, "package.json")); err == nil {
				return filepath.Join(parent, ".wasmfyi", "analytics")
			}
			return parent
		}
		return abs
	}
	return filepath.Join(os.TempDir(), "wasmfyi-analytics")
}

func resolveGeoIPDir(analyticsDir string) string {
	if env := strings.TrimSpace(os.Getenv("WASMFYI_GEOIP_DIR")); env != "" {
		return env
	}
	candidates := []string{
		filepath.Join(analyticsDir, "geoip"),
		"/var/lib/wasmfyi/geoip",
		"/usr/share/GeoIP",
	}
	for _, dir := range candidates {
		for _, name := range []string{"dbip-city-lite.mmdb", "GeoLite2-City.mmdb"} {
			if st, err := os.Stat(filepath.Join(dir, name)); err == nil && !st.IsDir() {
				return dir
			}
		}
	}
	return ""
}

func (s *Server) enableDashboard() error {
	analyticsDir := resolveAnalyticsDir(s.cfg)
	geoDir := resolveGeoIPDir(analyticsDir)

	development := os.Getenv("WASMFYI_DEV_ADMIN") == "1"
	origin := strings.TrimSpace(os.Getenv("WASMFYI_DASHBOARD_ORIGIN"))
	if origin == "" {
		if development && s.cfg.ListenAddr != "" {
			host, port, err := net.SplitHostPort(s.cfg.ListenAddr)
			if err == nil && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
				origin = "http://" + host + ":" + port
			} else {
				origin = "https://wasm.fyi"
			}
		} else {
			origin = "https://wasm.fyi"
		}
	}
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" || (u.Path != "" && u.Path != "/") ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return fmt.Errorf("invalid WASMFYI_DASHBOARD_ORIGIN %q", origin)
	}
	origin = strings.TrimSuffix(origin, "/")

	if development && s.cfg.ListenAddr != "" {
		host, _, splitErr := net.SplitHostPort(s.cfg.ListenAddr)
		ip := net.ParseIP(host)
		originIP := net.ParseIP(u.Hostname())
		if splitErr != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) ||
			(u.Hostname() != "localhost" && (originIP == nil || !originIP.IsLoopback())) {
			return fmt.Errorf("WASMFYI_DEV_ADMIN is restricted to loopback listeners and loopback origins")
		}
	}

	secret, err := dashboardSecret(analyticsDir)
	if err != nil {
		return err
	}
	store, err := analytics.Open(analyticsDir, geoDir)
	if err != nil {
		return err
	}
	store.SetSelectionLookup(s.selectionKnown)

	aliases := strings.Split(os.Getenv("WASMFYI_ADMIN_GITHUB_LOGINS"), ",")
	if len(aliases) == 1 && strings.TrimSpace(aliases[0]) == "" {
		aliases = []string{"JairusSW"}
	}
	for i := range aliases {
		aliases[i] = strings.TrimSpace(aliases[i])
		if aliases[i] == "" || len(aliases[i]) > 39 {
			_ = store.Close()
			return fmt.Errorf("invalid WASMFYI_ADMIN_GITHUB_LOGINS allowlist")
		}
	}

	proxies := parseTrustedProxies(s.cfg.TrustedProxies)
	if len(proxies) == 0 {
		// Default to trusting loopback reverse proxies (e.g. local Caddy).
		proxies = parseTrustedProxies("127.0.0.1/32,::1/128")
	}

	s.dash = &dashboard{
		analytics:      store,
		secret:         secret,
		origin:         origin,
		secureCookie:   u.Scheme == "https",
		clientID:       strings.TrimSpace(os.Getenv("WASMFYI_GITHUB_CLIENT_ID")),
		clientSecret:   strings.TrimSpace(os.Getenv("WASMFYI_GITHUB_CLIENT_SECRET")),
		aliases:        aliases,
		client:         &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		authorizeURL:   "https://github.com/login/oauth/authorize",
		tokenURL:       "https://github.com/login/oauth/access_token",
		userURL:        "https://api.github.com/user",
		states:         map[string]int64{},
		streams:        make(chan struct{}, 12),
		development:    development,
		trustedProxies: proxies,
		limiter:        newIPLimiter(60, 120),
	}
	return nil
}

func (s *Server) selectionKnown(_ context.Context, kind, value string) (bool, error) {
	if value == "" {
		return false, nil
	}
	snap := s.snap.Load()
	if snap == nil || snap.dataset == nil {
		return true, nil
	}
	ds := snap.dataset
	switch kind {
	case "runtime":
		for _, ad := range ds.Adapters {
			if ad.ID == value {
				return true, nil
			}
			for _, b := range ad.Backends {
				cid := ad.ID + "-" + b.ID
				if cid == value || mapEngineToUI(cid) == value {
					return true, nil
				}
			}
		}
		for _, byEng := range ds.Latest {
			for eid := range byEng {
				if eid == value || mapEngineToUI(eid) == value {
					return true, nil
				}
			}
		}
		return false, nil
	case "workload":
		if strings.HasPrefix(value, "scorp/") {
			return true, nil
		}
		if ds.Corpus != nil {
			for _, w := range ds.Corpus.Workloads {
				if w.ID == value || mapWorkloadToUI(w.ID) == value {
					return true, nil
				}
			}
		}
		return false, nil
	}
	return false, nil
}

func dashboardSecret(directory string) ([]byte, error) {
	if secret := os.Getenv("WASMFYI_SESSION_SECRET"); secret != "" {
		if len(secret) < 32 {
			return nil, fmt.Errorf("WASMFYI_SESSION_SECRET requires at least 32 bytes")
		}
		return []byte(secret), nil
	}
	path := strings.TrimSpace(os.Getenv("WASMFYI_SESSION_SECRET_FILE"))
	if path == "" {
		path = filepath.Join(directory, "session-secret")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() != 32 {
			return nil, fmt.Errorf("session secret %s must be a private 32-byte regular file", path)
		}
		secret, err := os.ReadFile(path)
		if err != nil || len(secret) != 32 {
			return nil, fmt.Errorf("session secret must contain exactly 32 bytes")
		}
		return secret, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return dashboardSecret(directory)
	}
	if err != nil {
		return nil, err
	}
	_, wErr := f.Write(secret)
	if wErr == nil {
		wErr = f.Sync()
	}
	cErr := f.Close()
	if wErr != nil {
		return nil, wErr
	}
	if cErr != nil {
		return nil, cErr
	}
	return secret, nil
}

func randomNonce() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (d *dashboard) sessionCookieName() string {
	if d.secureCookie {
		return hostSessionCookie
	}
	return localSessionCookie
}

func (d *dashboard) stateCookieName() string {
	if d.secureCookie {
		return hostStateCookie
	}
	return localStateCookie
}

func (d *dashboard) sign(kind string, v any) string {
	b, _ := json.Marshal(v)
	m := hmac.New(sha256.New, d.secret)
	m.Write([]byte(kind + "\x00"))
	m.Write(b)
	return base64.RawURLEncoding.EncodeToString(b) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (d *dashboard) parse(kind, token string, out any) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || len(token) > 2048 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, d.secret)
	m.Write([]byte(kind + "\x00"))
	m.Write(b)
	return hmac.Equal(sig, m.Sum(nil)) && json.Unmarshal(b, out) == nil
}

func (d *dashboard) setCookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   d.secureCookie,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   age,
		Expires:  time.Now().Add(time.Duration(age) * time.Second),
	})
}

func (d *dashboard) developmentAllowed(r *http.Request) bool {
	if !d.development {
		return false
	}
	peer := net.ParseIP(peerIP(r.RemoteAddr))
	if peer == nil || !peer.IsLoopback() {
		return false
	}
	client, err := d.clientIP(r)
	if err != nil {
		return false
	}
	ip := net.ParseIP(client)
	return ip != nil && ip.IsLoopback()
}

func (d *dashboard) session(r *http.Request) (adminSession, bool) {
	if d.development {
		if d.developmentAllowed(r) {
			return adminSession{Login: "local-developer", Expires: time.Now().Add(7 * 24 * time.Hour).Unix()}, true
		}
		return adminSession{}, false
	}
	var s adminSession
	c, err := r.Cookie(d.sessionCookieName())
	if err != nil || !d.parse("session", c.Value, &s) ||
		s.Expires <= time.Now().Unix() ||
		s.Expires > time.Now().Add(7*24*time.Hour+time.Minute).Unix() ||
		s.Nonce == "" ||
		!d.analytics.Pinned(r.Context(), d.aliases, s.ID) ||
		d.analytics.Revoked(r.Context(), s.Nonce) {
		return s, false
	}
	return s, true
}

func (d *dashboard) authorized(r *http.Request, s adminSession) bool {
	if d.development {
		return d.developmentAllowed(r)
	}
	return d.analytics.Pinned(r.Context(), d.aliases, s.ID) && !d.analytics.Revoked(r.Context(), s.Nonce)
}

func (d *dashboard) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == d.origin {
		return true
	}
	if d.development && d.developmentAllowed(r) && origin != "" {
		u, err := url.Parse(origin)
		if err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1") {
			return true
		}
	}
	return false
}

func adminJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) registerDashboardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/auth/", s.handleDashboardRequest)
	mux.HandleFunc("/api/admin/", s.handleDashboardRequest)
	mux.HandleFunc("/api/event", s.handleDashboardRequest)
}

func (s *Server) handleDashboardRequest(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimSuffix(r.URL.Path, "/")
	w.Header().Set("Cache-Control", "no-store")
	d := s.dash
	if d == nil {
		if p == "/api/event" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		adminJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "sign-in not configured", "configured": false})
		return
	}

	client, err := d.clientIP(r)
	if err != nil {
		adminJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid client address"})
		return
	}
	if allowed, retry := d.limiter.allow(client, time.Now()); !allowed {
		w.Header().Set("Retry-After", fmt.Sprint(retry))
		adminJSON(w, http.StatusTooManyRequests, map[string]string{"error": "client request limit"})
		return
	}

	if p == "/api/event" {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.handlePageEvent(w, r, client)
		return
	}

	if p == "/auth/me" && r.Method == http.MethodGet {
		if sess, ok := d.session(r); ok {
			adminJSON(w, http.StatusOK, map[string]any{
				"login":       sess.Login,
				"avatarUrl":   sess.Avatar,
				"development": d.development,
			})
		} else {
			adminJSON(w, http.StatusUnauthorized, map[string]any{
				"error":      "sign-in required",
				"configured": d.clientID != "" && d.clientSecret != "",
			})
		}
		return
	}

	if p == "/auth/logout" && r.Method == http.MethodPost {
		if !d.sameOrigin(r) {
			adminJSON(w, http.StatusForbidden, map[string]string{"error": "same-origin request required"})
			return
		}
		if sess, ok := d.session(r); ok && !d.development {
			if err := d.analytics.Revoke(r.Context(), sess.Nonce, sess.Expires); err != nil {
				adminJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "logout unavailable"})
				return
			}
		}
		d.setCookie(w, d.sessionCookieName(), "", -1)
		d.setCookie(w, d.stateCookieName(), "", -1)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if p == "/auth/github/login" && r.Method == http.MethodGet {
		d.handleLogin(w, r)
		return
	}
	if p == "/auth/github/callback" && r.Method == http.MethodGet {
		d.handleCallback(w, r)
		return
	}
	if strings.HasPrefix(p, "/auth/") {
		adminJSON(w, http.StatusNotFound, map[string]string{"error": "unknown authentication endpoint"})
		return
	}

	sess, ok := d.session(r)
	if !ok {
		adminJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign-in required"})
		return
	}

	if p == "/api/admin/refresh" {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !d.sameOrigin(r) {
			adminJSON(w, http.StatusForbidden, map[string]string{"error": "same-origin request required"})
			return
		}
		if err := s.ReloadAndBake(s.cfg.SyncRepoURL != ""); err != nil {
			adminJSON(w, http.StatusInternalServerError, map[string]string{"error": "refresh failed: " + err.Error()})
			return
		}
		snap := s.snap.Load()
		adminJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"revision": snap.revision,
			"bakedAt":  snap.bakedAt.UnixMilli(),
			"machines": len(snap.dataset.Latest),
		})
		return
	}

	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	allowedField := ""
	if p == "/api/admin/analytics" {
		allowedField = "range"
	} else if p == "/api/admin/bandwidth" {
		allowedField = "window"
	}
	if len(r.URL.RawQuery) > 256 {
		adminJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid query"})
		return
	}
	for key, values := range r.URL.Query() {
		if key != allowedField || len(values) != 1 {
			adminJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid query"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var v any
	var qErr error
	switch p {
	case "/api/admin/analytics":
		rangeName := r.URL.Query().Get("range")
		if rangeName == "" {
			rangeName = "24h"
		}
		if rangeName != "1h" && rangeName != "24h" && rangeName != "7d" && rangeName != "30d" {
			adminJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid range"})
			return
		}
		v, qErr = d.analytics.Analytics(ctx, rangeName, time.Now())
	case "/api/admin/bandwidth":
		window := r.URL.Query().Get("window")
		if window == "" {
			window = "1d"
		}
		if window != "1h" && window != "1d" && window != "1w" && window != "1m" {
			adminJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid window"})
			return
		}
		v, qErr = d.analytics.Bandwidth(ctx, window, time.Now())
	case "/api/admin/totals":
		v, qErr = d.analytics.Totals(ctx)
	case "/api/admin/system":
		v = s.buildSystemInfo()
	case "/api/admin/live":
		d.handleStream(w, r, sess)
		return
	default:
		adminJSON(w, http.StatusNotFound, map[string]string{"error": "unknown dashboard endpoint"})
		return
	}
	if qErr != nil {
		adminJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "analytics temporarily unavailable"})
		return
	}
	adminJSON(w, http.StatusOK, v)
}

func (d *dashboard) handleLogin(w http.ResponseWriter, r *http.Request) {
	if d.clientID == "" || d.clientSecret == "" {
		adminJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "sign-in not configured", "configured": false})
		return
	}
	nonce := randomNonce()
	verifier := randomNonce()
	if nonce == "" || verifier == "" {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	challenge := sha256.Sum256([]byte(verifier))
	expiry := time.Now().Add(10 * time.Minute).Unix()
	d.mu.Lock()
	for key, exp := range d.states {
		if exp < time.Now().Unix() {
			delete(d.states, key)
		}
	}
	if len(d.states) >= 1024 {
		d.mu.Unlock()
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	d.states[nonce] = expiry
	d.mu.Unlock()
	d.setCookie(w, d.stateCookieName(), d.sign("state", oauthState{verifier, nonce, expiry}), 600)
	q := url.Values{
		"client_id":             {d.clientID},
		"redirect_uri":          {d.origin + "/auth/github/callback"},
		"state":                 {nonce},
		"scope":                 {""},
		"allow_signup":          {"false"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	http.Redirect(w, r, d.authorizeURL+"?"+q.Encode(), http.StatusFound)
}

func (d *dashboard) handleCallback(w http.ResponseWriter, r *http.Request) {
	d.setCookie(w, d.stateCookieName(), "", -1)
	var state oauthState
	c, err := r.Cookie(d.stateCookieName())
	if err != nil || !d.parse("state", c.Value, &state) || state.Expires <= time.Now().Unix() || !hmac.Equal([]byte(state.Nonce), []byte(r.URL.Query().Get("state"))) {
		adminJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid OAuth state"})
		return
	}
	d.mu.Lock()
	exp, ok := d.states[state.Nonce]
	delete(d.states, state.Nonce)
	d.mu.Unlock()
	code := r.URL.Query().Get("code")
	if !ok || exp <= time.Now().Unix() || code == "" || len(code) > 1024 {
		adminJSON(w, http.StatusBadRequest, map[string]string{"error": "expired OAuth state"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	body := url.Values{
		"client_id":     {d.clientID},
		"client_secret": {d.clientSecret},
		"code":          {code},
		"code_verifier": {state.Verifier},
		"redirect_uri":  {d.origin + "/auth/github/callback"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, d.tokenURL, strings.NewReader(body.Encode()))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Access string `json:"access_token"`
		Scope  string `json:"scope"`
	}
	if !d.githubJSON(req, &token) || token.Access == "" || token.Scope != "" {
		adminJSON(w, http.StatusBadGateway, map[string]string{"error": "GitHub authorization failed; public-profile-only permission required"})
		return
	}
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, d.userURL, nil)
	req.Header.Set("Authorization", "Bearer "+token.Access)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	var user struct {
		ID     int64  `json:"id"`
		Login  string `json:"login"`
		Avatar string `json:"avatar_url"`
	}
	if !d.githubJSON(req, &user) {
		adminJSON(w, http.StatusBadGateway, map[string]string{"error": "GitHub profile unavailable"})
		return
	}
	token.Access = ""
	allowed, err := d.analytics.Allow(ctx, d.aliases, user.Login, user.ID)
	if err != nil {
		adminJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "authorization unavailable"})
		return
	}
	if !allowed {
		adminJSON(w, http.StatusForbidden, map[string]string{"error": "GitHub account is not an administrator"})
		return
	}
	nonce := randomNonce()
	if nonce == "" {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	avatar, err := url.Parse(user.Avatar)
	if err != nil || avatar.Scheme != "https" || avatar.Host != "avatars.githubusercontent.com" {
		user.Avatar = ""
	}
	sess := adminSession{
		ID:      user.ID,
		Login:   user.Login,
		Avatar:  user.Avatar,
		Expires: time.Now().Add(7 * 24 * time.Hour).Unix(),
		Nonce:   nonce,
	}
	d.setCookie(w, d.sessionCookieName(), d.sign("session", sess), 7*24*3600)
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func (d *dashboard) githubJSON(req *http.Request, out any) bool {
	req.Header.Set("User-Agent", "wasm.fyi admin OAuth")
	resp, err := d.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	return err == nil && len(b) <= 65536 && json.Unmarshal(b, out) == nil
}

func (d *dashboard) handleStream(w http.ResponseWriter, r *http.Request, sess adminSession) {
	select {
	case d.streams <- struct{}{}:
		d.activeStreams.Add(1)
		defer func() {
			d.activeStreams.Add(-1)
			<-d.streams
		}()
	default:
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if time.Now().Unix() >= sess.Expires || !d.authorized(r, sess) {
			return
		}
		_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		b, _ := json.Marshal(d.analytics.Live(time.Now()))
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		if err := rc.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) handlePageEvent(w http.ResponseWriter, r *http.Request, ip string) {
	d := s.dash
	if !d.sameOrigin(r) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Header.Get("DNT") == "1" || r.Header.Get("Sec-GPC") == "1" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	defer r.Body.Close()
	var body struct {
		Path     string `json:"path"`
		Referrer string `json:"referrer"`
		Screen   string `json:"screen"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !analytics.ValidPagePath(body.Path) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	cleanPath := analytics.CleanPath(body.Path)
	if cleanPath == "/other" || strings.HasPrefix(cleanPath, "/dashboard") || strings.HasPrefix(cleanPath, "/auth/") || strings.HasPrefix(cleanPath, "/api/") || strings.HasPrefix(cleanPath, "/admin/") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if body.Screen != "Desktop" && body.Screen != "Mobile" && body.Screen != "Tablet" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	agent, browser, _ := analytics.Family(r.UserAgent())
	now := time.Now()
	ref := "Direct / none"
	if body.Referrer != "" {
		ref = analytics.ReferrerHost("https://" + body.Referrer)
	}
	workload := analytics.ExtractWorkloadFromPage(body.Path)
	d.analytics.Enqueue(analytics.Input{
		IP: ip,
		Event: analytics.Event{
			At:       now,
			ID:       d.analytics.Identity(now, ip, agent),
			Origin:   0,
			Pageview: true,
			Path:     cleanPath,
			Referrer: ref,
			Device:   body.Screen,
			Browser:  browser,
			Agent:    agent,
			Workload: workload,
		},
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) buildSystemInfo() map[string]any {
	snap := s.snap.Load()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	type machineInfo struct {
		ID            string `json:"id"`
		Label         string `json:"label"`
		OS            string `json:"os"`
		Arch          string `json:"arch"`
		Engines       int    `json:"engines"`
		Workloads     int    `json:"workloads"`
		ScorpEngines  int    `json:"scorpEngines"`
		HistoryDays   int    `json:"historyDays"`
		LatestCapture string `json:"latestCapture"`
	}
	mids := make([]string, 0, len(snap.dataset.Latest))
	for id := range snap.dataset.Latest {
		mids = append(mids, id)
	}
	sort.Strings(mids)
	machines := make([]machineInfo, 0, len(mids))
	for _, mid := range mids {
		mi := snap.dataset.Machines[mid]
		reps := snap.dataset.Latest[mid]
		latestCap := ""
		maxWL := 0
		scorpN := 0
		for _, rep := range reps {
			if rep.GeneratedAt > latestCap {
				latestCap = rep.GeneratedAt
			}
			if len(rep.Results) > maxWL {
				maxWL = len(rep.Results)
			}
			if rep.Scorp != nil && len(rep.Scorp.Workloads) > 0 {
				scorpN++
			}
		}
		machines = append(machines, machineInfo{
			ID:            mid,
			Label:         mi.Label,
			OS:            mi.OS,
			Arch:          mi.Arch,
			Engines:       len(reps),
			Workloads:     maxWL,
			ScorpEngines:  scorpN,
			HistoryDays:   len(snap.dataset.History[mid]),
			LatestCapture: latestCap,
		})
	}
	corporaCount := 0
	if snap.dataset.Corpus != nil {
		corporaCount = snap.dataset.Corpus.Count
	}
	var dbSize int64
	var dropped uint64
	var activeStreams int64
	var geo analytics.GeoStatus
	var oauthConfigured bool
	if s.dash != nil {
		dbSize = s.dash.analytics.DBSizeBytes()
		dropped = s.dash.analytics.Dropped()
		activeStreams = s.dash.activeStreams.Load()
		geo = s.dash.analytics.GeoInfo()
		oauthConfigured = s.dash.clientID != "" && s.dash.clientSecret != ""
	}
	return map[string]any{
		"uptimeSec":       int64(time.Since(s.startedAt).Seconds()),
		"startedAt":       s.startedAt.UnixMilli(),
		"goVersion":       runtime.Version(),
		"os":              runtime.GOOS,
		"arch":            runtime.GOARCH,
		"goroutines":      runtime.NumGoroutine(),
		"heapAllocBytes":  ms.HeapAlloc,
		"sysBytes":        ms.Sys,
		"revision":        snap.revision,
		"bakedAt":         snap.bakedAt.UnixMilli(),
		"adaptersCount":   len(snap.dataset.Adapters),
		"corporaCount":    corporaCount,
		"dbSizeBytes":     dbSize,
		"droppedEvents":   dropped,
		"activeStreams":   activeStreams,
		"geo":             geo,
		"oauthConfigured": oauthConfigured,
		"syncEnabled":     s.cfg.SyncRepoURL != "",
		"machines":        machines,
	}
}

func (s *Server) recordRequestTelemetry(r *http.Request, status int, down, up int64, latency time.Duration) {
	d := s.dash
	if d == nil {
		return
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/admin/") || strings.HasPrefix(p, "/auth/") || p == "/healthz" || p == "/readyz" || strings.TrimSuffix(p, "/") == "/api/event" {
		return
	}
	finished := time.Now()
	isAPI := analytics.IsAPIPath(p)
	event := analytics.Event{
		At:     finished,
		Status: status,
		Method: r.Method,
		Path:   analytics.CleanPath(p),
		Down:   down,
		Up:     up,
		MS:     float64(latency) / float64(time.Millisecond),
	}
	if r.Header.Get("DNT") == "1" || r.Header.Get("Sec-GPC") == "1" {
		d.analytics.Enqueue(analytics.Input{
			Event: analytics.Event{At: finished, APIBytes: isAPI, Down: down, Up: up},
		})
		return
	}
	event.API = isAPI
	if isAPI {
		ip, err := d.clientIP(r)
		if err == nil {
			event.Agent, event.Browser, _ = analytics.Family(r.UserAgent())
			event.Origin = analytics.Classify(d.origin, r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin"), r.Header.Get("Referer"), r.UserAgent())
			if event.Origin == 0 {
				event.ID = d.analytics.Identity(finished, ip, event.Agent)
			}
			rt := analytics.BoundedSelection(r.URL.Query().Get("engine"))
			if rt == "" {
				rt = analytics.ExtractRuntimeFromPath(p)
			}
			event.Runtime = rt
			event.Workload = analytics.BoundedSelection(r.URL.Query().Get("workload"))
			d.analytics.Enqueue(analytics.Input{Event: event, IP: ip})
			return
		}
		d.analytics.Enqueue(analytics.Input{
			Event: analytics.Event{At: finished, APIBytes: true, Down: down, Up: up},
		})
		return
	}
	d.analytics.Enqueue(analytics.Input{Event: event})
}

type countingReadCloser struct {
	rc   io.ReadCloser
	read int64
}

func (c *countingReadCloser) Read(p []byte) (int, error) {
	n, err := c.rc.Read(p)
	c.read += int64(n)
	return n, err
}

func (c *countingReadCloser) Close() error {
	return c.rc.Close()
}

type observedResponseWriter struct {
	http.ResponseWriter
	code        int
	wroteHeader bool
	written     int64
}

func (o *observedResponseWriter) WriteHeader(code int) {
	if !o.wroteHeader {
		o.code = code
		o.wroteHeader = true
		o.ResponseWriter.WriteHeader(code)
	}
}

func (o *observedResponseWriter) Write(p []byte) (int, error) {
	if !o.wroteHeader {
		o.WriteHeader(http.StatusOK)
	}
	n, err := o.ResponseWriter.Write(p)
	o.written += int64(n)
	return n, err
}

func (o *observedResponseWriter) Flush() {
	if f, ok := o.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (o *observedResponseWriter) Unwrap() http.ResponseWriter {
	return o.ResponseWriter
}

func init() {
	// Keep log imported if needed for future diagnostics.
	_ = log.Flags
}
