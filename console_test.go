package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAllCatalogOperations(t *testing.T) {
	if len(operations) != 173 {
		t.Fatalf("got %d operations", len(operations))
	}
	for _, op := range operations {
		form := &multipart.Form{Value: map[string][]string{}}
		for _, p := range op.Params {
			if p.Required {
				form.Value["p."+p.Name] = []string{"123"}
			}
		}
		body := map[string]any{}
		for _, k := range op.Schema.Required {
			body[k] = "sample"
			form.Value["f."+k] = []string{"sample"}
		}
		js, _ := json.Marshal(body)
		form.Value["body"] = []string{string(js)}
		var prepared prepared
		var err error
		if op.Action != "" {
			prepared, err = prepareCloud(op, string(js), cloudCredential{SecretID: "id", SecretKey: "secret"}, time.Unix(0, 0))
		} else {
			prepared, err = prepareAPI(form, op, "https://example.test/api/v1", "pt_test")
		}
		if err != nil || strings.ContainsAny(prepared.target, "{}") || !strings.Contains(prepared.command, quoteShell(prepared.target)) {
			t.Fatalf("%s: invalid request %v", op.ID, err)
		}
	}
}

func TestConsoleRunAndCurl(t *testing.T) {
	t.Run("account", func(t *testing.T) { testConsoleRunAndCurl(t, false) })
	t.Run("guest", func(t *testing.T) { testConsoleRunAndCurl(t, true) })
}

func testConsoleRunAndCurl(t *testing.T, guest bool) {
	target := "https://api.copilot.tencent.com/api/v1/enterprises/123/users?keyword=O%27Brien"
	calls := 0
	a := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.String() != target || r.Header.Get("Authorization") != "Bearer pt_test" {
			t.Fatal("unexpected upstream request")
		}
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":"denied","data":{"id":9007199254740993123}}`)
	})
	login := httptest.NewRecorder()
	if guest {
		a.clientID, a.secret = "", ""
		if !strings.Contains(request(a, "GET", "/", "", nil).Body.String(), `action="/guest"`) ||
			request(a, "POST", "/guest", "https://elsewhere.test", nil).Code != 403 {
			t.Fatal("invalid guest entry")
		}
		login = request(a, "POST", "/guest", origin, nil)
		if login.Code != 303 || login.Header().Get("Location") != "/console" {
			t.Fatal("guest redirect failed")
		}
	} else if err := a.save(login, session{profile: "tester"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	cookie := login.Result().Cookies()[0]
	save := httptest.NewRequest("POST", origin+"/console/settings", strings.NewReader("enterpriseId=123&key=pt_test"))
	save.AddCookie(cookie)
	save.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	save.Header.Set("Origin", origin)
	result := httptest.NewRecorder()
	a.ServeHTTP(result, save)
	if result.Code != 200 || strings.Contains(result.Body.String(), "pt_test") {
		t.Fatal("settings save failed")
	}
	reload := request(a, "GET", "/console/settings", "", cookie)
	if reload.Code != 200 || !strings.Contains(reload.Body.String(), `"enterpriseId":"123"`) || strings.Contains(reload.Body.String(), "pt_test") {
		t.Fatal("settings reload failed")
	}
	run := func(action, source string, c *http.Cookie) *httptest.ResponseRecorder {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		for k, v := range map[string]string{"operation": "GET /enterprises/{enterpriseId}/users", "p.keyword": "O'Brien"} {
			m.WriteField(k, v)
		}
		m.Close()
		r := httptest.NewRequest("POST", origin+"/console/"+action, &b)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Origin", source)
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	if run("send", origin, nil).Code != 401 || run("send", "https://elsewhere.test", cookie).Code != 403 {
		t.Fatal("access check failed")
	}
	curl := run("curl", origin, cookie)
	var cmd map[string]string
	if err := json.Unmarshal(curl.Body.Bytes(), &cmd); err != nil || !strings.Contains(cmd["curl"], target) || calls != 0 {
		t.Fatal("incorrect preview")
	}
	res := run("send", origin, cookie)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"status":403`) || calls != 1 {
		t.Fatal("upstream status missing")
	}
	var resultBody struct{ Body string }
	if err := json.Unmarshal(res.Body.Bytes(), &resultBody); err != nil || !strings.Contains(resultBody.Body, "\n    \"id\": 9007199254740993123\n") {
		t.Fatal("response should display indented JSON with the original ID")
	}
	if guest {
		if !strings.Contains(reload.Body.String(), `"guest":true`) || request(a, "GET", "/console", "", cookie).Code != 200 {
			t.Fatal("guest console unavailable")
		}
		other := request(a, "POST", "/guest", origin, nil).Result().Cookies()[0]
		if !strings.Contains(request(a, "GET", "/console/settings", "", other).Body.String(), `"hasKey":false`) {
			t.Fatal("guest credentials shared")
		}
		exit := request(a, "POST", "/logout", origin, cookie)
		if exit.Code != 303 || exit.Header().Get("Location") != "/" || run("send", origin, cookie).Code != 401 {
			t.Fatal("guest session not revoked")
		}
	}
}

func TestConsoleUpload(t *testing.T) {
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("f.name", "demo")
	mw.WriteField("f.displayName", "O'Brien")
	fw, _ := mw.CreateFormFile("f.package", "test file.zip")
	io.WriteString(fw, "zip bytes")
	mw.Close()
	form, err := multipart.NewReader(&b, mw.Boundary()).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer form.RemoveAll()
	form.Value["p.enterpriseId"] = []string{"123"}
	p, err := prepareAPI(form, operations["POST /enterprises/{enterpriseId}/openapi/skills"], "https://example.test", "pt_fake")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", p.target, p.body)
	r.Header.Set("Content-Type", p.contentType)
	f, h, err := r.FormFile("package")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, _ := io.ReadAll(f)
	if string(data) != "zip bytes" || h.Filename != "test file.zip" || r.FormValue("displayName") != "O'Brien" || !strings.Contains(p.command, quoteShell("displayName=O'Brien")) {
		t.Fatal("upload differs from inputs")
	}
}

func TestManagedSessionRequest(t *testing.T) {
	calls := 0
	a := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.String() != "https://www.workbuddy.cn/v2/enterprises/tenant/managedagent/agents/agent-1/sessions" || r.Header.Get("Authorization") != "Bearer pt_test" {
			t.Fatal("wrong managed service request")
		}
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["AgentId"] != "agent-1" || body["VersionId"] != "v1" {
			t.Fatal("wrong session request body")
		}
		fmt.Fprint(w, `{"code":0,"data":{"sessionId":"demo"}}`)
	})
	login := httptest.NewRecorder()
	if err := a.save(login, session{profile: "tester", enterpriseID: "tenant", enterpriseKey: "pt_test"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"curl", "send"} {
		var buf bytes.Buffer
		m := multipart.NewWriter(&buf)
		m.WriteField("operation", "POST /v2/enterprises/{enterpriseId}/managedagent/agents/{agentId}/sessions")
		m.WriteField("p.agentId", "agent-1")
		m.WriteField("body", `{"VersionId":"v1"}`)
		m.Close()
		r := httptest.NewRequest("POST", origin+"/console/"+action, &buf)
		r.AddCookie(login.Result().Cookies()[0])
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", m.FormDataContentType())
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s failed: %s", action, w.Body.String())
		}
		if action == "curl" && (calls != 0 || !strings.Contains(w.Body.String(), "https://www.workbuddy.cn/v2/enterprises/tenant/") || !strings.Contains(w.Body.String(), "AgentId")) {
			t.Fatal("incorrect managed preview")
		}
	}
	if calls != 1 {
		t.Fatalf("got %d managed calls", calls)
	}
}

func TestSettingsSurviveNewLoginForSameSubjectOnly(t *testing.T) {
	dir := t.TempDir()
	user := session{profile: `{"sub":"one"}`, expires: time.Now().Add(time.Hour), enterpriseID: "tenant", enterpriseKey: "pt_test"}
	if err := writeLogin(dir, "legacy", user); err != nil {
		t.Fatal(err)
	}
	if _, err := consoleLogin(dir, "legacy"); err != nil {
		t.Fatal(err)
	}
	if err := removeLogin(dir, "legacy"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ profile, key string }{
		{`{"sub":"one"}`, "pt_test"}, {`{"sub":"two"}`, ""},
	} {
		if err := writeLogin(dir, "new", session{profile: tc.profile, expires: user.expires}); err != nil {
			t.Fatal(err)
		}
		s, err := consoleLogin(dir, "new")
		if err != nil || s.enterpriseKey != tc.key {
			t.Fatal("incorrect settings after login", err)
		}
	}
}

func TestCredentialSwitch(t *testing.T) {
	a := testApp(t, nil)
	login := httptest.NewRecorder()
	if err := a.save(login, session{profile: `{"sub":"multi"}`}, time.Hour); err != nil {
		t.Fatal(err)
	}
	cookie := login.Result().Cookies()[0]
	post := func(body string) string {
		r := httptest.NewRequest("POST", origin+"/console/settings", strings.NewReader(body))
		r.AddCookie(cookie)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		var data struct{ Active string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || strings.Contains(w.Body.String(), "secret") {
			t.Fatal("invalid credential response")
		}
		return data.Active
	}
	first := post("credentialId=new&enterpriseId=A&label=app&key=pt_secret")
	second := post("credentialId=new&enterpriseId=B&label=person&key=ck_secret")
	if first == second || post("action=select&credentialId="+first) != first {
		t.Fatal("selection failed")
	}
	s, err := consoleLogin(a.storeDir, cookie.Value)
	if err != nil || s.enterpriseID != "A" || s.enterpriseKey != "pt_secret" || !s.useCredential(second) || s.enterpriseKey != "ck_secret" || s.enterpriseID != "B" {
		t.Fatal("credential pair lost")
	}
}

func TestCloudSignature(t *testing.T) {
	c := cloudCredential{SecretID: "id", SecretKey: "secret", Token: "tmp-token"}
	p, err := prepareCloud(operations["TC3 DescribeAgentList"], "{}", c, time.Unix(0, 0))
	if err != nil || !strings.HasSuffix(p.headers.Get("Authorization"), "Signature=97be81943f75e9b36b98bccd9c7580e492c32c53b280ec7a43e1cae9d4162311") || p.headers.Get("X-TC-Token") != c.Token || strings.Contains(p.command, c.SecretKey) {
		t.Fatal("incorrect cloud signature or credentials")
	}
}

func TestCloudSendUsesSelectedCredential(t *testing.T) {
	calls := 0
	a := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if r.URL.Host != cloudHost || r.Method != "POST" || string(body) != "{}" || r.Header.Get("X-TC-Action") != "DescribeAgentList" || r.Header.Get("X-TC-Version") != cloudVersion || !strings.Contains(r.Header.Get("Authorization"), "Credential=cloud-id/") {
			t.Fatal("invalid cloud request")
		}
		fmt.Fprint(w, `{"Response":{"AgentSet":[],"TotalCount":0}}`)
	})
	login := httptest.NewRecorder()
	if err := a.save(login, session{profile: `{"sub":"cloud-user"}`}, time.Hour); err != nil {
		t.Fatal(err)
	}
	cookie := login.Result().Cookies()[0]
	r := httptest.NewRequest("POST", origin+"/console/settings", strings.NewReader("provider=cloud&credentialId=new&label=test&secretId=cloud-id&secretKey=private-value"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", origin)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	var data struct{ Cloud struct{ Active string } }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Cloud.Active == "" || strings.Contains(w.Body.String(), "private-value") {
		t.Fatal("failed to save cloud credentials")
	}
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.WriteField("operation", "TC3 DescribeAgentList")
	m.WriteField("credentialId", data.Cloud.Active)
	m.WriteField("body", "{}")
	m.Close()
	r = httptest.NewRequest("POST", origin+"/console/send", &b)
	r.AddCookie(cookie)
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", m.FormDataContentType())
	w = httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), "AgentSet") {
		t.Fatal("cloud send failed")
	}
}
