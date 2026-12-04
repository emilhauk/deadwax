package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
)

const style = `
#root { background: #121212; }
* { color: #f2f2f2; font-size: 11pt; }
QLineEdit {
	background: #242424; border: 1px solid #2a2a2a;
	border-radius: 20px; padding: 9px 16px; font-size: 13pt;
	selection-background-color: #33ccff;
}
QLineEdit:focus { border: 1px solid rgba(51,204,255,0.55); }
#title { font-size: 20pt; font-weight: 600; }
#sub, #npArtist { color: #a7a7a7; }
#notice { color: #6a6a6a; font-size: 9pt; }
#npBig { font-size: 24pt; font-weight: 700; }
#npLinks { font-size: 13pt; }
#quality { color: #33ccff; font-size: 9pt; font-weight: 600; }
#section { color: #a7a7a7; font-size: 9pt; font-weight: 700; }
#lyric { font-size: 22pt; font-weight: 700; }
#npToggle:checked { color: #33ccff; }
#tab { font-size: 11pt; font-weight: 600; color: #a7a7a7; background: #242424; padding: 6px 16px; }
#tab:checked { color: #121212; background: #f2f2f2; }
QScrollArea, QScrollArea > QWidget, QScrollArea > QWidget > QWidget { background: transparent; border: none; }
#npTitle { font-weight: 600; }
QListWidget { background: transparent; border: none; outline: none; }
QListWidget::item { border-radius: 10px; padding: 6px; }
QListWidget::item:hover { background: #1f1f1f; }
QListWidget::item:selected { background: rgba(51,204,255,0.16); color: #ffffff; }
QPushButton {
	background: transparent; border: none; border-radius: 16px;
	padding: 6px 10px; font-size: 14pt;
}
QPushButton:hover { background: rgba(255,255,255,0.08); }
#play, #playAll {
	background: qlineargradient(x1:0, y1:0, x2:1, y2:1, stop:0 #33ccff, stop:1 #00ff99);
	color: #0b0d12; font-weight: 700;
}
#playAll { font-size: 11pt; padding: 6px 16px; }
#bar { background: #181818; border: 1px solid #242424; border-radius: 14px; }
QSlider::groove:horizontal { height: 4px; background: rgba(255,255,255,0.10); border-radius: 2px; }
QSlider::sub-page:horizontal {
	background: qlineargradient(x1:0, y1:0, x2:1, y2:0, stop:0 #33ccff, stop:1 #00ff99);
	border-radius: 2px;
}
QSlider::handle:horizontal { width: 12px; margin: -4px 0; border-radius: 6px; background: #ffffff; }
QScrollBar:vertical { width: 6px; background: transparent; }
QScrollBar::handle:vertical { background: rgba(255,255,255,0.15); border-radius: 3px; min-height: 30px; }
QScrollBar::add-line, QScrollBar::sub-line, QScrollBar::add-page, QScrollBar::sub-page { height: 0; background: none; }
`

const payloadRole = int(qt.UserRole)

type gui struct {
	c       *Client
	list    *qt.QListWidget
	title   *qt.QLabel
	sub     *qt.QLabel
	back    *qt.QPushButton
	playAll *qt.QPushButton
	search  *qt.QLineEdit

	stack *qt.QStackedWidget
	view  npView

	gen     int
	viewURI string
	history []func()

	np struct {
		cover                *qt.QLabel
		title, artist, times *qt.QLabel
		play                 *qt.QPushButton
		seek                 *qt.QSlider
		toggle               *qt.QPushButton
		coverURL, albumID    string
		trackID              dbus.ObjectPath
		posUs                int64
		posAt, seekAt        time.Time
		playing              bool
	}
}

var (
	coverMu    sync.Mutex
	coverCache = map[string][]byte{}
	coverSem   = make(chan struct{}, 8)
)

func fetchCover(u string) []byte {
	coverMu.Lock()
	b, ok := coverCache[u]
	coverMu.Unlock()
	if ok {
		return b
	}
	coverSem <- struct{}{}
	defer func() { <-coverSem }()
	res, err := http.Get(u)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	b, _ = io.ReadAll(res.Body)
	coverMu.Lock()
	coverCache[u] = b
	coverMu.Unlock()
	return b
}

func pixmap(b []byte, size int) *qt.QPixmap {
	p := qt.NewQPixmap()
	if len(b) == 0 || !p.LoadFromData4(b, "") {
		return nil
	}
	return p.Scaled3(size, size, qt.KeepAspectRatioByExpanding, qt.SmoothTransformation)
}

func runGUI() {
	qt.NewQApplication(os.Args)
	qt.QCoreApplication_SetApplicationName(appName)
	qt.QGuiApplication_SetDesktopFileName("deadwax")

	g := &gui{}
	win := qt.NewQWidget2()
	win.SetObjectName(*qt.NewQAnyStringView3("root"))
	win.SetWindowTitle(appName)
	win.SetStyleSheet(style)
	win.Resize(1100, 760)

	root := qt.NewQVBoxLayout(win)
	root.SetContentsMargins(22, 20, 22, 18)
	root.SetSpacing(14)

	top := qt.NewQHBoxLayout2()
	g.back = qt.NewQPushButton3("←")
	g.back.SetFocusPolicy(qt.NoFocus)
	g.back.OnClicked(g.goBack)
	g.search = qt.NewQLineEdit2()
	g.search.SetPlaceholderText("Search artists, albums, tracks")
	top.AddWidget(g.back.QWidget)
	top.AddWidget2(g.search.QWidget, 1)
	root.AddLayout(top.QLayout)

	browse := qt.NewQWidget2()
	page := qt.NewQVBoxLayout(browse)
	page.SetContentsMargins(0, 0, 0, 0)
	page.SetSpacing(14)
	head := qt.NewQHBoxLayout2()
	titles := qt.NewQVBoxLayout2()
	titles.SetSpacing(2)
	g.title = qt.NewQLabel2()
	g.title.SetObjectName(*qt.NewQAnyStringView3("title"))
	g.sub = qt.NewQLabel2()
	g.sub.SetObjectName(*qt.NewQAnyStringView3("sub"))
	titles.AddWidget(g.title.QWidget)
	titles.AddWidget(g.sub.QWidget)
	g.playAll = qt.NewQPushButton3("▶  Play")
	g.playAll.SetObjectName(*qt.NewQAnyStringView3("playAll"))
	g.playAll.SetFocusPolicy(qt.NoFocus)
	g.playAll.OnClicked(func() { g.play(g.viewURI) })
	head.AddLayout2(titles.QLayout, 1)
	head.AddWidget(g.playAll.QWidget)
	page.AddLayout(head.QLayout)

	g.list = qt.NewQListWidget2()
	g.list.SetFrameShape(qt.QFrame__NoFrame)
	g.list.SetVerticalScrollMode(qt.QAbstractItemView__ScrollPerPixel)
	g.list.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	g.list.SetResizeMode(qt.QListView__Adjust)
	g.list.SetMovement(qt.QListView__Static)
	g.list.SetTextElideMode(qt.ElideRight)
	g.list.OnItemActivated(func(it *qt.QListWidgetItem) { g.activate(it.Data(payloadRole).ToString()) })
	page.AddWidget2(g.list.QWidget, 1)

	g.stack = qt.NewQStackedWidget2()
	g.stack.AddWidget(browse)
	g.stack.AddWidget(g.nowPlayingPage())
	root.AddWidget2(g.stack.QWidget, 1)

	root.AddWidget(g.nowPlayingBar())
	notice := qt.NewQLabel3("This application uses the Qobuz API but is not certified by Qobuz.")
	notice.SetObjectName(*qt.NewQAnyStringView3("notice"))
	notice.SetAlignment(qt.AlignCenter)
	root.AddWidget(notice.QWidget)
	g.shortcuts(win)

	var err error
	if g.c, err = newClient(); err != nil {
		g.message("Not set up", err.Error())
	} else if g.c.cfg.Token == "" {
		g.message("Not signed in", "Run `deadwax login` in a terminal.")
	} else {
		g.navigate(g.showHome)
	}

	debounce := qt.NewQTimer()
	debounce.SetSingleShot(true)
	debounce.OnTimeout(func() {
		if q := strings.TrimSpace(g.search.Text()); q != "" && g.c != nil {
			g.navigate(func() { g.showSearch(q) })
		}
	})
	g.search.OnTextEdited(func(string) { debounce.Start(300) })

	win.Show()
	g.search.SetFocus()
	qt.QApplication_Exec()
}

func (g *gui) shortcuts(win *qt.QWidget) {
	on := func(key string, f func()) {
		qt.NewQShortcut2(qt.NewQKeySequence2(key), win.QObject).OnActivated(f)
	}
	on("Esc", g.goBack)
	on("Ctrl+F", func() { g.search.SetFocus(); g.search.SelectAll() })
	on("Ctrl+L", func() { g.search.SetFocus(); g.search.SelectAll() })
	on("Ctrl+Space", func() { g.mpris("PlayPause") })
	on("Ctrl+Right", func() { g.mpris("Next") })
	on("Ctrl+Left", func() { g.mpris("Previous") })
	on("Ctrl+N", func() { g.showNowPlaying(g.stack.CurrentIndex() == 0) })
	on("Down", func() {
		if g.search.HasFocus() {
			g.list.SetFocus()
			g.list.SetCurrentRow(0)
		}
	})
}

func (g *gui) navigate(view func()) {
	g.showNowPlaying(false)
	g.history = append(g.history, view)
	g.back.SetVisible(len(g.history) > 1)
	view()
}

func (g *gui) goBack() {
	if g.stack.CurrentIndex() == 1 {
		g.showNowPlaying(false)
		return
	}
	if len(g.history) < 2 {
		return
	}
	g.history = g.history[:len(g.history)-1]
	g.back.SetVisible(len(g.history) > 1)
	g.history[len(g.history)-1]()
}

func (g *gui) message(title, sub string) {
	g.gen++
	g.list.Clear()
	g.title.SetText(title)
	g.sub.SetText(sub)
	g.playAll.SetVisible(false)
}

func load[T any](g *gui, title string, fetch func() (T, error), render func(T)) {
	g.message(title, "Loading…")
	gen := g.gen
	go func() {
		v, err := fetch()
		mainthread.Start(func() {
			if gen != g.gen {
				return
			}
			if err != nil {
				g.sub.SetText(err.Error())
				return
			}
			g.sub.SetText("")
			render(v)
		})
	}()
}

func (g *gui) grid() {
	g.list.SetViewMode(qt.QListView__IconMode)
	g.list.SetIconSize(qt.NewQSize2(170, 170))
	g.list.SetGridSize(qt.NewQSize2(196, 236))
	g.list.SetWordWrap(true)
}

func (g *gui) rows() {
	g.list.SetViewMode(qt.QListView__ListMode)
	g.list.SetIconSize(qt.NewQSize2(44, 44))
	g.list.SetGridSize(qt.NewQSize())
	g.list.SetWordWrap(false)
}

func (g *gui) add(text, payload, cover string) {
	it := qt.NewQListWidgetItem7(text, g.list)
	it.SetData(payloadRole, qt.NewQVariant14(payload))
	if cover == "" {
		return
	}
	gen, size := g.gen, g.list.IconSize().Width()
	go func() {
		b := fetchCover(cover)
		mainthread.Start(func() {
			if gen != g.gen {
				return
			}
			if p := pixmap(b, size); p != nil {
				it.SetIcon(qt.NewQIcon2(p))
			}
		})
	}()
}

func (g *gui) header(text string) {
	it := qt.NewQListWidgetItem7(text, g.list)
	it.SetFlags(qt.NoItemFlags)
	f := it.Font()
	f.SetBold(true)
	it.SetFont(f)
}

func (g *gui) showHome() {
	type home struct {
		fav Favorites
		pls []Playlist
	}
	load(g, "Library", func() (h home, err error) {
		if h.fav, err = g.c.Favorites(); err == nil {
			h.pls, err = g.c.Playlists()
		}
		return
	}, func(h home) {
		g.grid()
		for _, p := range h.pls {
			cover := ""
			if len(p.Images) > 0 {
				cover = p.Images[0]
			}
			g.add(p.Name+"\nPlaylist", fmt.Sprint("playlist:", p.ID), cover)
		}
		for _, a := range h.fav.Albums.Items {
			g.add(a.Title+"\n"+a.Artist.Name, "album:"+a.ID, a.Image.Small)
		}
		g.sub.SetText(fmt.Sprintf("%d playlists · %d albums", len(h.pls), len(h.fav.Albums.Items)))
	})
}

func (g *gui) showSearch(q string) {
	load(g, "“"+q+"”", func() (SearchResult, error) { return g.c.Search(q) }, func(r SearchResult) {
		g.rows()
		if len(r.Artists.Items) > 0 {
			g.header("Artists")
			for _, a := range r.Artists.Items {
				cover := ""
				if a.Image != nil {
					cover = a.Image.Small
				}
				g.add(a.Name, fmt.Sprint("artist:", a.ID), cover)
			}
		}
		if len(r.Albums.Items) > 0 {
			g.header("Albums")
			for _, a := range r.Albums.Items {
				g.add(a.Title+"  ·  "+a.Artist.Name, "album:"+a.ID, a.Image.Thumbnail)
			}
		}
		if len(r.Tracks.Items) > 0 {
			g.header("Tracks")
			for _, t := range r.Tracks.Items {
				cover := ""
				if t.Album != nil {
					cover = t.Album.Image.Thumbnail
				}
				g.add(t.Title+"  ·  "+t.ArtistName(), fmt.Sprint("play:qobuz://track/", t.ID), cover)
			}
		}
		if len(r.Playlists.Items) > 0 {
			g.header("Playlists")
			for _, p := range r.Playlists.Items {
				g.add(p.Name, fmt.Sprint("playlist:", p.ID), "")
			}
		}
	})
}

func duration(s int) string { return fmt.Sprintf("%d:%02d", s/60, s%60) }

func (g *gui) trackRows(uri string, ts []Track) {
	g.rows()
	g.viewURI = uri
	g.playAll.SetVisible(true)
	for i, t := range ts {
		g.add(fmt.Sprintf("%2d   %s  ·  %s   %s", i+1, t.Title, t.ArtistName(), duration(t.Duration)),
			fmt.Sprintf("play:%s?start=%d", uri, t.ID), "")
	}
}

func (g *gui) showAlbum(id string) {
	load(g, "Album", func() (Album, error) { return g.c.Album(id) }, func(a Album) {
		g.title.SetText(a.Title)
		g.sub.SetText(a.Artist.Name)
		g.trackRows("qobuz://album/"+id, a.Tracks.Items)
	})
}

func (g *gui) showPlaylist(id string) {
	load(g, "Playlist", func() (Playlist, error) { return g.c.Playlist(id) }, func(p Playlist) {
		g.title.SetText(p.Name)
		g.trackRows("qobuz://playlist/"+id, p.Tracks.Items)
	})
}

func (g *gui) showArtist(id string) {
	load(g, "Artist", func() (Artist, error) { return g.c.Artist(id) }, func(a Artist) {
		g.title.SetText(a.Name)
		g.viewURI = "qobuz://artist/" + id
		g.playAll.SetVisible(a.Tracks != nil && len(a.Tracks.Items) > 0)
		g.grid()
		if a.Albums != nil {
			for _, al := range a.Albums.Items {
				g.add(al.Title, "album:"+al.ID, al.Image.Small)
			}
		}
	})
}

func (g *gui) activate(payload string) {
	kind, arg, _ := strings.Cut(payload, ":")
	switch kind {
	case "album":
		g.navigate(func() { g.showAlbum(arg) })
	case "artist":
		g.navigate(func() { g.showArtist(arg) })
	case "playlist":
		g.navigate(func() { g.showPlaylist(arg) })
	case "play":
		g.play(arg)
	}
}

func (g *gui) play(uri string) {
	go func() {
		if err := playURI(uri); err != nil {
			mainthread.Start(func() { g.sub.SetText(err.Error()) })
		}
	}()
}

func (g *gui) mpris(method string, args ...any) {
	go func() {
		if o, err := player(); err == nil {
			o.Call(playerIface+"."+method, 0, args...)
		}
	}()
}

func (g *gui) nowPlayingBar() *qt.QWidget {
	bar := qt.NewQWidget2()
	bar.SetObjectName(*qt.NewQAnyStringView3("bar"))
	bar.SetAttribute(qt.WA_StyledBackground)
	l := qt.NewQHBoxLayout(bar)
	l.SetContentsMargins(12, 10, 16, 10)
	l.SetSpacing(14)

	np := &g.np
	np.cover = qt.NewQLabel2()
	np.cover.SetFixedSize2(52, 52)
	np.cover.SetCursor(qt.NewQCursor2(qt.PointingHandCursor))
	np.cover.OnMousePressEvent(func(func(*qt.QMouseEvent), *qt.QMouseEvent) { g.showNowPlaying(g.stack.CurrentIndex() == 0) })
	np.title, np.artist, np.times = qt.NewQLabel3("Nothing playing"), qt.NewQLabel2(), qt.NewQLabel2()
	np.title.SetObjectName(*qt.NewQAnyStringView3("npTitle"))
	np.artist.SetObjectName(*qt.NewQAnyStringView3("npArtist"))
	np.times.SetObjectName(*qt.NewQAnyStringView3("npArtist"))
	text := qt.NewQVBoxLayout2()
	text.SetSpacing(2)
	text.AddWidget(np.title.QWidget)
	text.AddWidget(np.artist.QWidget)

	btn := func(label, method string) *qt.QPushButton {
		b := qt.NewQPushButton3(label)
		b.SetFocusPolicy(qt.NoFocus)
		b.OnClicked(func() { g.mpris(method) })
		return b
	}
	prev, next := btn("⏮", "Previous"), btn("⏭", "Next")
	np.play = btn("▶", "PlayPause")
	np.play.SetObjectName(*qt.NewQAnyStringView3("play"))
	np.play.SetFixedSize2(40, 40)

	np.seek = qt.NewQSlider3(qt.Horizontal)
	np.seek.SetFocusPolicy(qt.NoFocus)
	np.seek.OnSliderReleased(func() {
		g.seekTo(time.Duration(np.seek.Value()) * time.Second)
	})

	l.AddWidget(np.cover.QWidget)
	l.AddLayout2(text.QLayout, 2)
	l.AddWidget(prev.QWidget)
	l.AddWidget(np.play.QWidget)
	l.AddWidget(next.QWidget)
	l.AddWidget2(np.seek.QWidget, 3)
	l.AddWidget(np.times.QWidget)

	np.toggle = qt.NewQPushButton3("♫")
	np.toggle.SetObjectName(*qt.NewQAnyStringView3("npToggle"))
	np.toggle.SetToolTip("Now playing and lyrics (Ctrl+N)")
	np.toggle.SetCheckable(true)
	np.toggle.SetFocusPolicy(qt.NoFocus)
	np.toggle.OnClicked(func() { g.showNowPlaying(g.stack.CurrentIndex() == 0) })
	l.AddWidget(np.toggle.QWidget)

	np.title.OnLinkActivated(func(string) {
		if id := np.albumID; id != "" {
			g.navigate(func() { g.showAlbum(id) })
		}
	})

	t := qt.NewQTimer()
	t.OnTimeout(g.pollPlayer)
	t.Start(1000)
	go func() {
		conn, err := bus()
		if err != nil {
			return
		}
		conn.AddMatchSignal(dbus.WithMatchSender(busName), dbus.WithMatchObjectPath(objPath),
			dbus.WithMatchInterface("org.freedesktop.DBus.Properties"))
		changed := make(chan *dbus.Signal, 16)
		conn.Signal(changed)
		for range changed {
			g.pollPlayer()
		}
	}()
	return bar
}

func (g *gui) pollPlayer() {
	go func() {
		conn, err := bus()
		if err != nil {
			return
		}
		var props map[string]dbus.Variant
		if conn.Object(busName, objPath).Call("org.freedesktop.DBus.Properties.GetAll", dbus.FlagNoAutoStart, playerIface).Store(&props) != nil {
			return
		}
		mainthread.Start(func() { g.renderPlayer(props) })
	}()
}

func (g *gui) renderPlayer(props map[string]dbus.Variant) {
	np := &g.np
	var md map[string]dbus.Variant
	props["Metadata"].Store(&md)
	str := func(k string) string { s, _ := md[k].Value().(string); return s }
	artists, _ := md["xesam:artist"].Value().([]string)
	length, _ := md["mpris:length"].Value().(int64)
	pos, _ := props["Position"].Value().(int64)
	status, _ := props["PlaybackStatus"].Value().(string)
	prev := np.trackID
	np.trackID, _ = md["mpris:trackid"].Value().(dbus.ObjectPath)
	np.albumID = str("qobuz:albumId")

	playing := status == "Playing"
	if d := g.position() - time.Duration(pos)*time.Microsecond; playing != np.playing || time.Since(np.seekAt) > 1500*time.Millisecond && (d > 400*time.Millisecond || d < -400*time.Millisecond) {
		np.posUs, np.posAt = pos, time.Now()
	}
	np.playing = playing
	if id, ok := strings.CutPrefix(string(np.trackID), "/org/qobuz/track/"); ok && np.trackID != prev {
		g.loadTrack(id)
	}

	if status == "Stopped" {
		np.title.SetText("Nothing playing")
		np.artist.SetText("")
		np.times.SetText("")
		np.seek.SetValue(0)
		np.play.SetText("▶")
		return
	}
	np.title.SetText(`<a href="#" style="color:#e6e8ee; text-decoration:none">` + html.EscapeString(str("xesam:title")) + `</a>`)
	np.artist.SetText(strings.Join(artists, ", ") + "  ·  " + str("xesam:album"))
	np.play.SetText(map[bool]string{true: "⏸", false: "▶"}[status == "Playing"])
	np.seek.SetMaximum(int(length / 1e6))
	if !np.seek.IsSliderDown() {
		np.seek.SetValue(int(pos / 1e6))
	}
	np.times.SetText(duration(int(pos/1e6)) + " / " + duration(int(length/1e6)))

	if art := str("mpris:artUrl"); art != np.coverURL {
		np.coverURL = art
		go func() {
			b := fetchCover(art)
			mainthread.Start(func() {
				if p := pixmap(b, 52); p != nil && art == np.coverURL {
					np.cover.SetPixmap(p)
				}
			})
		}()
	}
}

func (g *gui) position() time.Duration {
	d := time.Duration(g.np.posUs) * time.Microsecond
	if g.np.playing {
		d += time.Since(g.np.posAt)
	}
	return d
}
