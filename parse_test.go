package main

import "testing"

func TestExtractTrackQueryRadioStream(t *testing.T) {
	st := PlaybackState{
		Title:       "DI.FM - Chill EDM",
		Stream:      true,
		StreamTitle: "Regard, Troye Sivan & Tate McRae - You",
		Status:      "playing",
	}
	q, ok := ExtractTrackQuery(st)
	if !ok {
		t.Fatal("expected track query")
	}
	if q.Artist != "Regard, Troye Sivan & Tate McRae" {
		t.Fatalf("artist = %q", q.Artist)
	}
	if q.Title != "You" {
		t.Fatalf("title = %q", q.Title)
	}
}

func TestExtractTrackQueryRadioNoMetadata(t *testing.T) {
	st := PlaybackState{
		Title:  "DI.FM - Chill EDM",
		Stream: true,
	}
	if _, ok := ExtractTrackQuery(st); ok {
		t.Fatal("expected false for stream without stream_title or artist")
	}
}

func TestExtractTrackQuerySpotifyURI(t *testing.T) {
	st := PlaybackState{
		Title:  "You",
		Artist: "Regard",
		Path:   "spotify:track:2cc8Sw1OnCuA5bV8byWqpE",
	}
	q, ok := ExtractTrackQuery(st)
	if !ok || q.SpotifyID != "2cc8Sw1OnCuA5bV8byWqpE" {
		t.Fatalf("got %+v, ok=%v", q, ok)
	}
}

func TestBuildSearchQueriesAndPickBestTrack(t *testing.T) {
	q := TrackQuery{
		Artist: "Regard, Troye Sivan & Tate McRae",
		Title:  "You (Official Video)",
		Raw:    "Regard, Troye Sivan & Tate McRae - You (Official Video)",
	}
	queries := BuildSearchQueries(q)
	if len(queries) == 0 || queries[0] != "Regard, Troye Sivan & Tate McRae You" {
		t.Fatalf("unexpected queries: %#v", queries)
	}

	candidates := []spotifyTrack{
		{ID: "wrong", URI: "spotify:track:wrong", Name: "You (Acoustic)", Artists: []spotifyArtist{{Name: "Regard"}}},
		{ID: "exact", URI: "spotify:track:exact", Name: "You", Artists: []spotifyArtist{{Name: "Regard"}, {Name: "Troye Sivan"}, {Name: "Tate McRae"}}},
	}
	best, ok := PickBestTrack(q, candidates)
	if !ok || best.ID != "exact" {
		t.Fatalf("expected exact, got %+v", best)
	}
}
