package main

import (
	"regexp"
	"strings"
	"unicode"
)

// PlaybackState holds the latest playback metadata received from cliamp events.
type PlaybackState struct {
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album"`
	Path        string `json:"path"`
	Status      string `json:"status"`
	Stream      bool   `json:"stream"`
	StreamTitle string `json:"stream_title"`
}

// TrackQuery represents a parsed track ready to look up on Spotify.
type TrackQuery struct {
	SpotifyID string // Non-empty if the current track is already a Spotify track URI.
	Artist    string
	Title     string
	Raw       string // Human-readable display / fallback search query.
}

type spotifyArtist struct {
	Name string `json:"name"`
}

type spotifyTrack struct {
	ID      string          `json:"id"`
	URI     string          `json:"uri"`
	Name    string          `json:"name"`
	Artists []spotifyArtist `json:"artists"`
}

func (t spotifyTrack) Display() string {
	names := make([]string, 0, len(t.Artists))
	for _, a := range t.Artists {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}
	if len(names) == 0 {
		return t.Name
	}
	return strings.Join(names, ", ") + " - " + t.Name
}

var (
	reNoiseSuffix = regexp.MustCompile(`(?i)\s*[\(\[](?:official\s*(?:music\s*)?(?:video|audio|visualizer)|lyrics?\s*(?:video)?|audio|hd|hq|4k|explicit|clean)[\)\]]`)
	reAnyParens   = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
	reSpaces      = regexp.MustCompile(`\s+`)
)

// ExtractTrackQuery derives a Spotify lookup query from cliamp's playback state.
func ExtractTrackQuery(st PlaybackState) (TrackQuery, bool) {
	if id, ok := extractSpotifyTrackID(st.Path); ok {
		disp := st.Title
		if st.Artist != "" && st.Title != "" {
			disp = st.Artist + " - " + st.Title
		}
		return TrackQuery{
			SpotifyID: id,
			Artist:    st.Artist,
			Title:     st.Title,
			Raw:       disp,
		}, true
	}

	// Prefer live stream metadata (ICY stream title) over the station name.
	if s := strings.TrimSpace(st.StreamTitle); s != "" {
		artist, title := splitArtistTitle(s)
		return TrackQuery{
			Artist: artist,
			Title:  title,
			Raw:    s,
		}, true
	}

	artist := strings.TrimSpace(st.Artist)
	title := strings.TrimSpace(st.Title)
	if artist != "" && title != "" {
		return TrackQuery{
			Artist: artist,
			Title:  title,
			Raw:    artist + " - " + title,
		}, true
	}

	if title != "" && !st.Stream {
		a, t := splitArtistTitle(title)
		return TrackQuery{
			Artist: a,
			Title:  t,
			Raw:    title,
		}, true
	}

	return TrackQuery{}, false
}

func extractSpotifyTrackID(path string) (string, bool) {
	const prefix = "spotify:track:"
	if strings.HasPrefix(path, prefix) {
		id := strings.TrimSpace(strings.TrimPrefix(path, prefix))
		if id != "" {
			return id, true
		}
	}
	return "", false
}

func splitArtistTitle(raw string) (artist, title string) {
	for _, sep := range []string{" - ", " – ", " — "} {
		if idx := strings.Index(raw, sep); idx > 0 {
			a := strings.TrimSpace(raw[:idx])
			t := strings.TrimSpace(raw[idx+len(sep):])
			if a != "" && t != "" {
				return a, t
			}
		}
	}
	return "", strings.TrimSpace(raw)
}

// BuildSearchQueries returns ordered Spotify search queries from most specific to broader fallback.
func BuildSearchQueries(q TrackQuery) []string {
	var queries []string
	add := func(s string) {
		s = strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
		if s == "" {
			return
		}
		for _, existing := range queries {
			if strings.EqualFold(existing, s) {
				return
			}
		}
		queries = append(queries, s)
	}

	cleanTitle := stripNoise(q.Title)
	cleanArtist := stripNoise(q.Artist)

	if cleanArtist != "" && cleanTitle != "" {
		// Plain combined query handles multi-artist strings ("A, B & C") cleanly.
		add(cleanArtist + " " + cleanTitle)

		// Fallback with parentheticals stripped (e.g. "(Radio Edit)", "(Original Mix)").
		bareTitle := strings.TrimSpace(reAnyParens.ReplaceAllString(cleanTitle, ""))
		if bareTitle != "" && !strings.EqualFold(bareTitle, cleanTitle) {
			add(cleanArtist + " " + bareTitle)
		}

		// Fallback with only the primary artist + bare title.
		primaryArtist := firstArtist(cleanArtist)
		if primaryArtist != "" && !strings.EqualFold(primaryArtist, cleanArtist) {
			t := bareTitle
			if t == "" {
				t = cleanTitle
			}
			add(primaryArtist + " " + t)
		}
	} else {
		rawClean := stripNoise(q.Raw)
		add(rawClean)
		bare := strings.TrimSpace(reAnyParens.ReplaceAllString(rawClean, ""))
		add(bare)
	}

	return queries
}

func stripNoise(s string) string {
	s = reNoiseSuffix.ReplaceAllString(s, "")
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

func firstArtist(artists string) string {
	lower := strings.ToLower(artists)
	cut := len(artists)
	for _, sep := range []string{",", " & ", " feat.", " feat ", " ft.", " ft ", " x ", " vs.", " vs "} {
		if idx := strings.Index(lower, sep); idx > 0 && idx < cut {
			cut = idx
		}
	}
	return strings.TrimSpace(artists[:cut])
}

// PickBestTrack chooses the best matching Spotify track from search results.
func PickBestTrack(q TrackQuery, candidates []spotifyTrack) (spotifyTrack, bool) {
	if len(candidates) == 0 {
		return spotifyTrack{}, false
	}

	wantTitle := normalize(stripNoise(q.Title))
	wantTitleBare := normalize(reAnyParens.ReplaceAllString(stripNoise(q.Title), ""))
	wantArtists := splitArtistsNormalized(q.Artist)

	bestIdx := 0
	bestScore := -1

	for i, c := range candidates {
		score := 0
		gotTitle := normalize(c.Name)
		gotTitleBare := normalize(reAnyParens.ReplaceAllString(c.Name, ""))

		if wantTitle != "" {
			switch {
			case gotTitle == wantTitle:
				score += 100
			case wantTitleBare != "" && gotTitleBare == wantTitleBare:
				score += 80
			case strings.Contains(gotTitle, wantTitle) || strings.Contains(wantTitle, gotTitle):
				score += 50
			}
		}

		if len(wantArtists) > 0 {
			matchedArtists := 0
			for _, wa := range wantArtists {
				for _, ga := range c.Artists {
					gn := normalize(ga.Name)
					if gn == wa || (len(wa) >= 3 && (strings.Contains(gn, wa) || strings.Contains(wa, gn))) {
						matchedArtists++
						break
					}
				}
			}
			if matchedArtists == len(wantArtists) {
				score += 100
			} else if matchedArtists > 0 {
				score += 40 + matchedArtists*15
			}
		}

		// Slight preference for Spotify's higher-ranked results on ties.
		score += max(0, 10-i)

		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}

	return candidates[bestIdx], true
}

func splitArtistsNormalized(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	repl := strings.NewReplacer(
		" feat. ", ",", " feat ", ",", " ft. ", ",", " ft ", ",",
		" & ", ",", " and ", ",", " x ", ",", " vs. ", ",", " vs ", ",",
	)
	parts := strings.Split(repl.Replace(strings.ToLower(s)), ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if n := normalize(p); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func normalize(s string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}
