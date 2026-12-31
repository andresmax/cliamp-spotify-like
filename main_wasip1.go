//go:build wasip1

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	cliamp "github.com/andresmax/cliamp-spotify-like/sdk"
)

const (
	defaultAccountsBase = "https://accounts.spotify.com"
	defaultAPIBase      = "https://api.spotify.com"

	storeKeyAccessToken = "spotify_access_token"
	storeKeyExpiresAt   = "spotify_token_expires_at"
)

var currentState PlaybackState

func main() {}

func init() {
	cliamp.Handle = handle
}

func handle(method string, params json.RawMessage) (any, error) {
	switch method {
	case "playback.state", "track.change":
		updateState(params)
		return nil, nil
	case "key":
		var p struct {
			Key string `json:"key"`
		}
		if err := json.Unmarshal(params, &p); err == nil && p.Key == "n" {
			return likeCurrentTrack()
		}
		return nil, nil
	case "command.like":
		return likeCurrentTrack()
	default:
		return nil, nil
	}
}

func updateState(params json.RawMessage) {
	var st PlaybackState
	if err := json.Unmarshal(params, &st); err != nil {
		return
	}
	// Some events may nest the track under {"track": {...}}.
	if st.Title == "" && st.StreamTitle == "" && st.Path == "" {
		var wrapped struct {
			Track PlaybackState `json:"track"`
		}
		if err := json.Unmarshal(params, &wrapped); err == nil {
			st = wrapped.Track
		}
	}
	if st.Title != "" || st.StreamTitle != "" || st.Artist != "" || st.Path != "" || st.Status != "" {
		currentState = st
	}
}

type pluginConfig struct {
	ClientID     string
	RefreshToken string
	AccountsBase string
	APIBase      string
}

func loadConfig() (pluginConfig, error) {
	var raw map[string]string
	if err := cliamp.Call("config", nil, &raw); err != nil {
		return pluginConfig{}, err
	}
	var rt string
	if err := cliamp.Call("credentials.get", map[string]string{"key": "refresh_token"}, &rt); err != nil {
		return pluginConfig{}, err
	}
	cfg := pluginConfig{
		ClientID:     strings.TrimSpace(raw["client_id"]),
		RefreshToken: strings.TrimSpace(rt),
		AccountsBase: strings.TrimRight(strings.TrimSpace(raw["accounts_base_url"]), "/"),
		APIBase:      strings.TrimRight(strings.TrimSpace(raw["api_base_url"]), "/"),
	}
	if cfg.AccountsBase == "" {
		cfg.AccountsBase = defaultAccountsBase
	}
	if cfg.APIBase == "" {
		cfg.APIBase = defaultAPIBase
	}
	return cfg, nil
}

type httpResponse struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers"`
	Body    string              `json:"body"`
}

func doHTTP(method, reqURL string, headers map[string]string, body string) (httpResponse, error) {
	var resp httpResponse
	params := map[string]any{
		"method":  method,
		"url":     reqURL,
		"headers": headers,
	}
	if body != "" {
		params["body"] = body
	}
	err := cliamp.Call("http.request", params, &resp)
	return resp, err
}

func showMessage(text string) {
	_ = cliamp.Call("ui.message", map[string]string{"text": text}, nil)
}

func logInfo(msg string) {
	_ = cliamp.Call("log", map[string]string{"level": "info", "message": msg}, nil)
}

func logError(msg string) {
	_ = cliamp.Call("log", map[string]string{"level": "error", "message": msg}, nil)
}

func getAccessToken(cfg pluginConfig, forceRefresh bool) (string, error) {
	if !forceRefresh {
		var cachedTok, expStr string
		_ = cliamp.Call("store.get", map[string]string{"key": storeKeyAccessToken}, &cachedTok)
		_ = cliamp.Call("store.get", map[string]string{"key": storeKeyExpiresAt}, &expStr)
		if cachedTok != "" && expStr != "" {
			if exp, err := strconv.ParseInt(expStr, 10, 64); err == nil && time.Now().Unix()+60 < exp {
				return cachedTok, nil
			}
		}
	}

	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {cfg.RefreshToken},
		"client_id":     {cfg.ClientID},
	}
	resp, err := doHTTP(
		"POST",
		cfg.AccountsBase+"/api/token",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		form.Encode(),
	)
	if err != nil {
		return "", fmt.Errorf("token request failed: %w", err)
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return "", fmt.Errorf("token refresh HTTP %d", resp.Status)
	}

	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &tok); err != nil {
		return "", fmt.Errorf("decode token: %w", err)
	}
	if tok.AccessToken == "" {
		return "", errors.New("empty access_token from Spotify")
	}

	if tok.ExpiresIn <= 0 {
		tok.ExpiresIn = 3600
	}
	exp := time.Now().Unix() + tok.ExpiresIn
	_ = cliamp.Call("store.set", map[string]any{"key": storeKeyAccessToken, "value": tok.AccessToken}, nil)
	_ = cliamp.Call("store.set", map[string]any{"key": storeKeyExpiresAt, "value": strconv.FormatInt(exp, 10)}, nil)

	// Persist rotated refresh token if Spotify returned a new one.
	if tok.RefreshToken != "" && tok.RefreshToken != cfg.RefreshToken {
		_ = cliamp.Call("credentials.set", map[string]string{"key": "refresh_token", "value": tok.RefreshToken}, nil)
	}

	return tok.AccessToken, nil
}

func searchSpotify(cfg pluginConfig, token string, q TrackQuery) (spotifyTrack, int, error) {
	queries := BuildSearchQueries(q)
	for _, queryStr := range queries {
		u := cfg.APIBase + "/v1/search?type=track&limit=5&q=" + url.QueryEscape(queryStr)
		resp, err := doHTTP("GET", u, map[string]string{
			"Authorization": "Bearer " + token,
		}, "")
		if err != nil {
			return spotifyTrack{}, 0, err
		}
		if resp.Status == 401 || resp.Status == 429 {
			return spotifyTrack{}, resp.Status, fmt.Errorf("search HTTP %d", resp.Status)
		}
		if resp.Status < 200 || resp.Status >= 300 {
			return spotifyTrack{}, resp.Status, fmt.Errorf("search HTTP %d", resp.Status)
		}
		var payload struct {
			Tracks struct {
				Items []spotifyTrack `json:"items"`
			} `json:"tracks"`
		}
		if err := json.Unmarshal([]byte(resp.Body), &payload); err != nil {
			return spotifyTrack{}, resp.Status, err
		}
		if best, ok := PickBestTrack(q, payload.Tracks.Items); ok {
			return best, resp.Status, nil
		}
	}
	return spotifyTrack{}, 200, nil
}

func saveTrackToLibrary(cfg pluginConfig, token, trackID string) (int, error) {
	uri := "spotify:track:" + trackID
	u := cfg.APIBase + "/v1/me/library?uris=" + url.QueryEscape(uri)
	resp, err := doHTTP("PUT", u, map[string]string{
		"Authorization": "Bearer " + token,
	}, "")
	if err != nil {
		return 0, err
	}
	if resp.Status >= 200 && resp.Status < 300 {
		return resp.Status, nil
	}
	// Fallback for legacy endpoint if /v1/me/library ever returns 404.
	if resp.Status == 404 {
		u2 := cfg.APIBase + "/v1/me/tracks?ids=" + url.QueryEscape(trackID)
		resp2, err2 := doHTTP("PUT", u2, map[string]string{
			"Authorization": "Bearer " + token,
		}, "")
		if err2 != nil {
			return 0, err2
		}
		if resp2.Status >= 200 && resp2.Status < 300 {
			return resp2.Status, nil
		}
		return resp2.Status, fmt.Errorf("save HTTP %d", resp2.Status)
	}
	return resp.Status, fmt.Errorf("save HTTP %d", resp.Status)
}

func likeCurrentTrack() (any, error) {
	q, ok := ExtractTrackQuery(currentState)
	if !ok {
		msg := "Spotify Like: no track playing"
		showMessage(msg)
		return msg, nil
	}

	cfg, err := loadConfig()
	if err != nil {
		logError("loadConfig: " + err.Error())
		msg := "Spotify Like: failed to read config"
		showMessage(msg)
		return msg, nil
	}
	if cfg.ClientID == "" || cfg.RefreshToken == "" {
		msg := "Spotify Like: run 'cliamp plugins setup spotify-like' first"
		showMessage(msg)
		return msg, nil
	}

	token, err := getAccessToken(cfg, false)
	if err != nil {
		logError(err.Error())
		msg := "Spotify Like: auth failed — check refresh token in setup"
		showMessage(msg)
		return msg, nil
	}

	trackID := q.SpotifyID
	display := q.Raw

	if trackID == "" {
		match, status, err := searchSpotify(cfg, token, q)
		if status == 401 {
			token, err = getAccessToken(cfg, true)
			if err == nil {
				match, status, err = searchSpotify(cfg, token, q)
			}
		}
		if err != nil {
			logError("search: " + err.Error())
			msg := formatAPIError("search", status)
			showMessage(msg)
			return msg, nil
		}
		if match.ID == "" {
			msg := "Spotify Like: not found — " + q.Raw
			showMessage(msg)
			return msg, nil
		}
		trackID = match.ID
		display = match.Display()
	}

	status, err := saveTrackToLibrary(cfg, token, trackID)
	if status == 401 {
		token, err = getAccessToken(cfg, true)
		if err == nil {
			status, err = saveTrackToLibrary(cfg, token, trackID)
		}
	}
	if err != nil {
		logError("save: " + err.Error())
		msg := formatAPIError("save", status)
		showMessage(msg)
		return msg, nil
	}

	msg := "♥ Saved to Spotify: " + display
	logInfo(msg)
	showMessage(msg)
	return msg, nil
}

func formatAPIError(op string, status int) string {
	switch status {
	case 401:
		return "Spotify Like: token expired — re-run auth.py and cliamp plugins setup spotify-like"
	case 403:
		return "Spotify Like: missing user-library-modify scope (re-run auth.py)"
	case 429:
		return "Spotify Like: rate limited by Spotify, try again shortly"
	default:
		if status > 0 {
			return fmt.Sprintf("Spotify Like: %s failed (HTTP %d)", op, status)
		}
		return fmt.Sprintf("Spotify Like: %s failed (network error)", op)
	}
}
