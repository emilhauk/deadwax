package main

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
)

var deezerBase = "https://api.deezer.com/"

type shared struct {
	Kind, ID, Artist, Title, ISRC, UPC string
}

func (c *Client) shared(kind, id string) (s shared, err error) {
	s.Kind, s.ID = kind, id
	switch kind {
	case "track":
		var t Track
		t, err = c.Track(id)
		s.Artist, s.Title, s.ISRC = t.ArtistName(), t.Title, t.ISRC
	case "album":
		var a Album
		a, err = c.Album(id)
		s.Artist, s.Title, s.UPC = a.By(), a.Title, a.UPC
	case "artist":
		var a Artist
		a, err = c.Artist(id)
		s.Artist = a.Name
	}
	return
}

func (s shared) query() string { return strings.TrimSpace(s.Artist + " " + s.Title) }

func (s shared) qobuz() string { return "https://open.qobuz.com/" + s.Kind + "/" + s.ID }

func (s shared) spotify() string {
	return "https://open.spotify.com/search/" + url.PathEscape(s.query())
}

func (s shared) youtube() string {
	return "https://music.youtube.com/search?q=" + url.QueryEscape(s.query())
}

func deezerID(path string) int64 {
	var r struct {
		ID   int64 `json:"id"`
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	u := deezerBase + path
	if getJSON("deezer", u, 30*24*time.Hour, func() ([]byte, error) { return fetchURL(u) }, &r) != nil {
		return 0
	}
	if r.ID == 0 && len(r.Data) > 0 {
		return r.Data[0].ID
	}
	return r.ID
}

func (s shared) everywhere() (string, error) {
	var paths []string
	page := "https://song.link/d/"
	switch s.Kind {
	case "track":
		paths = []string{"track/isrc:" + s.ISRC}
	case "album":
		page = "https://album.link/d/"
		search := url.QueryEscape(fmt.Sprintf(`artist:"%s" album:"%s"`, s.Artist, s.Title))
		paths = []string{"album/upc:" + s.UPC, "album/upc:" + strings.TrimLeft(s.UPC, "0"), "search/album?limit=1&q=" + search}
	}
	for _, p := range paths {
		if id := deezerID(p); id != 0 {
			return fmt.Sprint(page, id), nil
		}
	}
	return "", errors.New("no match on other services for " + s.query())
}

func (g *gui) addShare(m *qt.QMenu, kind, id string) {
	sub := m.AddMenuWithTitle("Share")
	at := qt.QCursor_Pos()
	copyLink := func(label string, link func(shared) (string, error)) {
		sub.AddActionWithText(label).OnTriggered(func() {
			c := g.c
			go func() {
				s, err := c.shared(kind, id)
				u := ""
				if err == nil {
					u, err = link(s)
				}
				mainthread.Start(func() {
					if err != nil {
						qt.QToolTip_ShowText(at, err.Error())
						return
					}
					qt.QGuiApplication_Clipboard().SetText(u)
					qt.QToolTip_ShowText(at, "Copied "+u)
				})
			}()
		})
	}
	plain := func(f func(shared) string) func(shared) (string, error) {
		return func(s shared) (string, error) { return f(s), nil }
	}
	if kind != "artist" {
		copyLink("Copy link for all services", shared.everywhere)
	}
	copyLink("Copy Qobuz link", plain(shared.qobuz))
	copyLink("Copy Spotify search link", plain(shared.spotify))
	copyLink("Copy YouTube Music search link", plain(shared.youtube))
}
