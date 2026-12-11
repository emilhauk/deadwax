package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type Player struct {
	c        *Client
	conn     net.Conn
	onChange func(PlayerState)

	mu      sync.Mutex
	queue   []Track
	pos     int
	entries map[int]int
	playing bool
	paused  bool

	reqMu   sync.Mutex
	reqID   int
	pending map[int]chan mpvReply
}

var stallTimeout = 8 * time.Second

type mpvReply struct {
	Error string          `json:"error"`
	Data  json.RawMessage `json:"data"`
}

func newPlayer(c *Client, onChange func(PlayerState), mpvArgs ...string) (*Player, error) {
	sock := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), fmt.Sprintf("deadwax-mpv-%d.sock", os.Getpid()))
	os.Remove(sock)
	cmd := exec.Command("mpv", append([]string{"--idle=yes", "--no-video", "--no-terminal", "--no-config",
		"--gapless-audio=weak", "--prefetch-playlist=yes", "--audio-client-name=" + appName, "--title=${media-title}",
		"--input-ipc-server=" + sock}, mpvArgs...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start mpv: %w", err)
	}
	go func() { cmd.Wait(); log.Fatal("mpv exited") }()

	var conn net.Conn
	var err error
	for range 50 {
		if conn, err = net.Dial("unix", sock); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return nil, fmt.Errorf("connect to mpv: %w", err)
	}
	p := &Player{c: c, conn: conn, onChange: onChange, entries: map[int]int{}, pending: map[int]chan mpvReply{}}
	go p.read()
	p.cmd("observe_property", 1, "pause")
	go p.watchStalls()
	return p, nil
}

func (p *Player) cmd(args ...any) (json.RawMessage, error) {
	p.reqMu.Lock()
	p.reqID++
	id := p.reqID
	ch := make(chan mpvReply, 1)
	p.pending[id] = ch
	b, _ := json.Marshal(map[string]any{"command": args, "request_id": id})
	_, err := p.conn.Write(append(b, '\n'))
	p.reqMu.Unlock()
	if err != nil {
		return nil, err
	}
	r := <-ch
	if r.Error != "success" {
		return nil, fmt.Errorf("mpv %v: %s", args[0], r.Error)
	}
	return r.Data, nil
}

func (p *Player) read() {
	sc := bufio.NewScanner(p.conn)
	for sc.Scan() {
		var m struct {
			Error     string          `json:"error"`
			RequestID int             `json:"request_id"`
			Event     string          `json:"event"`
			Name      string          `json:"name"`
			EntryID   int             `json:"playlist_entry_id"`
			Reason    string          `json:"reason"`
			Value     json.RawMessage `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Event == "" {
			p.reqMu.Lock()
			if ch, ok := p.pending[m.RequestID]; ok {
				ch <- mpvReply{Error: m.Error, Data: m.Value}
				delete(p.pending, m.RequestID)
			}
			p.reqMu.Unlock()
			continue
		}
		go p.event(m.Event, m.Name, m.EntryID, m.Reason, m.Value)
	}
	log.Fatal("lost mpv ipc connection")
}

func (p *Player) event(ev, name string, entry int, reason string, data json.RawMessage) {
	switch ev {
	case "start-file":
		var i int
		var ok bool
		for range 20 {
			p.mu.Lock()
			if i, ok = p.entries[entry]; ok {
				p.pos, p.playing = i, true
			}
			p.mu.Unlock()
			if ok {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if ok {
			if t := p.State().Track; t != nil {
				p.cmd("set_property", "force-media-title", t.Title+" — "+t.ArtistName())
			}
			p.cmd("playlist-clear")
			p.appendNext(i)
			p.onChange(p.State())
		}
	case "end-file":
		p.mu.Lock()
		i, ok := p.entries[entry]
		last := ok && i == len(p.queue)-1
		p.mu.Unlock()
		if reason == "error" && ok {
			log.Printf("track %d failed, skipping", i)
			if !last {
				p.Jump(i + 1)
			}
		}
	case "idle":
		p.mu.Lock()
		p.playing = false
		p.mu.Unlock()
		p.onChange(p.State())
	case "property-change":
		if name == "pause" {
			p.mu.Lock()
			json.Unmarshal(data, &p.paused)
			p.mu.Unlock()
			p.onChange(p.State())
		}
	}
}

// mpv waits forever on a stream whose connection went dead (e.g. after a
// network change), so a track that stops advancing is reloaded where it was.
// ponytail: a load or rebuffer slower than stallTimeout gets restarted too; check demuxer-cache-time for progress if slow links suffer.
func (p *Player) watchStalls() {
	track, last := -1, time.Duration(0)
	for range time.Tick(stallTimeout) {
		p.mu.Lock()
		i, active := p.pos, p.playing && !p.paused
		p.mu.Unlock()
		pos, opened := p.position()
		switch {
		case !active:
			track = -1
		case i != track:
			track, last = i, pos
		case opened && pos != last:
			last = pos
		default:
			log.Printf("track %d stalled at %v, reloading", i, last)
			http.DefaultTransport.(*http.Transport).CloseIdleConnections()
			if err := p.load(i, "replace", last); err != nil {
				log.Printf("reload: %v", err)
			}
		}
	}
}

func (p *Player) load(i int, mode string, start time.Duration) error {
	p.mu.Lock()
	t := p.queue[i]
	p.mu.Unlock()
	u, err := p.c.StreamURL(t.ID)
	if err != nil {
		return err
	}
	args := []any{"loadfile", u, mode}
	if start > 0 {
		args = append(args, -1, fmt.Sprintf("start=%f", start.Seconds()))
	}
	d, err := p.cmd(args...)
	if err != nil {
		return err
	}
	var r struct {
		ID int `json:"playlist_entry_id"`
	}
	json.Unmarshal(d, &r)
	p.mu.Lock()
	p.entries[r.ID] = i
	p.mu.Unlock()
	return nil
}

func (p *Player) appendNext(i int) {
	p.mu.Lock()
	n := len(p.queue)
	p.mu.Unlock()
	if i+1 < n {
		if err := p.load(i+1, "append", 0); err != nil {
			log.Printf("preload: %v", err)
		}
	}
}

func (p *Player) PlayURI(uri string) error {
	ts, start, err := p.c.Tracks(uri)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.queue, p.entries = ts, map[int]int{}
	p.mu.Unlock()
	return p.Jump(start)
}

func (p *Player) Jump(i int) error {
	p.mu.Lock()
	ok := i >= 0 && i < len(p.queue)
	p.mu.Unlock()
	if !ok {
		return nil
	}
	if err := p.load(i, "replace", 0); err != nil {
		return err
	}
	_, err := p.cmd("set_property", "pause", false)
	return err
}

func (p *Player) Next() error { return p.Jump(p.Pos() + 1) }

func (p *Player) Prev() error {
	if p.Position() > 3*time.Second {
		return p.Seek(0)
	}
	return p.Jump(p.Pos() - 1)
}

func (p *Player) SetPaused(v bool) error {
	p.mu.Lock()
	idle := !p.playing
	p.mu.Unlock()
	if idle && !v {
		return p.Jump(p.Pos())
	}
	_, err := p.cmd("set_property", "pause", v)
	return err
}

func (p *Player) Toggle() error { return p.SetPaused(!p.State().Paused) }

func (p *Player) Stop() error {
	_, err := p.cmd("stop")
	return err
}

func (p *Player) SetVolume(v float64) error {
	_, err := p.cmd("set_property", "volume", 100*min(max(v, 0), 1))
	return err
}

func (p *Player) Seek(to time.Duration) error {
	_, err := p.cmd("seek", to.Seconds(), "absolute")
	return err
}

func (p *Player) Position() time.Duration {
	d, _ := p.position()
	return d
}

func (p *Player) position() (time.Duration, bool) {
	d, err := p.cmd("get_property", "time-pos")
	var s float64
	if err != nil || json.Unmarshal(d, &s) != nil {
		return 0, false
	}
	return time.Duration(s * float64(time.Second)), true
}

func (p *Player) Pos() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pos
}

type PlayerState struct {
	Track   *Track
	Playing bool
	Paused  bool
	HasNext bool
	HasPrev bool
}

func (p *Player) State() PlayerState {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := PlayerState{Playing: p.playing, Paused: p.paused, HasPrev: p.pos > 0, HasNext: p.pos+1 < len(p.queue)}
	if p.pos < len(p.queue) {
		t := p.queue[p.pos]
		s.Track = &t
	}
	return s
}
