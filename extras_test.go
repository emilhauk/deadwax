package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEvents(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write([]byte(`{"_embedded":{"events":[
			{"url":"https://tm/1","dates":{"start":{"localDate":"2027-03-05"}},"_embedded":{
				"venues":[{"name":"Sentrum Scene","city":{"name":"Oslo"},"country":{"countryCode":"NO"}}],
				"attractions":[{"name":"OPETH"}]}},
			{"url":"https://tm/2","dates":{"start":{"localDate":"2027-03-06"}},"_embedded":{
				"attractions":[{"name":"Opeth Tribute Night"}]}}]}}`))
	}))
	defer srv.Close()
	ticketmasterBase = srv.URL + "/"

	if evs, err := (&Config{}).events("Opeth", "NO"); evs != nil || err != nil || query != "" {
		t.Fatalf("without a key: %v %v %q", evs, err, query)
	}
	evs, err := (&Config{TicketmasterKey: "k"}).events("Opeth", "NO")
	if err != nil || len(evs) != 1 {
		t.Fatalf("got %v %v", evs, err)
	}
	if e := evs[0]; e.When() != "Fri 5 Mar 2027" || e.Where() != "Sentrum Scene, Oslo, NO" || e.URL != "https://tm/1" {
		t.Errorf("got %+v", e)
	}
}

func TestCountry(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LANG", "nb_NO.UTF-8")
	if c := (&Config{}).country(); c != "NO" {
		t.Errorf("locale: %q", c)
	}
	if c := (&Config{Country: "se"}).country(); c != "SE" {
		t.Errorf("config: %q", c)
	}
	if u := ticketSites("AC/DC", "GB")[0][1]; u != "https://www.ticketmaster.co.uk/search?q=AC%2FDC" {
		t.Errorf("link: %q", u)
	}
}

func TestBandsintown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/artists/AC%2FDC/events" || r.URL.Query().Get("app_id") != "mine" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`[
			{"url":"https://bit/1","datetime":"2027-06-02T20:00:00","venue":{"name":"Rockefeller","city":"Oslo","country":"Norway"}},
			{"url":"https://bit/2","datetime":"2027-05-01T19:00:00","venue":{"name":"O2","city":"London","country":"United Kingdom"}}]`))
	}))
	defer srv.Close()
	bandsintownBase, ticketmasterBase = srv.URL+"/", srv.URL+"/none/"
	c := &Config{BandsintownID: "mine"}

	all, err := c.events("AC/DC", "")
	if err != nil || len(all) != 2 || all[0].City != "London" || all[1].When() != "Wed 2 Jun 2027" {
		t.Fatalf("got %+v %v", all, err)
	}
	if _, ok := countryCodes()["norway"]; !ok {
		t.Skip("no tzdata country table on this system")
	}
	home, _ := c.events("AC/DC", "NO")
	if len(home) != 1 || home[0].Where() != "Rockefeller, Oslo, NO" {
		t.Fatalf("got %+v", home)
	}
}
