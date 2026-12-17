package main

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type config struct {
	port, clientID, secret, redirectURI     string
	callback, authorize                     *url.URL
	token, userinfo, apiBase, managedOrigin string
}

func readEnv(path string) (map[string]string, error) {
	values := make(map[string]string)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		s := strings.TrimSpace(scanner.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(s, "export "), "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" {
			return nil, fmt.Errorf(".env 第 %d 行缺少变量名或等号", line)
		}
		if len(value) > 0 && strings.ContainsRune("\042'\x60", rune(value[0])) {
			end := strings.IndexByte(value[1:], value[0])
			if end < 0 {
				return nil, fmt.Errorf(".env 第 %d 行引号未闭合", line)
			}
			value = value[1 : 1+end]
		} else {
			value, _, _ = strings.Cut(value, "#")
			value = strings.TrimSpace(value)
		}
		values[key] = value
	}
	return values, scanner.Err()
}

func loopback(host string) bool {
	return host == "127.0.0.1" || strings.EqualFold(host, "localhost") || host == "::1"
}

func parseConfig(values map[string]string) (config, error) {
	get := func(key, fallback string) string {
		if value := values[key]; value != "" {
			return value
		}
		return fallback
	}
	port := get("PORT", "3000")
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return config{}, errors.New("PORT 必须是有效的端口号")
	}
	c := config{port: port, clientID: values["CLIENT_ID"], secret: values["CLIENT_SECRET"],
		redirectURI: get("REDIRECT_URI", "http://127.0.0.1:"+port+"/oauth/callback"),
		token:       get("TOKEN_ENDPOINT", "https://www.codebuddy.cn/oauth2/token"), userinfo: get("USERINFO_ENDPOINT", "https://www.codebuddy.cn/oauth2/userinfo")}
	c.apiBase = strings.TrimRight(get("CODEBUDDY_API_BASE_URL", "https://api.copilot.tencent.com/api/v1"), "/")
	base, err := url.Parse(c.apiBase)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return config{}, errors.New("CODEBUDDY_API_BASE_URL 需要使用 HTTPS 服务地址")
	}
	c.managedOrigin = strings.TrimRight(get("WORKBUDDY_MANAGED_ORIGIN", "https://www.workbuddy.cn"), "/")
	managed, err := url.Parse(c.managedOrigin)
	if err != nil || managed.Scheme != "https" || managed.Hostname() == "" || managed.User != nil || managed.Path != "" || managed.RawQuery != "" || managed.Fragment != "" {
		return config{}, errors.New("WORKBUDDY_MANAGED_ORIGIN 需要使用企业 HTTPS 域名")
	}
	cb, err := url.Parse(c.redirectURI)
	if err != nil || cb.Hostname() == "" || cb.User != nil || cb.RawQuery != "" || cb.ForceQuery || cb.Fragment != "" ||
		!(cb.Scheme == "https" || cb.Scheme == "http" && loopback(cb.Hostname())) {
		return config{}, errors.New("REDIRECT_URI 应指向本应用的 HTTPS 或本机 HTTP 回调地址")
	}
	switch cb.Path {
	case "", "/", "/login", "/guest", "/logout", "/style.css":
		return config{}, errors.New("REDIRECT_URI 需要独立的回调路径")
	}
	if cb.Path == "/console" || strings.HasPrefix(cb.Path, "/console/") {
		return config{}, errors.New("REDIRECT_URI 与 API 测试台路径冲突，请使用独立的回调路径")
	}
	c.callback = cb
	auth := get("AUTHORIZATION_ENDPOINT", "https://www.codebuddy.cn/oauth2")
	for key, raw := range map[string]string{"AUTHORIZATION_ENDPOINT": auth, "TOKEN_ENDPOINT": c.token, "USERINFO_ENDPOINT": c.userinfo} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return config{}, fmt.Errorf("%s 需要使用 HTTPS 地址", key)
		}
		if key == "AUTHORIZATION_ENDPOINT" {
			c.authorize = u
		}
	}
	return c, nil
}

func loadConfig() (config, error) {
	values, err := readEnv(".env")
	if err != nil {
		return config{}, err
	}
	for _, pair := range os.Environ() {
		key, value, _ := strings.Cut(pair, "=")
		values[key] = value
	}
	return parseConfig(values)
}
