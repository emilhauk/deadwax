package main

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var apiBase = "https://www.qobuz.com/api.json/0.2/"

type Config struct {
	AppID     string `json:"app_id"`
	AppSecret string `json:"app_secret"`
	Token     string `json:"user_auth_token"`
	Format    int    `json:"format_id"`

	HidePlaylists   bool   `json:"hide_playlists,omitempty"`
	TicketmasterKey string `json:"ticketmaster_key,omitempty"`
	BandsintownID   string `json:"bandsintown_app_id,omitempty"`
	Country         string `json:"country,omitempty"`
}

func configDir() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "deadwax")
}

func loadConfig() (*Config, error) {
	c := &Config{Format: 27}
	b, err := os.ReadFile(filepath.Join(configDir(), "config.json"))
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, c)
}

func (c *Config) save() error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(filepath.Join(configDir(), "config.json"), b, 0o600)
}

type Client struct {
	cfg  *Config
	http *http.Client
}

func newClient() (*Client, error) {
	cfg, err := loadConfig()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if cfg.AppID == "" || cfg.AppSecret == "" {
		return nil, fmt.Errorf("set app_id and app_secret in %s", filepath.Join(configDir(), "config.json"))
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: 20 * time.Second, Transport: logTransport{}}}, nil
}

func (c *Client) get(endpoint string, q url.Values, out any) error {
	body, err := cached(endpoint, apiBase+endpoint+"?"+q.Encode(), apiTTL, func() ([]byte, error) { return c.call(endpoint, q) })
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

func (c *Client) send(endpoint string, q url.Values, out any) error {
	body, err := c.call(endpoint, q)
	if err != nil {
		return err
	}
	dropCache("favorite/", "playlist/", "user/")
	return json.Unmarshal(body, out)
}

func (c *Client) call(endpoint string, q url.Values) ([]byte, error) {
	q.Set("app_id", c.cfg.AppID)
	req, _ := http.NewRequest("GET", apiBase+endpoint+"?"+q.Encode(), nil)
	req.Header.Set("X-App-Id", c.cfg.AppID)
	if c.cfg.Token != "" {
		req.Header.Set("X-User-Auth-Token", c.cfg.Token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		var e struct{ Message string }
		json.Unmarshal(body, &e)
		return nil, fmt.Errorf("qobuz %s: %d %s", endpoint, res.StatusCode, e.Message)
	}
	return body, nil
}

type Image struct {
	Small     string `json:"small"`
	Medium    string `json:"medium"`
	Thumbnail string `json:"thumbnail"`
	Large     string `json:"large"`
}

type Named struct {
	Name string `json:"name"`
}

type Artist struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Image     *Image `json:"image"`
	Biography *struct {
		Content string `json:"content"`
	} `json:"biography"`
	Tracks *struct {
		Items []Track `json:"items"`
	} `json:"tracks"`
}

type Album struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Artist Artist `json:"artist"`
	Image  Image  `json:"image"`
	Tracks *struct {
		Items []Track `json:"items"`
	} `json:"tracks"`
	Description string  `json:"description"`
	Label       *Named  `json:"label"`
	Genre       *Named  `json:"genre"`
	Released    string  `json:"release_date_original"`
	TracksCount int     `json:"tracks_count"`
	Duration    int     `json:"duration"`
	UPC         string  `json:"upc"`
	Awards      []Named `json:"awards"`
	BitDepth    int     `json:"maximum_bit_depth"`
	SampleRate  float64 `json:"maximum_sampling_rate"`
	Artists     []Named `json:"artists"`
	SameArtist  *struct {
		Items []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Image    Image  `json:"image"`
			Released string `json:"release_date_original"`
		} `json:"items"`
	} `json:"albums_same_artist"`
}

func (a Album) By() string {
	if a.Artist.Name == "" && len(a.Artists) > 0 {
		return a.Artists[0].Name
	}
	return a.Artist.Name
}

type Track struct {
	ID         int64   `json:"id"`
	Title      string  `json:"title"`
	Version    string  `json:"version"`
	Duration   int     `json:"duration"`
	Number     int     `json:"track_number"`
	Performer  *Artist `json:"performer"`
	Album      *Album  `json:"album"`
	Composer   *Artist `json:"composer"`
	Performers string  `json:"performers"`
	Work       string  `json:"work"`
	ISRC       string  `json:"isrc"`
	Copyright  string  `json:"copyright"`
	Explicit   bool    `json:"parental_warning"`
	EntryID    int64   `json:"playlist_track_id"`
	BitDepth   int     `json:"maximum_bit_depth"`
	SampleRate float64 `json:"maximum_sampling_rate"`
}

func (t Track) ArtistName() string {
	if t.Performer != nil {
		return t.Performer.Name
	}
	if t.Album != nil {
		return t.Album.Artist.Name
	}
	return ""
}

type Playlist struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Images []string `json:"images300"`
	Owner  struct {
		ID int64 `json:"id"`
	} `json:"owner"`
	Tracks *struct {
		Items []Track `json:"items"`
	} `json:"tracks"`
}

type page[T any] struct {
	Items []T `json:"items"`
}

func (c *Client) Login(email, password string) error {
	sum := md5.Sum([]byte(password))
	var r struct {
		Token string `json:"user_auth_token"`
	}
	if err := c.send("user/login", url.Values{"email": {email}, "password": {hex.EncodeToString(sum[:])}}, &r); err != nil {
		return err
	}
	c.cfg.Token = r.Token
	return c.cfg.save()
}

type SearchResult struct {
	Artists   page[Artist]   `json:"artists"`
	Albums    page[Album]    `json:"albums"`
	Tracks    page[Track]    `json:"tracks"`
	Playlists page[Playlist] `json:"playlists"`
}

func (c *Client) Search(q string) (r SearchResult, err error) {
	err = c.get("catalog/search", url.Values{"query": {q}, "limit": {"20"}}, &r)
	return
}

func (c *Client) Album(id string) (a Album, err error) {
	err = c.get("album/get", url.Values{"album_id": {id}, "extra": {"albumsFromSameArtist"}}, &a)
	if a.Tracks == nil {
		return
	}
	for i := range a.Tracks.Items {
		t := &a.Tracks.Items[i]
		if t.Album == nil {
			t.Album = &Album{ID: a.ID, Title: a.Title, Artist: a.Artist, Image: a.Image}
		}
	}
	return
}

func (c *Client) Track(id string) (t Track, err error) {
	err = c.get("track/get", url.Values{"track_id": {id}}, &t)
	return
}

func (c *Client) Artist(id string) (a Artist, err error) {
	err = c.get("artist/get", url.Values{"artist_id": {id}, "extra": {"tracks"}, "limit": {"50"}}, &a)
	return
}

type Releases struct {
	Type  string `json:"type"`
	Items []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Image Image  `json:"image"`
		Dates struct {
			Original string `json:"original"`
		} `json:"dates"`
	} `json:"items"`
}

func (c *Client) Releases(artistID string) ([]Releases, error) {
	var r struct {
		Releases []Releases `json:"releases"`
	}
	err := c.get("artist/page", url.Values{"artist_id": {artistID}, "sort": {"release_date"}}, &r)
	return r.Releases, err
}

func (c *Client) Similar(id string) ([]Artist, error) {
	var r struct {
		Artists page[Artist] `json:"artists"`
	}
	err := c.get("artist/getSimilarArtists", url.Values{"artist_id": {id}, "limit": {"12"}}, &r)
	return r.Artists.Items, err
}

func (c *Client) Featured(kind string) ([]Album, error) {
	var r struct {
		Albums page[Album] `json:"albums"`
	}
	err := c.get("album/getFeatured", url.Values{"type": {kind}, "limit": {"20"}}, &r)
	return r.Albums.Items, err
}

func (c *Client) Suggest(albumID string) ([]Album, error) {
	var r struct {
		Albums page[Album] `json:"albums"`
	}
	err := c.get("album/suggest", url.Values{"album_id": {albumID}}, &r)
	return r.Albums.Items, err
}

func (c *Client) Playlist(id string) (p Playlist, err error) {
	err = c.get("playlist/get", url.Values{"playlist_id": {id}, "extra": {"tracks"}, "limit": {"500"}}, &p)
	return
}

type User struct {
	ID   int64  `json:"id"`
	Name string `json:"display_name"`
}

func (c *Client) User() (u User, err error) {
	err = c.get("user/get", url.Values{}, &u)
	return
}

func (c *Client) SetFavorite(kind, id string, on bool) error {
	endpoint := map[bool]string{true: "favorite/create", false: "favorite/delete"}[on]
	return c.send(endpoint, url.Values{kind + "_ids": {id}}, &struct{}{})
}

func (c *Client) CreatePlaylist(name string) (p Playlist, err error) {
	err = c.send("playlist/create", url.Values{"name": {name}, "is_public": {"false"}}, &p)
	return
}

func (c *Client) RemovePlaylist(p Playlist, me int64) error {
	endpoint := "playlist/unsubscribe"
	if p.Owner.ID == me {
		endpoint = "playlist/delete"
	}
	return c.send(endpoint, url.Values{"playlist_id": {fmt.Sprint(p.ID)}}, &struct{}{})
}

func (c *Client) AddToPlaylist(id int64, track string) error {
	return c.send("playlist/addTracks", url.Values{"playlist_id": {fmt.Sprint(id)}, "track_ids": {track}}, &struct{}{})
}

func (c *Client) RemoveFromPlaylist(entry string) error {
	playlist, id, _ := strings.Cut(entry, "/")
	return c.send("playlist/deleteTracks", url.Values{"playlist_id": {playlist}, "playlist_track_ids": {id}}, &struct{}{})
}

type Favorites struct {
	Artists page[Artist] `json:"artists"`
	Albums  page[Album]  `json:"albums"`
	Tracks  page[Track]  `json:"tracks"`
}

func (c *Client) Favorites() (f Favorites, err error) {
	err = c.get("favorite/getUserFavorites", url.Values{"limit": {"500"}}, &f)
	return
}

func (c *Client) Playlists() ([]Playlist, error) {
	var r struct {
		Playlists page[Playlist] `json:"playlists"`
	}
	err := c.get("playlist/getUserPlaylists", url.Values{"limit": {"500"}}, &r)
	return r.Playlists.Items, err
}

func (c *Client) StreamURL(trackID int64) (string, error) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	id := strconv.FormatInt(trackID, 10)
	f := strconv.Itoa(c.cfg.Format)
	sum := md5.Sum([]byte("trackgetFileUrlformat_id" + f + "intentstreamtrack_id" + id + ts + c.cfg.AppSecret))
	var r struct {
		URL string `json:"url"`
	}
	err := c.send("track/getFileUrl", url.Values{
		"track_id": {id}, "format_id": {f}, "intent": {"stream"},
		"request_ts": {ts}, "request_sig": {hex.EncodeToString(sum[:])},
	}, &r)
	if err == nil && r.URL == "" {
		err = errors.New("no stream url (track unavailable or subscription too low)")
	}
	return r.URL, err
}

func (c *Client) Tracks(uri string) ([]Track, int, error) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "qobuz" {
		return nil, 0, fmt.Errorf("not a qobuz:// uri: %q", uri)
	}
	id := u.Path[1:]
	var ts []Track
	switch u.Host {
	case "track":
		var t Track
		t, err = c.Track(id)
		ts = []Track{t}
	case "album":
		var a Album
		a, err = c.Album(id)
		ts = a.Tracks.Items
	case "playlist":
		var p Playlist
		p, err = c.Playlist(id)
		ts = p.Tracks.Items
	case "artist":
		var a Artist
		a, err = c.Artist(id)
		if a.Tracks != nil {
			ts = a.Tracks.Items
		}
	default:
		err = fmt.Errorf("unknown qobuz uri kind %q", u.Host)
	}
	if err != nil {
		return nil, 0, err
	}
	if len(ts) == 0 {
		return nil, 0, fmt.Errorf("nothing to play in %s", uri)
	}
	start := 0
	if s := u.Query().Get("start"); s != "" {
		for i, t := range ts {
			if strconv.FormatInt(t.ID, 10) == s {
				start = i
			}
		}
	}
	return ts, start, nil
}
