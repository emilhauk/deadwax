package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	audioDBBase      = "https://www.theaudiodb.com/api/v1/json/123/"
	ticketmasterBase = "https://app.ticketmaster.com/discovery/v2/"
	extrasClient     = &http.Client{Timeout: 15 * time.Second, Transport: logTransport{}}
	ticketmasterGate sync.Mutex
)

func fetchURL(u string) ([]byte, error) {
	res, err := extrasClient.Get(u)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", res.Request.URL.Host, res.Status)
	}
	return io.ReadAll(res.Body)
}

func getJSON(group, u string, ttl time.Duration, fetch func() ([]byte, error), out any) error {
	b, err := cached(group, u, ttl, fetch)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

type ArtistArt struct {
	Logo, Formed, Origin, Genre, Website string
	Photos                               []string
}

func artistArt(name string) (*ArtistArt, error) {
	var r struct {
		Artists []map[string]any `json:"artists"`
	}
	u := audioDBBase + "search.php?s=" + url.QueryEscape(name)
	if err := getJSON("audiodb", u, 7*24*time.Hour, func() ([]byte, error) { return fetchURL(u) }, &r); err != nil {
		return nil, err
	}
	art := &ArtistArt{}
	if len(r.Artists) > 0 {
		str := func(k string) string { s, _ := r.Artists[0][k].(string); return s }
		if strings.EqualFold(str("strArtist"), name) {
			*art = ArtistArt{Logo: str("strArtistLogo"), Formed: str("intFormedYear"), Origin: str("strCountry"),
				Genre: str("strGenre"), Website: str("strWebsite")}
			for _, k := range []string{"strArtistFanart", "strArtistFanart2", "strArtistFanart3", "strArtistFanart4", "strArtistWideThumb"} {
				if u := str(k); u != "" {
					art.Photos = append(art.Photos, u)
				}
			}
		}
	}
	return art, nil
}

type Event struct {
	Artist, Date, Venue, City, Country, URL string
}

func (e Event) When() string {
	if t, err := time.Parse(time.DateOnly, e.Date); err == nil {
		return t.Format("Mon 2 Jan 2006")
	}
	return e.Date
}

func (e Event) Where() string {
	return strings.Join(slices.DeleteFunc([]string{e.Venue, e.City, e.Country}, func(s string) bool { return s == "" }), ", ")
}

func (c *Config) country() string {
	if c.Country != "" {
		return strings.ToUpper(c.Country)
	}
	lang, _, _ := strings.Cut(cmp.Or(os.Getenv("LC_ALL"), os.Getenv("LANG")), ".")
	_, cc, _ := strings.Cut(lang, "_")
	return cc
}

func (c *Config) events(artist, country string) ([]Event, error) {
	if c.TicketmasterKey == "" {
		return nil, nil
	}
	q := url.Values{"apikey": {c.TicketmasterKey}, "keyword": {artist}, "classificationName": {"music"},
		"sort": {"date,asc"}, "size": {"50"}}
	if country != "" {
		q.Set("countryCode", country)
	}
	var r struct {
		Embedded struct {
			Events []struct {
				URL   string `json:"url"`
				Dates struct {
					Start struct {
						LocalDate string `json:"localDate"`
					} `json:"start"`
				} `json:"dates"`
				Embedded struct {
					Venues []struct {
						Name    string `json:"name"`
						City    Named  `json:"city"`
						Country struct {
							Code string `json:"countryCode"`
						} `json:"country"`
					} `json:"venues"`
					Attractions []Named `json:"attractions"`
				} `json:"_embedded"`
			} `json:"events"`
		} `json:"_embedded"`
	}
	u := ticketmasterBase + "events.json?" + q.Encode()
	if err := getJSON("ticketmaster", u, 12*time.Hour, func() ([]byte, error) {
		ticketmasterGate.Lock()
		defer ticketmasterGate.Unlock()
		defer time.Sleep(250 * time.Millisecond)
		return fetchURL(u)
	}, &r); err != nil {
		return nil, err
	}
	out := []Event{}
	for _, e := range r.Embedded.Events {
		if !slices.ContainsFunc(e.Embedded.Attractions, func(a Named) bool { return strings.EqualFold(a.Name, artist) }) {
			continue
		}
		ev := Event{Artist: artist, Date: e.Dates.Start.LocalDate, URL: e.URL}
		if vs := e.Embedded.Venues; len(vs) > 0 {
			ev.Venue, ev.City, ev.Country = vs[0].Name, vs[0].City.Name, vs[0].Country.Code
		}
		out = append(out, ev)
	}
	return out, nil
}

var ticketmasterTLD = map[string]string{"": "com", "US": "com", "GB": "co.uk", "AU": "com.au", "NZ": "co.nz", "MX": "com.mx"}

func ticketSites(artist, country string) [][2]string {
	tld := cmp.Or(ticketmasterTLD[country], strings.ToLower(country))
	q := url.QueryEscape(artist)
	return [][2]string{
		{"Ticketmaster", "https://www.ticketmaster." + tld + "/search?q=" + q},
		{"Bandsintown", "https://www.bandsintown.com/" + url.PathEscape(artist)},
		{"Songkick", "https://www.songkick.com/search?type=artists&query=" + q},
	}
}
