package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

const (
	busName     = "org.mpris.MediaPlayer2.deadwax"
	objPath     = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	rootIface   = "org.mpris.MediaPlayer2"
	playerIface = "org.mpris.MediaPlayer2.Player"
)

type mprisRoot struct{}

func (mprisRoot) Raise() *dbus.Error {
	exe, _ := os.Executable()
	exec.Command(exe).Start()
	return nil
}

func (mprisRoot) Quit() *dbus.Error {
	go func() { time.Sleep(100 * time.Millisecond); os.Exit(0) }()
	return nil
}

type mprisPlayer struct {
	p     *Player
	conn  *dbus.Conn
	props *prop.Properties
}

func dbusErr(err error) *dbus.Error {
	if err == nil {
		return nil
	}
	return dbus.MakeFailedError(err)
}

func (m mprisPlayer) Next() *dbus.Error      { return dbusErr(m.p.Next()) }
func (m mprisPlayer) Previous() *dbus.Error  { return dbusErr(m.p.Prev()) }
func (m mprisPlayer) Pause() *dbus.Error     { return dbusErr(m.p.SetPaused(true)) }
func (m mprisPlayer) Play() *dbus.Error      { return dbusErr(m.p.SetPaused(false)) }
func (m mprisPlayer) PlayPause() *dbus.Error { return dbusErr(m.p.Toggle()) }
func (m mprisPlayer) Stop() *dbus.Error      { return dbusErr(m.p.Stop()) }

func (m mprisPlayer) OpenUri(uri string) *dbus.Error {
	return dbusErr(m.p.PlayURI(uri))
}

func (m mprisPlayer) SeekBy(offsetUs int64) *dbus.Error {
	to := m.p.Position() + time.Duration(offsetUs)*time.Microsecond
	return m.SetPosition("", int64(max(to, 0)/time.Microsecond))
}

func (m mprisPlayer) SetPosition(_ dbus.ObjectPath, posUs int64) *dbus.Error {
	if err := m.p.Seek(time.Duration(posUs) * time.Microsecond); err != nil {
		return dbusErr(err)
	}
	m.props.SetMust(playerIface, "Position", posUs)
	m.conn.Emit(objPath, playerIface+".Seeked", posUs)
	return nil
}

func trackPath(t *Track) dbus.ObjectPath {
	if t == nil {
		return "/org/mpris/MediaPlayer2/TrackList/NoTrack"
	}
	return dbus.ObjectPath(fmt.Sprintf("/org/qobuz/track/%d", t.ID))
}

func metadata(t *Track) map[string]dbus.Variant {
	md := map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(trackPath(t))}
	if t == nil {
		return md
	}
	md["mpris:length"] = dbus.MakeVariant(int64(t.Duration) * 1e6)
	md["xesam:title"] = dbus.MakeVariant(t.Title)
	md["xesam:artist"] = dbus.MakeVariant([]string{t.ArtistName()})
	md["xesam:url"] = dbus.MakeVariant(fmt.Sprintf("qobuz://track/%d", t.ID))
	if t.Performer != nil {
		md["qobuz:artistId"] = dbus.MakeVariant(t.Performer.ID)
	}
	if t.Album != nil {
		md["xesam:album"] = dbus.MakeVariant(t.Album.Title)
		md["xesam:albumArtist"] = dbus.MakeVariant([]string{t.Album.Artist.Name})
		md["mpris:artUrl"] = dbus.MakeVariant(t.Album.Image.Large)
		md["qobuz:albumId"] = dbus.MakeVariant(t.Album.ID)
	}
	return md
}

func status(s PlayerState) string {
	switch {
	case !s.Playing:
		return "Stopped"
	case s.Paused:
		return "Paused"
	}
	return "Playing"
}

func runDaemon() error {
	c, err := newClient()
	if err != nil {
		return err
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	if daemonRunning(conn) {
		return fmt.Errorf("%s is already running", busName)
	}

	var props *prop.Properties
	update := func(PlayerState) {}
	p, err := newPlayer(c, func(s PlayerState) { update(s) })
	if err != nil {
		return err
	}

	ro := func(v any) *prop.Prop { return &prop.Prop{Value: v, Emit: prop.EmitTrue} }
	props, err = prop.Export(conn, objPath, prop.Map{
		rootIface: {
			"CanQuit":             ro(true),
			"CanRaise":            ro(true),
			"HasTrackList":        ro(false),
			"Identity":            ro(appName),
			"DesktopEntry":        ro("deadwax"),
			"SupportedUriSchemes": ro([]string{"qobuz"}),
			"SupportedMimeTypes":  ro([]string{}),
		},
		playerIface: {
			"PlaybackStatus": ro("Stopped"),
			"Rate":           ro(1.0),
			"MinimumRate":    ro(1.0),
			"MaximumRate":    ro(1.0),
			"Volume": {Value: 1.0, Writable: true, Emit: prop.EmitTrue, Callback: func(c *prop.Change) *dbus.Error {
				v, _ := c.Value.(float64)
				return dbusErr(p.SetVolume(v))
			}},
			"Metadata":      ro(metadata(nil)),
			"Position":      {Value: int64(0), Emit: prop.EmitFalse},
			"CanGoNext":     ro(false),
			"CanGoPrevious": ro(false),
			"CanPlay":       ro(true),
			"CanPause":      ro(true),
			"CanSeek":       ro(true),
			"CanControl":    ro(true),
		},
	})
	if err != nil {
		return err
	}
	update = func(s PlayerState) {
		props.SetMust(playerIface, "PlaybackStatus", status(s))
		props.SetMust(playerIface, "Metadata", metadata(s.Track))
		props.SetMust(playerIface, "CanGoNext", s.HasNext)
		props.SetMust(playerIface, "CanGoPrevious", s.HasPrev)
	}
	conn.Export(mprisRoot{}, objPath, rootIface)
	conn.ExportWithMap(mprisPlayer{p: p, conn: conn, props: props}, map[string]string{"SeekBy": "Seek"}, objPath, playerIface)

	reply, err := conn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("%s is already running", busName)
	}

	go func() {
		if err := syncLauncher(c); err != nil {
			log.Printf("launcher sync: %v", err)
		}
	}()

	for range time.Tick(250 * time.Millisecond) {
		if s := p.State(); s.Playing && !s.Paused {
			props.SetMust(playerIface, "Position", int64(p.Position()/time.Microsecond))
		}
	}
	return nil
}

var (
	busMu   sync.Mutex
	busConn *dbus.Conn
)

func bus() (*dbus.Conn, error) {
	busMu.Lock()
	defer busMu.Unlock()
	if busConn != nil {
		return busConn, nil
	}
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	busConn = c
	return c, nil
}

func player() (dbus.BusObject, error) {
	conn, err := bus()
	if err != nil {
		return nil, err
	}
	return conn.Object(busName, objPath), nil
}

func daemonRunning(conn *dbus.Conn) bool {
	var has bool
	conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, busName).Store(&has)
	return has
}

func ensureDaemon() error {
	conn, err := bus()
	if err != nil {
		return err
	}
	if daemonRunning(conn) {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := exec.Command(exe, "daemon").Start(); err != nil {
		return fmt.Errorf("start player daemon: %w", err)
	}
	for range 100 {
		if daemonRunning(conn) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("player daemon did not start (run `deadwax daemon` to see why)")
}

func playURI(uri string) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	o, err := player()
	if err != nil {
		return err
	}
	return o.Call(playerIface+".OpenUri", 0, uri).Err
}
