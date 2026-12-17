package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

//go:embed console/*
var consoleFiles embed.FS

type apiParam struct {
	Name, In string
	Required bool
	Schema   struct{ Type string }
}
type apiOperation struct {
	Action                 string
	PathBody               map[string]string
	ID, Method, Path, Mime string
	Required               bool
	Params                 []apiParam
	Schema                 struct {
		Required   []string
		Properties map[string]struct{ Format string }
	}
}

var catalogEntries = func() []map[string]json.RawMessage {
	var entries []map[string]json.RawMessage
	for _, file := range []string{"console/catalog.json", "console/cloud.json"} {
		b, err := consoleFiles.ReadFile(file)
		if err != nil {
			panic(err)
		}
		var batch []map[string]json.RawMessage
		if err := json.Unmarshal(b, &batch); err != nil {
			panic(err)
		}
		entries = append(entries, batch...)
	}
	return entries
}()
var operations = func() map[string]apiOperation {
	raw, err := json.Marshal(catalogEntries)
	if err != nil {
		panic(err)
	}
	var ops []apiOperation
	if err := json.Unmarshal(raw, &ops); err != nil {
		panic(err)
	}
	out := map[string]apiOperation{}
	for _, op := range ops {
		out[op.ID] = op
	}
	return out
}()

// Render only the embedded API documentation. Goldmark's default HTML renderer
// suppresses raw HTML and unsafe link destinations.
var browserCatalog = func() []byte {
	entries := catalogEntries
	var err error
	md := goldmark.New(goldmark.WithExtensions(extension.Table, extension.Linkify))
	for _, entry := range entries {
		var source string
		if err = json.Unmarshal(entry["description"], &source); err != nil {
			panic(err)
		}
		var html bytes.Buffer
		if err = md.Convert([]byte(source), &html); err != nil {
			panic(err)
		}
		entry["descriptionHTML"], err = json.Marshal(html.String())
		if err != nil {
			panic(err)
		}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		panic(err)
	}
	return data
}()

func quoteShell(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

type prepared struct {
	headers                      http.Header
	target, contentType, command string
	body                         io.Reader
}

func prepareAPI(form *multipart.Form, op apiOperation, base, key string) (prepared, error) {
	var result prepared
	path := op.Path
	query := url.Values{}
	for _, p := range op.Params {
		values := form.Value["p."+p.Name]
		if p.Required && (len(values) == 0 || values[0] == "") {
			return result, fmt.Errorf("请填写 %s", p.Name)
		}
		for _, v := range values {
			if v == "" {
				continue
			}
			if p.Schema.Type == "integer" {
				if _, err := strconv.ParseInt(v, 10, 64); err != nil {
					return result, fmt.Errorf("%s 需要整数", p.Name)
				}
			}
			if p.In == "path" {
				if v == "." || v == ".." || strings.ContainsAny(v, "/\\%") {
					return result, fmt.Errorf("%s 路径参数无效", p.Name)
				}
				path = strings.ReplaceAll(path, "{"+p.Name+"}", url.PathEscape(v))
			} else {
				query.Add(p.Name, v)
			}
		}
	}
	result.target = base + path
	if len(query) > 0 {
		result.target += "?" + query.Encode()
	}
	args := []string{"curl --globoff --request " + op.Method, quoteShell(result.target), "--header " + quoteShell("Authorization: Bearer "+key)}
	switch op.Mime {
	case "application/json":
		body := first(form.Value["body"])
		if body != "" || op.Required {
			var obj map[string]json.RawMessage
			if json.Unmarshal([]byte(body), &obj) != nil || obj == nil {
				return result, errors.New("请求体必须是有效的 JSON 对象")
			}
			for _, name := range op.Schema.Required {
				if obj[name] == nil {
					return result, fmt.Errorf("请求体缺少 %s", name)
				}
			}
			if len(op.PathBody) > 0 {
				for param, field := range op.PathBody {
					value := first(form.Value["p."+param])
					encoded, _ := json.Marshal(value)
					if supplied, ok := obj[field]; ok && !bytes.Equal(supplied, encoded) {
						return result, fmt.Errorf("%s 必须与路径参数 %s 一致", field, param)
					}
					obj[field] = encoded
				}
				encoded, err := json.Marshal(obj)
				if err != nil {
					return result, err
				}
				body = string(encoded)
			}
			result.body = strings.NewReader(body)
			result.contentType = op.Mime
			// --data-raw treats a leading @ literally.
			args = append(args, "--header 'Content-Type: application/json'", "--data-raw "+quoteShell(body))
		}
	case "multipart/form-data":
		var payload bytes.Buffer
		mw := multipart.NewWriter(&payload)
		names := make([]string, 0, len(op.Schema.Properties))
		for k := range op.Schema.Properties {
			names = append(names, k)
		}
		slices.Sort(names)
		for _, name := range names {
			field := "f." + name
			if op.Schema.Properties[name].Format == "binary" {
				if len(form.File[field]) == 0 {
					continue
				}
				file := form.File[field][0]
				if strings.ContainsAny(file.Filename, "\r\n") {
					return result, errors.New("文件名无效")
				}
				src, err := file.Open()
				if err != nil {
					return result, err
				}
				dst, err := mw.CreateFormFile(name, file.Filename)
				if err == nil {
					_, err = io.Copy(dst, src)
				}
				src.Close()
				if err != nil {
					return result, err
				}
				escaped := strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(file.Filename)
				args = append(args, "--form "+quoteShell(name+"=@\""+escaped+"\""))
			} else if v := first(form.Value[field]); v != "" {
				if err := mw.WriteField(name, v); err != nil {
					return result, err
				}
				args = append(args, "--form-string "+quoteShell(name+"="+v))
			} else if slices.Contains(op.Schema.Required, name) {
				return result, fmt.Errorf("请填写 %s", name)
			}
		}
		if err := mw.Close(); err != nil {
			return result, err
		}
		result.body = &payload
		result.contentType = mw.FormDataContentType()
	}
	result.command = strings.Join(args, " \\\n  ")
	return result, nil
}
func first(values []string) string {
	if len(values) > 0 {
		return values[0]
	}
	return ""
}

// Caller holds a.mu. Copy guest slices so requests can use them after unlocking.
func (a *app) consoleSession(id string) (session, error) {
	if s := a.sessions[id]; s.guest {
		if !s.expires.After(time.Now()) {
			return session{}, nil
		}
		s.credentials.Items = slices.Clone(s.credentials.Items)
		s.credentials.Cloud.Items = slices.Clone(s.credentials.Cloud.Items)
		return s, nil
	}
	return consoleLogin(a.storeDir, id)
}

func (a *app) console(w http.ResponseWriter, r *http.Request, id string) {
	a.mu.Lock()
	s, err := a.consoleSession(id)
	a.mu.Unlock()
	if err != nil {
		http.Error(w, "读取本地会话失败", 500)
		return
	}
	if !s.guest && s.profile == "" {
		if r.Method == http.MethodGet && r.URL.Path == "/console" {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		http.Error(w, "请先登录 CodeBuddy。", 401)
		return
	}
	if r.URL.Path == "/console/settings" {
		if r.Method == "POST" {
			if r.Header.Get("Origin") != a.callback.Scheme+"://"+a.callback.Host {
				http.Error(w, "来源无效", 403)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "配置无效", 400)
				return
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			s, err = a.consoleSession(id)
			if err != nil || (!s.guest && s.profile == "") {
				http.Error(w, "请先登录", 401)
				return
			}
			if r.PostForm.Get("provider") == "cloud" {
				if err := s.credentials.Cloud.change(r.PostForm); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
			} else {
				target := r.PostForm.Get("credentialId")
				if target != "" && target != "new" && !s.useCredential(target) {
					http.Error(w, "凭证不存在，请刷新页面", 409)
					return
				}
				if r.PostForm.Get("action") == "select" {
					if !s.useCredential(target) {
						http.Error(w, "请选择已保存的凭证", 400)
						return
					}
				} else {
					enterprise := strings.TrimSpace(r.PostForm.Get("enterpriseId"))
					key := strings.TrimSpace(r.PostForm.Get("key"))
					if enterprise == "" || enterprise == "." || enterprise == ".." || strings.ContainsAny(enterprise, "/\\%\r\n\x00") || strings.ContainsAny(key, "\r\n\x00") {
						http.Error(w, "请检查企业 ID 和 Key", 400)
						return
					}

					if target == "new" || len(s.credentials.Items) == 0 {
						if key == "" {
							http.Error(w, "请填写新凭证的 API Key", 400)
							return
						}
						target = randomID()
						s.credentials.Items = append(s.credentials.Items, credential{ID: target})
					} else {
						target = s.credentials.Active
					}
					for i := range s.credentials.Items {
						c := &s.credentials.Items[i]
						if c.ID != target {
							continue
						}
						c.EnterpriseID = enterprise
						if label := strings.TrimSpace(r.PostForm.Get("label")); label != "" {
							c.Label = label
						}
						if c.Label == "" {
							c.Label = enterprise
						}
						if key != "" {
							c.Key = key
						}
					}
					s.useCredential(target)
				}
			}
			if s.guest {
				a.sessions[id] = s
			} else if err = saveSettings(a.storeDir, id, s); err != nil {
				http.Error(w, "保存配置失败", 500)
				return
			}
		} else if r.Method != "GET" {
			http.Error(w, "请求方法无效", 405)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		items := make([]map[string]string, 0, len(s.credentials.Items))
		for _, c := range s.credentials.Items {
			items = append(items, map[string]string{"id": c.ID, "label": c.Label, "enterpriseId": c.EnterpriseID})
		}
		json.NewEncoder(w).Encode(map[string]any{"guest": s.guest, "cloud": s.credentials.Cloud.public(), "credentials": items, "active": s.credentials.Active, "enterpriseId": s.enterpriseID, "hasKey": s.enterpriseKey != ""})
		return
	}
	if r.Method == "GET" {
		if r.URL.Path == "/console/catalog.json" {
			w.Header().Set("Content-Type", "application/json")
			w.Write(browserCatalog)
			return
		}
		files := map[string][2]string{"/console": {"index.html", "text/html; charset=utf-8"}, "/console/related.js": {"related.js", "application/javascript"}, "/console/app.js": {"app.js", "application/javascript"}, "/console/style.css": {"style.css", "text/css"}}
		asset, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := consoleFiles.ReadFile("console/" + asset[0])
		if err != nil {
			http.Error(w, "页面资源不可用", 500)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		w.Header().Set("Content-Type", asset[1])
		w.Write(data)
		return
	}
	if r.Method != "POST" || (r.URL.Path != "/console/send" && r.URL.Path != "/console/curl") {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Origin") != a.callback.Scheme+"://"+a.callback.Host {
		http.Error(w, "来源无效", 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		http.Error(w, "表单无效或超过 64 MiB", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	op, ok := operations[r.PostFormValue("operation")]
	if !ok {
		http.Error(w, "未知接口", 400)
		return
	}
	var p prepared
	if op.Action != "" {
		c, ok := s.credentials.Cloud.lookup(r.PostFormValue("credentialId"))
		if !ok {
			http.Error(w, "请选择腾讯云 API 凭证", 400)
			return
		}
		p, err = prepareCloud(op, r.PostFormValue("body"), c, time.Now())
	} else {
		if target := r.PostFormValue("credentialId"); target != "" && !s.useCredential(target) {
			http.Error(w, "凭证不存在，请刷新页面", 409)
			return
		}
		key := strings.TrimSpace(r.PostFormValue("key"))
		if key == "" {
			key = s.enterpriseKey
		}
		if r.PostFormValue("p.enterpriseId") == "" && s.enterpriseID != "" {
			r.MultipartForm.Value["p.enterpriseId"] = []string{s.enterpriseID}
		}
		if key == "" || strings.ContainsAny(key, "\r\n\x00") {
			http.Error(w, "请填写企业应用 API Key", 400)
			return
		}
		base := a.apiBase
		if strings.HasPrefix(op.Path, "/v2/enterprises/") {
			base = a.managedOrigin
		}
		p, err = prepareAPI(r.MultipartForm, op, base, key)

		p.headers = make(http.Header)
		p.headers.Set("Authorization", "Bearer "+key)
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/console/curl" {
		json.NewEncoder(w).Encode(map[string]string{"curl": p.command})
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), op.Method, p.target, p.body)
	if err != nil {
		http.Error(w, "请求地址无效", 400)
		return
	}
	req.Header = p.headers
	if p.contentType != "" {
		req.Header.Set("Content-Type", p.contentType)
	}
	start := time.Now()
	res, err := a.client.Do(req)
	if err != nil {
		http.Error(w, "无法连接企业 API 或请求超时", 502)
		return
	}
	defer res.Body.Close()
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		http.Error(w, "读取响应失败", 502)
		return
	}
	truncated := len(data) > limit
	body := data[:min(len(data), limit)]
	if !truncated {
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, body, "", "  "); err == nil {
			body = formatted.Bytes()
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"status": res.StatusCode, "ms": time.Since(start).Milliseconds(), "body": string(body), "truncated": truncated})
}
