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
