package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testApp(t *testing.T, provider http.HandlerFunc) *app {
	t.Helper()
	c, err := parseConfig(map[string]string{"CLIENT_ID": "test-client", "CLIENT_SECRET": "test-secret"})
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(c)
	a.storeDir = t.TempDir()
	a.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if provider == nil {
			t.Fatalf("unexpected provider call %s", r.URL.Path)
		}
		w := httptest.NewRecorder()
		provider(w, r)
		return w.Result(), nil
	})
	return a
}

const origin = "http://127.0.0.1:3000"

func request(a *app, method, path, source string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, origin+path, nil)
	if source != "" {
		r.Header.Set("Origin", source)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

func start(t *testing.T, a *app) (url.Values, *http.Cookie) {
	t.Helper()
	w := request(a, "POST", "/login", origin, nil)
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != 303 || u.Host != "www.codebuddy.cn" || u.Path != "/oauth2" {
		t.Fatalf("login status %d, location %v", w.Code, u)
	}
	q := u.Query()
	for key, want := range map[string]string{"client_id": a.clientID, "redirect_uri": a.redirectURI, "response_type": "code", "scope": "openid", "response_mode": "query", "code_challenge_method": "S256"} {
		if q.Get(key) != want {
			t.Errorf("invalid %s", key)
		}
	}
	c := w.Result().Cookies()[0]
	if q.Get("state") == "" || q.Has("client_secret") || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Fatal("invalid authorization request or cookie")
	}
	return q, c
}

func TestLoginFlow(t *testing.T) {
	var q url.Values
	var calls []string
	a := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		if r.Method != "POST" {
			t.Errorf("method %s", r.Method)
		}
		switch r.URL.Path {
		case "/oauth2/token":
			if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Error("invalid form type")
			}
			for k, v := range map[string]string{"grant_type": "authorization_code", "code": "sample", "client_secret": "test-secret", "redirect_uri": origin + "/oauth/callback", "client_id": "test-client"} {
				if r.FormValue(k) != v {
					t.Errorf("invalid %s", k)
				}
			}
			hash := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(hash[:]) != q.Get("code_challenge") {
				t.Error("invalid verifier")
			}
			fmt.Fprint(w, `{"access_token":"test-token","token_type":"Bearer","expires_in":"120"}`)
		case "/oauth2/userinfo":
			if r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("Content-Type") != "application/json" {
				t.Error("invalid userinfo request")
			}
			fmt.Fprint(w, `{"name":"<Test User>"}`)
		default:
			t.Fatal("unexpected endpoint")
		}
	})
	var cookie *http.Cookie
	q, cookie = start(t, a)
	callback := "/oauth/callback?code=sample&state=" + q.Get("state")
	for _, w := range []*httptest.ResponseRecorder{request(a, "GET", callback, "", nil), request(a, "GET", callback+"x", "", cookie)} {
		if w.Code != 400 {
			t.Fatalf("bad state status %d", w.Code)
		}
	}
	if len(calls) != 0 {
		t.Fatal("provider called before validation")
	}
	beforeLogin := time.Now()
	w := request(a, "GET", callback, "", cookie)
	if w.Code != 303 || w.Header().Get("Location") != "/console" || len(calls) != 2 {
		t.Fatalf("callback status %d, calls %v", w.Code, calls)
	}
	auth := w.Result().Cookies()[0]
	if console := request(a, "GET", w.Header().Get("Location"), "", auth); console.Code != 200 || !strings.Contains(console.Body.String(), "API 测试台") {
		t.Fatal("login redirect did not open the authenticated console")
	}
	if auth.Value == cookie.Value || auth.MaxAge != 30*24*60*60 {
		t.Fatal("invalid session rotation or lifetime")
	}
	saved, err := readLogin(a.storeDir, auth.Value)
	if err != nil || saved.expires.Before(beforeLogin.Add(30*24*time.Hour)) || saved.expires.After(time.Now().Add(30*24*time.Hour)) {
		t.Fatalf("expected a 30-day local session despite a 120-second token, got expiry %v, error %v", saved.expires, err)
	}
	raw, err := os.ReadFile(sessionPath(a.storeDir, auth.Value))
	if err != nil || strings.Contains(string(raw), "test-token") {
		t.Fatal("invalid stored profile")
	}
	if request(a, "GET", callback, "", cookie).Code != 400 {
		t.Fatal("replay accepted")
	}
	home := request(a, "GET", "/", "", auth).Body.String()
	if !strings.Contains(home, "&lt;Test User&gt;") || strings.Contains(home, "test-token") || strings.Contains(home, "test-secret") {
		t.Fatal("invalid profile page")
	}
	if request(a, "POST", "/logout", origin, auth).Code != 303 || !strings.Contains(request(a, "GET", "/", "", auth).Body.String(), "Login CodeBuddy") {
		t.Fatal("logout failed")
	}
}

func TestBrowserEntry(t *testing.T) {
	a := testApp(t, nil)
	if w := request(a, "GET", "/", "", nil); w.Header().Get("Referrer-Policy") != "strict-origin" || !strings.Contains(w.Body.String(), "Login CodeBuddy") {
		t.Fatal("invalid login page")
	}
	r := httptest.NewRequest("GET", "http://localhost:3000/", nil)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 303 || w.Header().Get("Location") != origin+"/" {
		t.Fatal("alias not redirected")
	}
	if w := request(a, "GET", "/style.css", "", nil); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Fatal("stylesheet unavailable")
	}
	for _, v := range []string{"", "null", "https://example.org"} {
		if request(a, "POST", "/login", v, nil).Code != 403 {
			t.Errorf("accepted origin %q", v)
		}
	}
	a.secret = "[Your Client Secret]"
	if request(a, "POST", "/login", origin, nil).Code != 503 {
		t.Fatal("accepted placeholder")
	}
}

func TestCallbackErrors(t *testing.T) {
	for _, args := range []string{"error=access_denied", "code=", "code=a&code=b"} {
		a := testApp(t, nil)
		q, c := start(t, a)
		path := "/oauth/callback?state=" + q.Get("state") + "&" + args
		if request(a, "GET", path, "", c).Code != 400 {
			t.Fatal("invalid callback accepted")
		}
		if request(a, "GET", "/oauth/callback?code=x&state="+q.Get("state"), "", c).Code != 400 {
			t.Fatal("failed callback reusable")
		}
	}
	for _, stage := range []string{"/oauth2/token", "/oauth2/userinfo"} {
		a := testApp(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == stage {
				http.Error(w, "private-provider-detail", 401)
				return
			}
			fmt.Fprint(w, `{"token_type":"Bearer","access_token":"test-token"}`)
		})
		q, c := start(t, a)
		w := request(a, "GET", "/oauth/callback?code=x&state="+q.Get("state"), "", c)
		if w.Code != 502 || strings.Contains(w.Body.String(), "private-provider-detail") || w.Result().Cookies()[0].MaxAge >= 0 {
			t.Fatal("invalid upstream error handling")
		}
	}
}

func TestConcurrentCallback(t *testing.T) {
	a := testApp(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "", 400) })
	q, c := start(t, a)
	var wg sync.WaitGroup
	status := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status <- request(a, "GET", "/oauth/callback?code=x&state="+q.Get("state"), "", c).Code
		}()
	}
	wg.Wait()
	first, second := <-status, <-status
	if !((first == 400 && second == 502) || (first == 502 && second == 400)) {
		t.Fatalf("duplicate callbacks: %d %d", first, second)
	}
}

func TestDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("# config\nCLIENT_SECRET='a#b=c'\nPORT=4010 # note\n"), 0600); err != nil {
		t.Fatal(err)
	}
	values, err := readEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseConfig(values)
	if err != nil {
		t.Fatal(err)
	}
	if c.secret != "a#b=c" || c.redirectURI != "http://127.0.0.1:4010/oauth/callback" {
		t.Fatal("incorrect configuration")
	}
}

func TestLoginSurvivesRestart(t *testing.T) {
	a := testApp(t, nil)
	w := httptest.NewRecorder()
	if err := a.save(w, session{profile: "test-user"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	c := w.Result().Cookies()[0]
	fresh := newApp(a.config)
	fresh.storeDir = a.storeDir
	if !strings.Contains(request(fresh, "GET", "/", "", c).Body.String(), "test-user") {
		t.Fatal("session lost on restart")
	}
	if request(fresh, "POST", "/logout", origin, c).Code != 303 || strings.Contains(request(a, "GET", "/", "", c).Body.String(), "test-user") {
		t.Fatal("logout did not revoke cookie")
	}
	if err := writeLogin(a.storeDir, c.Value, session{profile: "expired", expires: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	s, err := readLogin(a.storeDir, c.Value)
	if err != nil || s.profile != "" {
		t.Fatal("expired session restored")
	}
	if err := cleanLogins(a.storeDir, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sessionPath(a.storeDir, c.Value)); !os.IsNotExist(err) {
		t.Fatal("expired record retained")
	}
}

func TestCallbackCannotUseConsoleRoute(t *testing.T) {
	for _, path := range []string{"/console", "/console/", "/console/oauth/callback"} {
		if _, err := parseConfig(map[string]string{"REDIRECT_URI": origin + path}); err == nil {
			t.Errorf("accepted reserved callback path %s", path)
		}
	}
	if _, err := parseConfig(map[string]string{"REDIRECT_URI": origin + "/console-callback"}); err != nil {
		t.Fatal(err)
	}
}
