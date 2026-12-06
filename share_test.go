package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestShareLinks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/track/isrc:GBCKC0000153":
			fmt.Fprint(w, `{"id":549229}`)
		case "/album/upc:828768291221":
			fmt.Fprint(w, `{"id":72270}`)
		case "/search/album":
			fmt.Fprint(w, `{"data":[{"id":99}]}`)
		default:
			fmt.Fprint(w, `{"error":{"message":"no data"}}`)
		}
	}))
	defer srv.Close()
	deezerBase = srv.URL + "/"

	for _, c := range []struct {
		s    shared
		want string
	}{
		{shared{Kind: "track", ISRC: "GBCKC0000153"}, "https://song.link/d/549229"},
		{shared{Kind: "album", UPC: "0828768291221"}, "https://album.link/d/72270"},
		{shared{Kind: "album", UPC: "1", Artist: "Opeth", Title: "Orchid"}, "https://album.link/d/99"},
		{shared{Kind: "track", ISRC: "NOPE"}, ""},
	} {
		if got, err := c.s.everywhere(); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%+v: got %q, %v", c.s, got, err)
		}
	}
	s := shared{Kind: "album", ID: "abc", Artist: "AC/DC", Title: "Back in Black"}
	if s.qobuz() != "https://open.qobuz.com/album/abc" || s.spotify() != "https://open.spotify.com/search/AC%2FDC%20Back%20in%20Black" {
		t.Errorf("got %q %q", s.qobuz(), s.spotify())
	}
}
