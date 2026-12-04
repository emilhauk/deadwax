package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestParseLRC(t *testing.T) {
	got := parseLRC("[ar:Someone]\n[00:12.50]Second\n[00:01.00][01:02]First and chorus\n[00:20.00]\n")
	want := []lyricLine{
		{time.Second, "First and chorus"},
		{12500 * time.Millisecond, "Second"},
		{20 * time.Second, ""},
		{62 * time.Second, "First and chorus"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestParseCredits(t *testing.T) {
	got := parseCredits("Daft Punk, MainArtist\r - Nile Rodgers, Guitar\r - , Nobody - Nile Rodgers, Composer, Guitar")
	want := []credit{{"Daft Punk", []string{"Main Artist"}}, {"Nile Rodgers", []string{"Guitar", "Composer"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestQuality(t *testing.T) {
	tr := Track{BitDepth: 24, SampleRate: 192}
	for format, want := range map[int]string{
		27: "FLAC · 24-bit / 192 kHz · Hi-Res",
		7:  "FLAC · 24-bit / 96 kHz · Hi-Res",
		6:  "FLAC · 16-bit / 44.1 kHz",
		5:  "MP3 · 320 kbps",
	} {
		if got := quality(tr, format); got != want {
			t.Errorf("format %d: got %q", format, got)
		}
	}
}

func TestFetchLyricsFallsBackToSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/get":
			http.NotFound(w, r)
		case "/search":
			w.Write([]byte(`[
				{"duration": 400, "syncedLyrics": "[00:01.00]wrong length"},
				{"duration": 181, "plainLyrics": "plain only"},
				{"duration": 179, "plainLyrics": "x", "syncedLyrics": "[00:01.00]right"}
			]`))
		}
	}))
	defer srv.Close()
	lrclibBase = srv.URL + "/"

	l, err := fetchLyrics(Track{ID: -1, Title: "Song", Duration: 180, Performer: &Artist{Name: "Band"}})
	if err != nil || l == nil || len(l.Synced) != 1 || l.Synced[0].Text != "right" {
		t.Fatalf("got %+v, %v", l, err)
	}
}
