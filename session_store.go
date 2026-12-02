package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type savedLogin struct {
	Credentials   *credentialSet `json:",omitempty"`
	EnterpriseID  string         `json:",omitempty"`
	EnterpriseKey string         `json:",omitempty"`
	Profile       string
	Expires       time.Time
}

func sessionPath(dir, id string) string {
	key := sha256.Sum256([]byte(id))
	return filepath.Join(dir, hex.EncodeToString(key[:])+".json")
}

func writeLogin(dir, id string, s session) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".login-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	var credentials *credentialSet
	if len(s.credentials.Items) > 0 || len(s.credentials.Cloud.Items) > 0 {
		credentials = &s.credentials
	}
	err = json.NewEncoder(f).Encode(savedLogin{Credentials: credentials, Profile: s.profile, Expires: s.expires, EnterpriseID: s.enterpriseID, EnterpriseKey: s.enterpriseKey})
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// Use the absolute expiry as mtime so cleanup does not need to read profiles.
	if err := os.Chtimes(f.Name(), s.expires, s.expires); err != nil {
		return err
	}
	return os.Rename(f.Name(), sessionPath(dir, id))
}

func readLogin(dir, id string) (session, error) {
	if id == "" {
		return session{}, nil
	}
	b, err := os.ReadFile(sessionPath(dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return session{}, nil
	}
	if err != nil {
		return session{}, err
	}
	var saved savedLogin
	if err = json.Unmarshal(b, &saved); err != nil {
		return session{}, err
	}
	if !saved.Expires.After(time.Now()) {
		return session{}, nil
	}
	var credentials credentialSet
	if saved.Credentials != nil {
		credentials = *saved.Credentials
	}
	return session{credentials: credentials, profile: saved.Profile, expires: saved.Expires, enterpriseID: saved.EnterpriseID, enterpriseKey: saved.EnterpriseKey}, nil
}

// Settings follow the authenticated OIDC subject within this OAuth client.
func settingsPath(dir, profile string) string {
	var identity struct{ Sub string }
	if json.Unmarshal([]byte(profile), &identity) != nil || identity.Sub == "" {
		return ""
	}
	return sessionPath(filepath.Join(dir, "settings"), identity.Sub)
}

type credential struct{ ID, Label, EnterpriseID, Key string }
type credentialSet struct {
	Cloud  cloudSettings
	Active string
	Items  []credential
}

func (s *session) useCredential(id string) bool {
	for _, c := range s.credentials.Items {
		if c.ID == id {
			s.credentials.Active = id
			s.enterpriseID, s.enterpriseKey = c.EnterpriseID, c.Key
			return true
		}
	}
	return false
}

func (s *session) importLegacyCredential() {
	if len(s.credentials.Items) == 0 && s.enterpriseKey != "" {
		s.credentials = credentialSet{Active: "default", Items: []credential{{"default", "默认凭证", s.enterpriseID, s.enterpriseKey}}}
	}
}

func saveSettings(dir, id string, s session) error {
	path := settingsPath(dir, s.profile)
	if path == "" {
		return writeLogin(dir, id, s)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(s.credentials); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Caller holds a.mu so a legacy session cannot overwrite a newer account setting.
func consoleLogin(dir, id string) (session, error) {
	s, err := readLogin(dir, id)
	if err != nil {
		return s, err
	}
	path := settingsPath(dir, s.profile)
	if path == "" {
		s.importLegacyCredential()
		return s, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if s.enterpriseKey != "" {
			s.importLegacyCredential()
			err := saveSettings(dir, id, s)
			return s, err
		}
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var settings struct {
		credentialSet
		EnterpriseID, EnterpriseKey string
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		return s, err
	}
	s.credentials = settings.credentialSet
	if len(s.credentials.Items) > 0 {
		if !s.useCredential(s.credentials.Active) {
			return s, errors.New("invalid active credential")
		}
	} else {
		s.enterpriseID, s.enterpriseKey = settings.EnterpriseID, settings.EnterpriseKey
		s.importLegacyCredential()
	}
	return s, nil
}

func removeLogin(dir, id string) error {
	if id == "" {
		return nil
	}
	err := os.Remove(sessionPath(dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func cleanLogins(dir string, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.ModTime().After(now) {
			err = os.Remove(filepath.Join(dir, entry.Name()))
			if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}
