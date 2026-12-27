// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"redeck/internal/steam/vdf"
)

// ConfigFileName is the user configuration file inside the config dir.
const ConfigFileName = "config.json"

// UserConfig is ~/.config/redeck/config.json:
//
//	{"steam_web_api_key": "<32 hex chars>", "steam_id64": "<17 digits>"}
//
// Both fields are secrets: String, GoString and MarshalJSON redact them so
// that they never end up in logs or API responses.
type UserConfig struct {
	SteamWebAPIKey string
	SteamID64      string
}

// rawUserConfig is UserConfig as written in the file.
type rawUserConfig struct {
	SteamWebAPIKey string `json:"steam_web_api_key"`
	SteamID64      string `json:"steam_id64"`
}

// WebAPIEnabled reports whether both Web API settings are present and
// well-formed.
func (c UserConfig) WebAPIEnabled() bool {
	return validAPIKey(c.SteamWebAPIKey) && validSteamID64(c.SteamID64)
}

// redact tells whether a secret is set, and nothing else.
func redact(s string) string {
	if s == "" {
		return "<unset>"
	}
	return "<set>"
}

func (c UserConfig) String() string {
	return fmt.Sprintf("{steam_web_api_key:%s steam_id64:%s}", redact(c.SteamWebAPIKey),
		redact(c.SteamID64))
}

func (c UserConfig) GoString() string { return "game.UserConfig" + c.String() }

// MarshalJSON redacts the secrets.
func (c UserConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(rawUserConfig{redact(c.SteamWebAPIKey), redact(c.SteamID64)})
}

func validAPIKey(s string) bool {
	if len(s) < 16 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func validSteamID64(s string) bool {
	if len(s) != 17 {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// DefaultConfigDir returns $XDG_CONFIG_HOME/redeck, else
// ~/.config/redeck, for the user running redeck.
func DefaultConfigDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "redeck")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "redeck")
}

// ConfigPath returns the config file path for dir ("" = DefaultConfigDir).
func ConfigPath(dir string) string {
	if dir == "" {
		dir = DefaultConfigDir()
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, ConfigFileName)
}

// maxConfigSize bounds the configuration file read.
const maxConfigSize = 64 << 10

// LoadUserConfig reads the config file of dir ("" = DefaultConfigDir). A
// missing file is not an error. Error messages never contain the values.
func LoadUserConfig(dir string) (UserConfig, error) {
	path := ConfigPath(dir)
	if path == "" {
		return UserConfig{}, nil
	}
	f, err := vdf.OpenRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return UserConfig{}, nil
	}
	if err != nil {
		return UserConfig{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigSize))
	f.Close()
	if err != nil {
		return UserConfig{}, err
	}
	var raw rawUserConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return UserConfig{}, fmt.Errorf("%s: invalid JSON", path)
	}
	return UserConfig{
		SteamWebAPIKey: strings.TrimSpace(raw.SteamWebAPIKey),
		SteamID64:      strings.TrimSpace(raw.SteamID64),
	}, nil
}

// HTTPDoer is the subset of *http.Client used for the Steam Web API.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// DefaultWebAPIBaseURL is the Steam Web API endpoint.
const DefaultWebAPIBaseURL = "https://api.steampowered.com"

// webAPI is a client of the Steam Web API.
type webAPI struct {
	cfg    UserConfig
	client HTTPDoer
	base   string
}

func newWebAPI(cfg UserConfig, client HTTPDoer, base string, timeout time.Duration) *webAPI {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	if base == "" {
		base = DefaultWebAPIBaseURL
	}
	return &webAPI{cfg: cfg, client: client, base: strings.TrimRight(base, "/")}
}

// errWebAPI is returned for every Web API failure. Transport errors are not
// wrapped because they embed the request URL, which holds the key.
var errWebAPI = errors.New("steam web api request failed")

// CurrentGame asks ISteamUser/GetPlayerSummaries what the configured
// account is playing. Only the AppID and the title are used.
func (w *webAPI) CurrentGame(ctx context.Context) (uint64, string, error) {
	if !w.cfg.WebAPIEnabled() {
		return 0, "", errors.New("steam web api not configured")
	}
	q := url.Values{}
	q.Set("key", w.cfg.SteamWebAPIKey)
	q.Set("steamids", w.cfg.SteamID64)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		w.base+"/ISteamUser/GetPlayerSummaries/v2/?"+q.Encode(), nil)
	if err != nil {
		return 0, "", errWebAPI
	}
	req.Header.Set("Accept", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return 0, "", errWebAPI
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("%w: HTTP %d", errWebAPI, resp.StatusCode)
	}
	var body struct {
		Response struct {
			Players []struct {
				GameID        string `json:"gameid"`
				GameExtraInfo string `json:"gameextrainfo"`
			} `json:"players"`
		} `json:"response"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return 0, "", fmt.Errorf("%w: invalid response", errWebAPI)
	}
	if len(body.Response.Players) == 0 {
		return 0, "", nil
	}
	p := body.Response.Players[0]
	if p.GameID == "" {
		return 0, "", nil
	}
	id, err := strconv.ParseUint(p.GameID, 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("%w: invalid gameid", errWebAPI)
	}
	return id, strings.TrimSpace(p.GameExtraInfo), nil
}
