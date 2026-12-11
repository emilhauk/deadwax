package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func wav(secs float64) []byte {
	const rate = 44100
	n := int(secs * rate)
	b := make([]byte, 44+2*n)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+2*n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(2*n))
	for i := range n {
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(int16(300*math.Sin(float64(i)*0.05))))
	}
	return b
}

func TestPlayerQueue(t *testing.T) {
	audio := wav(1.5)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/album/get"):
			fmt.Fprint(w, `{"id":"a1","title":"Album","artist":{"name":"Artist"},"tracks":{"items":[{"id":1,"title":"One","duration":1},{"id":2,"title":"Two","duration":1},{"id":3,"title":"Three","duration":1}]}}`)
		case strings.HasSuffix(r.URL.Path, "/track/getFileUrl"):
			fmt.Fprintf(w, `{"url":"%s/audio/%s.wav"}`, srv.URL, r.URL.Query().Get("track_id"))
		case strings.HasPrefix(r.URL.Path, "/audio/"):
			w.Write(audio)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL + "/"

	c := &Client{cfg: &Config{AppID: "x", AppSecret: "y", Format: 6}, http: srv.Client()}
	changes := make(chan PlayerState, 64)
	p, err := newPlayer(c, func(s PlayerState) { changes <- s }, "--ao=null")
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, ok func(PlayerState) bool) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			select {
			case s := <-changes:
				if ok(s) {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %s, state %+v", what, p.State())
			}
		}
	}
	playingID := func(id int64) func(PlayerState) bool {
		return func(s PlayerState) bool { return s.Playing && s.Track != nil && s.Track.ID == id }
	}

	if err := p.PlayURI("qobuz://album/a1?start=2"); err != nil {
		t.Fatal(err)
	}
	waitFor("start at track 2", playingID(2))
	if err := p.SetVolume(0.5); err != nil {
		t.Fatal(err)
	}
	if d, _ := p.cmd("get_property", "volume"); string(d) != "50.000000" && string(d) != "50" {
		t.Fatalf("volume: %s", d)
	}
	waitFor("gapless advance to track 3", playingID(3))
	if s := p.State(); s.HasNext || !s.HasPrev {
		t.Fatalf("at last track: %+v", s)
	}
	p.Jump(0)
	waitFor("jump to track 1", playingID(1))
	p.Next()
	waitFor("next to track 2", playingID(2))
	p.Jump(2)
	waitFor("track 3", playingID(3))
	waitFor("queue end", func(s PlayerState) bool { return !s.Playing })
}

func TestPlayerResumesStalledStream(t *testing.T) {
	stallTimeout = 500 * time.Millisecond
	audio := wav(3)
	var reqs atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/track/get"):
			fmt.Fprint(w, `{"id":1,"title":"One","duration":3}`)
		case strings.HasSuffix(r.URL.Path, "/track/getFileUrl"):
			fmt.Fprintf(w, `{"url":"%s/audio/1.wav"}`, srv.URL)
		case reqs.Add(1) == 1:
			w.Header().Set("Content-Length", fmt.Sprint(len(audio)))
			w.Write(audio[:len(audio)/3])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			http.ServeContent(w, r, "1.wav", time.Time{}, bytes.NewReader(audio))
		}
	}))
	defer srv.Close()
	apiBase = srv.URL + "/"

	c := &Client{cfg: &Config{AppID: "x", AppSecret: "y", Format: 6}, http: srv.Client()}
	changes := make(chan PlayerState, 64)
	p, err := newPlayer(c, func(s PlayerState) { changes <- s }, "--ao=null")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.PlayURI("qobuz://track/1"); err != nil {
		t.Fatal(err)
	}
	played := false
	deadline := time.After(15 * time.Second)
	for {
		select {
		case s := <-changes:
			played = played || s.Playing
			if played && !s.Playing {
				if reqs.Load() < 2 {
					t.Fatal("track ended without the stream being reloaded")
				}
				return
			}
		case <-deadline:
			t.Fatalf("stalled stream never recovered (%d audio requests), state %+v", reqs.Load(), p.State())
		}
	}
}
