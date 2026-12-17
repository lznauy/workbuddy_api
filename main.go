package main

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed login.html style.css
var assets embed.FS
var page = template.Must(template.ParseFS(assets, "login.html"))
var beijingTime = time.FixedZone("UTC+8", 8*60*60)

const loginLifetime = 30 * 24 * time.Hour

type session struct {
	guest                       bool
	credentials                 credentialSet
	enterpriseID, enterpriseKey string
	state, verifier, profile    string
	expires                     time.Time
}

type app struct {
	config
	storeDir string
	client   *http.Client
	mu       sync.Mutex
	sessions map[string]session
}

func newApp(c config) *app {
	scope := sha256.Sum256([]byte(c.clientID + "\x00" + c.redirectURI + "\x00" + c.authorize.String()))
	return &app{config: c, storeDir: filepath.Join(".sessions", base64.RawURLEncoding.EncodeToString(scope[:])), sessions: make(map[string]session), client: &http.Client{
		Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func randomID() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func (a *app) cookie() http.Cookie {
	c := http.Cookie{Name: "cb_session", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if a.callback.Scheme == "https" {
		c.Name = "__Host-cb_session"
		c.Secure = true
	}
	return c
}

func (a *app) save(w http.ResponseWriter, s session, ttl time.Duration) error {
	id := randomID()
	s.expires = time.Now().Add(ttl)
	if s.profile != "" {
		if err := writeLogin(a.storeDir, id, s); err != nil {
			return err
		}
	} else {
		a.mu.Lock()
		a.sessions[id] = s
		a.mu.Unlock()
	}
	c := a.cookie()
	c.Value = id
	c.MaxAge = int(ttl / time.Second)
	http.SetCookie(w, &c)
	return nil
}

func (a *app) clearCookie(w http.ResponseWriter) {
	c := a.cookie()
	c.MaxAge = -1
	http.SetCookie(w, &c)
}

func render(w http.ResponseWriter, status int, message string, s session) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	page.Execute(w, struct{ Message, Profile, Expiry string }{message, s.profile, s.expires.In(beijingTime).Format("2006-01-02 15:04")})
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "strict-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self' https:; frame-ancestors 'none'; base-uri 'none'")
	id := ""
	if c, err := r.Cookie(a.cookie().Name); err == nil {
		id = c.Value
	}
	path := r.URL.Path
	origin := a.callback.Scheme + "://" + a.callback.Host
	switch {
	case path == "/console" || strings.HasPrefix(path, "/console/"):
		a.console(w, r, id)
	case r.Method == "GET" && path == "/style.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		data, _ := assets.ReadFile("style.css")
		w.Write(data)
	case r.Method == "GET" && path == "/":
		host := url.URL{Host: r.Host}
		if loopback(a.callback.Hostname()) && loopback(host.Hostname()) && host.Port() == a.callback.Port() && !strings.EqualFold(host.Host, a.callback.Host) {
			http.Redirect(w, r, origin+"/", http.StatusSeeOther)
			return
		}
		s, err := readLogin(a.storeDir, id)
		if err != nil {
			render(w, 500, "读取本地会话失败，请检查会话目录。", session{})
			return
		}
		render(w, 200, "", s)
	case r.Method == "POST" && (path == "/login" || path == "/guest" || path == "/logout"):
		if r.Header.Get("Origin") != origin {
			render(w, 403, "请从 "+origin+" 打开本应用，并确认 REDIRECT_URI 指向本应用。", session{})
			return
		}
		a.mu.Lock()
		if err := removeLogin(a.storeDir, id); err != nil {
			a.mu.Unlock()
			render(w, 500, "无法清除本地会话，请检查会话目录。", session{})
			return
		}
		delete(a.sessions, id)
		a.mu.Unlock()
		if path == "/logout" {
			a.clearCookie(w)
			http.Redirect(w, r, "/", 303)
			return
		}
		if path == "/guest" {
			if err := a.save(w, session{guest: true}, loginLifetime); err != nil {
				render(w, 500, "创建访客会话失败。", session{})
				return
			}
			http.Redirect(w, r, "/console", http.StatusSeeOther)
			return
		}
		a.login(w, r)
	case r.Method == "GET" && path == a.callback.Path:
		a.finish(w, r, id)
	default:
		render(w, 404, "页面不存在。", session{})
	}
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	if a.clientID == "" || a.clientID == "[Your Client ID]" || a.secret == "" || a.secret == "[Your Client Secret]" {
		render(w, 503, "请先在服务端 .env 中填写 CLIENT_ID 和 CLIENT_SECRET 并重启应用。", session{})
		return
	}
	s := session{state: randomID(), verifier: randomID()}
	hash := sha256.Sum256([]byte(s.verifier))
	target := *a.authorize
	q := target.Query()
	q.Set("client_id", a.clientID)
	q.Set("redirect_uri", a.redirectURI)
	q.Set("scope", "openid")
	q.Set("response_type", "code")
	q.Set("response_mode", "query")
	q.Set("state", s.state)
	q.Set("code_challenge_method", "S256")
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(hash[:]))
	target.RawQuery = q.Encode()
	a.save(w, s, 10*time.Minute)
	log.Print("OAuth：已发起授权，等待 CodeBuddy 回调")
	http.Redirect(w, r, target.String(), 303)
}

func (a *app) finish(w http.ResponseWriter, r *http.Request, id string) {
	q := r.URL.Query()
	a.mu.Lock()
	s := a.sessions[id]
	valid := len(q["state"]) == 1 && s.state != "" && s.state == q.Get("state") && s.expires.After(time.Now())
	if valid {
		delete(a.sessions, id)
	}
	a.mu.Unlock()
	if !valid {
		log.Print("OAuth：收到回调，会话或 state 校验失败")
		render(w, 400, "登录请求已过期或无法验证，请重新登录。", session{})
		return
	}
	if q.Has("error") || len(q["code"]) != 1 || q.Get("code") == "" {
		message := "回调缺少有效的授权码，请重新登录。"
		if q.Has("error") {
			message = "CodeBuddy 授权失败，请检查应用配置。"
		}
		if q.Get("error") == "access_denied" {
			message = "你已取消授权，可再次登录。"
		}
		a.clearCookie(w)
		log.Print("OAuth：收到回调，但未获得有效授权码")
		render(w, 400, message, session{})
		return
	}
	log.Print("OAuth：收到回调，已通过 state 校验")
	user, err := a.exchange(r.Context(), q.Get("code"), s.verifier)
	if err != nil {
		log.Printf("OAuth：%v", err)
		a.clearCookie(w)
		render(w, 502, err.Error(), session{})
		return
	}
	if err := a.save(w, user, loginLifetime); err != nil {
		a.clearCookie(w)
		render(w, 500, "保存登录会话失败，请检查会话目录。", session{})
		return
	}
	log.Print("OAuth：已取得用户信息并建立本地会话")
	http.Redirect(w, r, "/console", http.StatusSeeOther)
}

func main() {
	c, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	a := newApp(c)
	go func() {
		for now := range time.Tick(time.Minute) {
			if err := cleanLogins(a.storeDir, now); err != nil {
				log.Print("清理过期会话失败：", err)
			}
			a.mu.Lock()
			for id, s := range a.sessions {
				if !s.expires.After(now) {
					delete(a.sessions, id)
				}
			}
			a.mu.Unlock()
		}
	}()
	addr := "127.0.0.1:" + c.port
	server := http.Server{Addr: addr, Handler: a, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("CodeBuddy 登录服务：http://%s", addr)
	log.Fatal(server.ListenAndServe())
}
