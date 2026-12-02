package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const cloudHost = "workbuddyenterprise.tencentcloudapi.com"
const cloudVersion = "2026-07-09"

type cloudCredential struct{ ID, Label, SecretID, SecretKey, Token string }
type cloudSettings struct {
	Active string
	Items  []cloudCredential
}

func (cs cloudSettings) lookup(id string) (cloudCredential, bool) {
	for _, item := range cs.Items {
		if item.ID == id {
			return item, true
		}
	}
	return cloudCredential{}, false
}
func (cs *cloudSettings) change(form url.Values) error {
	id := form.Get("credentialId")
	if id != "new" {
		if _, ok := cs.lookup(id); !ok {
			return errors.New("请选择已保存的云凭证")
		}
		cs.Active = id
		return nil
	}
	c := cloudCredential{ID: randomID(), Label: strings.TrimSpace(form.Get("label")), SecretID: strings.TrimSpace(form.Get("secretId")), SecretKey: strings.TrimSpace(form.Get("secretKey")), Token: strings.TrimSpace(form.Get("token"))}
	if c.Label == "" || c.SecretID == "" || c.SecretKey == "" || strings.ContainsAny(c.SecretID+c.SecretKey+c.Token, "\r\n\x00") {
		return errors.New("请填写凭证名称、SecretId 和 SecretKey")
	}
	cs.Items = append(cs.Items, c)
	cs.Active = c.ID
	return nil
}
func (cs cloudSettings) public() any {
	items := make([]map[string]string, 0, len(cs.Items))
	for _, c := range cs.Items {
		items = append(items, map[string]string{"id": c.ID, "label": c.Label})
	}
	return map[string]any{"active": cs.Active, "credentials": items}
}

func shaHex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
func mac256(key []byte, value string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(value))
	return m.Sum(nil)
}

func prepareCloud(op apiOperation, body string, c cloudCredential, now time.Time) (prepared, error) {
	if body == "" {
		body = "{}"
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &obj) != nil || obj == nil {
		return prepared{}, errors.New("请求体需要是 JSON 对象")
	}
	for _, k := range op.Schema.Required {
		if _, ok := obj[k]; !ok {
			return prepared{}, fmt.Errorf("请求体缺少 %s", k)
		}
	}
	const signed = "content-type;host;x-tc-action"
	const service = "workbuddyenterprise"
	date := now.UTC().Format("2006-01-02")
	stamp := strconv.FormatInt(now.Unix(), 10)
	scope := date + "/" + service + "/tc3_request"
	canonical := "POST\n/\n\ncontent-type:application/json\nhost:" + cloudHost + "\nx-tc-action:" + strings.ToLower(op.Action) + "\n\n" + signed + "\n" + shaHex(body)
	signingKey := mac256(mac256(mac256([]byte("TC3"+c.SecretKey), date), service), "tc3_request")
	signature := hex.EncodeToString(mac256(signingKey, "TC3-HMAC-SHA256\n"+stamp+"\n"+scope+"\n"+shaHex(canonical)))
	headers := make(http.Header)
	headers.Set("Authorization", "TC3-HMAC-SHA256 Credential="+c.SecretID+"/"+scope+", SignedHeaders="+signed+", Signature="+signature)
	headers.Set("Content-Type", "application/json")
	headers.Set("X-TC-Action", op.Action)
	headers.Set("X-TC-Version", cloudVersion)
	headers.Set("X-TC-Timestamp", stamp)
	if c.Token != "" {
		headers.Set("X-TC-Token", c.Token)
	}
	target := "https://" + cloudHost + "/"
	args := []string{"curl --request POST", quoteShell(target)}
	var names []string
	for k := range headers {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		args = append(args, "--header "+quoteShell(k+": "+headers.Get(k)))
	}
	args = append(args, "--data-raw "+quoteShell(body))
	return prepared{target: target, body: strings.NewReader(body), headers: headers, command: strings.Join(args, " \\\n  ")}, nil
}
