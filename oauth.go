package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// postJSON keeps upstream response bodies and credential-bearing errors out of the login page.
func (a *app) postJSON(ctx context.Context, stage, endpoint, contentType, token string, body io.Reader, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return fmt.Errorf("%s请求无效，请检查端点配置。", stage)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", contentType)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s时无法连接 CodeBuddy，请核对端点后重新登录。", stage)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("%s失败（HTTP %d），请核对应用配置后重新登录。", stage, res.StatusCode)
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, dst) != nil {
		return fmt.Errorf("%s时收到无效响应，请检查端点配置。", stage)
	}
	return nil
}

func (a *app) exchange(ctx context.Context, code, verifier string) (session, time.Duration, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {a.clientID}, "client_secret": {a.secret}, "redirect_uri": {a.redirectURI}, "code": {code}, "code_verifier": {verifier}}
	var grant struct {
		Token   string      `json:"access_token"`
		Type    string      `json:"token_type"`
		Expires json.Number `json:"expires_in"`
		Error   string      `json:"error"`
	}
	if err := a.postJSON(ctx, "换取令牌", a.token, "application/x-www-form-urlencoded", "", strings.NewReader(form.Encode()), &grant); err != nil {
		return session{}, 0, err
	}
	if grant.Error != "" || grant.Token == "" || !strings.EqualFold(grant.Type, "Bearer") {
		return session{}, 0, errors.New("CodeBuddy 未返回有效的 Bearer 令牌。")
	}
	seconds := 3600.0
	if grant.Expires != "" {
		n, err := grant.Expires.Float64()
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 1 {
			return session{}, 0, errors.New("令牌有效期异常，请重新登录。")
		}
		seconds = min(seconds, n)
	}
	var profile map[string]json.RawMessage
	if err := a.postJSON(ctx, "获取用户信息", a.userinfo, "application/json", grant.Token, nil, &profile); err != nil {
		return session{}, 0, err
	}
	if profile == nil || profile["error"] != nil {
		return session{}, 0, errors.New("获取用户信息时收到无效响应，请检查端点配置。")
	}
	var pretty strings.Builder
	enc := json.NewEncoder(&pretty)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(profile); err != nil {
		return session{}, 0, errors.New("无法读取用户信息。")
	}
	return session{token: grant.Token, profile: strings.TrimSpace(pretty.String())}, time.Duration(seconds) * time.Second, nil
}
