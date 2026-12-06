package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type lyricLine struct {
	At   time.Duration
	Text string
}

type Lyrics struct {
	Synced       []lyricLine
	Plain        string
	Instrumental bool
}

type lrclibTrack struct {
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	Plain        string  `json:"plainLyrics"`
	Synced       string  `json:"syncedLyrics"`
}

var (
	lrclibBase   = "https://lrclib.net/api/"
	lyricsClient = &http.Client{Timeout: 15 * time.Second, Transport: logTransport{}}
	lyricsCache  sync.Map
)

func lrclib(endpoint string, q url.Values, out any) (found bool, err error) {
	req, _ := http.NewRequest("GET", lrclibBase+endpoint+"?"+q.Encode(), nil)
	req.Header.Set("User-Agent", appName)
	res, err := lyricsClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
		return true, json.NewDecoder(res.Body).Decode(out)
	case 404:
		return false, nil
	}
	return false, fmt.Errorf("lrclib %s: %s", endpoint, res.Status)
}

func fetchLyrics(t Track) (*Lyrics, error) {
	if v, ok := lyricsCache.Load(t.ID); ok {
		return v.(*Lyrics), nil
	}
	q := url.Values{"track_name": {t.Title}, "artist_name": {t.ArtistName()}, "duration": {strconv.Itoa(t.Duration)}}
	if t.Album != nil {
		q.Set("album_name", t.Album.Title)
	}
	var hit lrclibTrack
	found, err := lrclib("get", q, &hit)
	if err != nil {
		return nil, err
	}
	if !found {
		var hits []lrclibTrack
		if _, err := lrclib("search", url.Values{"track_name": {t.Title}, "artist_name": {t.ArtistName()}}, &hits); err != nil {
			return nil, err
		}
		h := bestLyrics(hits, t.Duration)
		if h == nil {
			lyricsCache.Store(t.ID, (*Lyrics)(nil))
			return nil, nil
		}
		hit = *h
	}
	l := &Lyrics{Synced: parseLRC(hit.Synced), Plain: hit.Plain, Instrumental: hit.Instrumental}
	lyricsCache.Store(t.ID, l)
	return l, nil
}

func bestLyrics(hits []lrclibTrack, dur int) *lrclibTrack {
	var pick *lrclibTrack
	for i := range hits {
		h := &hits[i]
		if math.Abs(h.Duration-float64(dur)) > 5 || h.Plain == "" && h.Synced == "" && !h.Instrumental {
			continue
		}
		if pick == nil || h.Synced != "" && pick.Synced == "" {
			pick = h
		}
	}
	return pick
}

var lrcTag = regexp.MustCompile(`^\[(\d+):(\d+(?:\.\d+)?)\]`)

func parseLRC(s string) []lyricLine {
	var out []lyricLine
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		var ats []time.Duration
		for m := lrcTag.FindStringSubmatch(line); m != nil; m = lrcTag.FindStringSubmatch(line) {
			mins, _ := strconv.Atoi(m[1])
			secs, _ := strconv.ParseFloat(m[2], 64)
			ats = append(ats, time.Duration(mins)*time.Minute+time.Duration(secs*float64(time.Second)))
			line = line[len(m[0]):]
		}
		for _, at := range ats {
			out = append(out, lyricLine{at, strings.TrimSpace(line)})
		}
	}
	slices.SortStableFunc(out, func(a, b lyricLine) int { return cmp.Compare(a.At, b.At) })
	return out
}
