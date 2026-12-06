package main

import (
	"cmp"
	"fmt"
	"html"
	"log"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
)

const tipStyle = `QToolTip { background: #242424; color: #f2f2f2; border: 1px solid #3a3a3a; padding: 4px 8px; }`

const style = tipStyle + `
#root { background: #121212; }
* { color: #f2f2f2; font-size: 11pt; }
QLineEdit {
	background: #242424; border: 1px solid #2a2a2a;
	border-radius: 20px; padding: 9px 16px; font-size: 13pt;
	selection-background-color: #33ccff;
}
QLineEdit:focus { border: 1px solid rgba(51,204,255,0.55); }
#title { font-size: 26pt; font-weight: 700; }
#browse { border-radius: 14px; }
#sub, #npArtist { color: #a7a7a7; }
#notice { color: #6a6a6a; font-size: 9pt; }
#mono { font-family: monospace; font-size: 9pt; }
QPlainTextEdit { background: #181818; border-radius: 10px; padding: 8px; selection-background-color: #33ccff; }
QSplitter::handle { background: transparent; width: 10px; }
#npBig { font-size: 24pt; font-weight: 700; }
#npLinks { font-size: 13pt; }
#quality { color: #33ccff; font-size: 9pt; font-weight: 600; }
#section { color: #a7a7a7; font-size: 9pt; font-weight: 700; }
#lyric { font-size: 22pt; font-weight: 700; }
#profile { background: #242424; border-radius: 21px; font-size: 12pt; font-weight: 700; }
#profile:hover { background: #2e2e2e; }
QMenu { background: #1c1c1c; border: 1px solid #2a2a2a; border-radius: 10px; padding: 6px; }
QMenu::item { padding: 7px 22px; border-radius: 6px; }
QMenu::item:selected { background: rgba(51,204,255,0.16); }
QMenu::item:disabled { color: #6a6a6a; }
QMenu::separator { height: 1px; background: #2a2a2a; margin: 5px 8px; }
#tab { font-size: 11pt; font-weight: 600; color: #a7a7a7; background: #242424; padding: 6px 16px; }
#tab:checked { color: #121212; background: #f2f2f2; }
QScrollArea, QScrollArea > QWidget, QScrollArea > QWidget > QWidget { background: transparent; border: none; }
#npTitle { font-weight: 600; }
QListWidget { background: transparent; border: none; outline: none; }
QListWidget::item { border-radius: 10px; padding: 6px; }
#shelf::item { padding: 10px 6px 6px 6px; }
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
QScrollBar:horizontal { height: 6px; background: transparent; }
QScrollBar::handle { background: rgba(255,255,255,0.15); border-radius: 3px; min-height: 30px; min-width: 30px; }
QScrollBar::add-line, QScrollBar::sub-line, QScrollBar::add-page, QScrollBar::sub-page { height: 0; width: 0; background: none; }
`

const (
	payloadRole = int(qt.UserRole)
	heroSize    = 230
)

type gui struct {
	c       *Client
	win     *qt.QWidget
	profile *qt.QPushButton
	fav     *qt.QPushButton
	share   *qt.QPushButton
	favKey  string
	favs    map[string]bool
	pls     []Playlist
	me      User
	browse  *qt.QWidget
	content *qt.QVBoxLayout
	sects   []*sect
	art     *qt.QLabel
	logo    *qt.QLabel
	title   *qt.QLabel
	sub     *qt.QLabel
	body    *qt.QLabel
	more    string
	back    *qt.QPushButton
	playAll *qt.QPushButton
	search  *qt.QLineEdit

	stack *qt.QStackedWidget
	net   *qt.QWidget
	view  npView

	gen     int
	viewURI string
	history []func()

	np struct {
		cover                *qt.QLabel
		title, artist, times *qt.QLabel
		play                 *qt.QPushButton
		playIcon, pauseIcon  *qt.QIcon
		bar                  *qt.QWidget
		lengthUs             int64
		toggle, fav          *qt.QPushButton
		volume               *qt.QSlider
		favKey               string
		coverURL, albumID    string
		artistLink           string
		artistText           string
		trackID              dbus.ObjectPath
		posUs                int64
		posAt, seekAt        time.Time
		playing              bool
	}
}

var coverSem = make(chan struct{}, 8)

func fetchCover(u string) []byte {
	b, _ := cached("img", u, 0, func() ([]byte, error) {
		coverSem <- struct{}{}
		defer func() { <-coverSem }()
		return fetchURL(u)
	})
	return b
}

func pixmap(b []byte, w, h int) *qt.QPixmap {
	p := qt.NewQPixmap()
	if len(b) == 0 || !p.LoadFromData4(b, "") {
		return nil
	}
	p = p.Scaled3(w, h, qt.KeepAspectRatioByExpanding, qt.SmoothTransformation)
	return p.Copy((p.Width()-w)/2, (p.Height()-h)/2, w, h)
}

func runGUI() {
	qt.NewQApplication(os.Args).SetStyleSheet(tipStyle)
	go pruneCache()
	qt.QCoreApplication_SetApplicationName(appName)
	qt.QGuiApplication_SetDesktopFileName("deadwax")

	g := &gui{favs: map[string]bool{}}
	win := qt.NewQWidget2()
	g.win = win
	win.SetObjectName(*qt.NewQAnyStringView3("root"))
	win.SetWindowTitle(appName)
	win.SetStyleSheet(style)
	win.Resize(1100, 760)

	root := qt.NewQVBoxLayout(win)
	root.SetContentsMargins(22, 20, 22, 18)
	root.SetSpacing(14)

	top := qt.NewQHBoxLayout2()
	g.back = iconButton("back", iconLight, "")
	g.back.OnClicked(g.goBack)
	g.search = qt.NewQLineEdit2()
	g.search.SetPlaceholderText("Search artists, albums, tracks")
	top.AddWidget(g.back.QWidget)
	top.AddWidget2(g.search.QWidget, 1)
	g.profile = qt.NewQPushButton3("?")
	g.profile.SetObjectName(*qt.NewQAnyStringView3("profile"))
	g.profile.SetFixedSize2(42, 42)
	g.profile.SetFocusPolicy(qt.NoFocus)
	g.profile.SetToolTip("Account and settings")
	g.profile.OnClicked(g.profileMenu)
	top.AddWidget(g.profile.QWidget)
	root.AddLayout(top.QLayout)

	g.browse = qt.NewQWidget2()
	g.browse.SetObjectName(*qt.NewQAnyStringView3("browse"))
	g.browse.SetAttribute(qt.WA_StyledBackground)
	inner := qt.NewQWidget2()
	page := qt.NewQVBoxLayout(inner)
	page.SetContentsMargins(18, 18, 18, 18)
	page.SetSpacing(22)
	head := qt.NewQHBoxLayout2()
	head.SetSpacing(24)
	g.art = qt.NewQLabel2()
	g.art.SetFixedSize2(heroSize, heroSize)
	column := qt.NewQWidget2()
	column.SetMaximumWidth(860)
	titles := qt.NewQVBoxLayout(column)
	titles.SetContentsMargins(0, 0, 0, 0)
	titles.SetSpacing(8)
	g.title = newLabel("title", qt.PlainText)
	g.logo = qt.NewQLabel2()
	g.sub = newLabel("sub", qt.RichText)
	g.body = newLabel("", qt.RichText)
	for _, l := range []*qt.QLabel{g.sub, g.body} {
		l.OnLinkActivated(g.activate)
	}
	g.playAll = qt.NewQPushButton3("Play")
	g.playAll.SetIcon(newIcon("play", iconDark, ""))
	g.playAll.SetObjectName(*qt.NewQAnyStringView3("playAll"))
	g.playAll.SetFocusPolicy(qt.NoFocus)
	g.playAll.OnClicked(func() { g.play(g.viewURI) })
	titles.AddStretch()
	titles.AddWidget(g.title.QWidget)
	titles.AddWidget(g.logo.QWidget)
	titles.AddWidget(g.sub.QWidget)
	titles.AddWidget(g.body.QWidget)
	g.fav = iconButton("heart", iconDim, iconOn)
	g.fav.SetCheckable(true)
	g.fav.SetToolTip("Favorite")
	g.fav.OnClicked(func() { g.setFavorite(g.favKey, g.fav.IsChecked()) })
	actions := qt.NewQHBoxLayout2()
	actions.AddWidget(g.playAll.QWidget)
	actions.AddWidget(g.fav.QWidget)
	g.share = iconButton("share", iconLight, "")
	g.share.SetToolTip("Share")
	g.share.OnClicked(func() {
		m := qt.NewQMenu(g.win)
		defer m.DeleteLater()
		kind, id, _ := strings.Cut(g.favKey, ":")
		g.addShare(m, kind, id)
		m.ExecWithPos(qt.QCursor_Pos())
	})
	actions.AddWidget(g.share.QWidget)
	actions.AddStretch()
	titles.AddLayout(actions.QLayout)
	head.AddWidget(g.art.QWidget)
	head.AddWidget2(column, 1)
	head.AddStretch()
	page.AddLayout(head.QLayout)
	sections := qt.NewQWidget2()
	g.content = qt.NewQVBoxLayout(sections)
	g.content.SetContentsMargins(0, 0, 0, 0)
	g.content.SetSpacing(22)
	page.AddWidget(sections)
	page.AddStretchWithStretch(1)
	outer := qt.NewQVBoxLayout(g.browse)
	outer.SetContentsMargins(0, 0, 0, 0)
	outer.AddWidget(scrollArea(inner).QWidget)

	g.stack = qt.NewQStackedWidget2()
	g.stack.AddWidget(g.browse)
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
		g.refreshLibrary()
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
	on("F5", func() {
		if len(g.history) > 0 {
			dropCache("")
			g.refreshLibrary()
			g.history[len(g.history)-1]()
		}
	})
	on("Ctrl+F", func() { g.search.SetFocus(); g.search.SelectAll() })
	on("Ctrl+L", func() { g.search.SetFocus(); g.search.SelectAll() })
	on("Ctrl+Space", func() { g.mpris("PlayPause") })
	on("Ctrl+Right", func() { g.mpris("Next") })
	on("Ctrl+Left", func() { g.mpris("Previous") })
	on("F12", g.toggleNetPanel)
	on("Ctrl+N", func() { g.showNowPlaying(g.stack.CurrentIndex() == 0) })
	on("Down", func() {
		if !g.search.HasFocus() {
			return
		}
		for _, s := range g.sects {
			if s.list.Count() > 0 {
				s.list.SetFocus()
				s.list.SetCurrentRow(0)
				return
			}
		}
	})
}

func (g *gui) navigate(view func()) {
	if g.c == nil {
		return
	}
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
	for g.content.Count() > 0 {
		if w := g.content.TakeAt(0).Widget(); w != nil {
			w.Hide()
			w.DeleteLater()
		}
	}
	g.sects = nil
	g.title.SetText(title)
	g.title.Show()
	g.logo.Hide()
	g.sub.SetText(sub)
	g.body.Hide()
	g.art.Hide()
	g.fav.Hide()
	g.share.Hide()
	g.favKey = ""
	g.playAll.SetVisible(false)
	g.browse.SetStyleSheet("")
}

func async[T any](g *gui, fetch func() (T, error), done func(T, error)) {
	gen := g.gen
	go func() {
		v, err := fetch()
		mainthread.Start(func() {
			if gen == g.gen {
				done(v, err)
			}
		})
	}()
}

func load[T any](g *gui, title string, fetch func() (T, error), render func(T)) {
	g.message(title, "Loading…")
	async(g, fetch, func(v T, err error) {
		g.sub.SetText("")
		if err != nil {
			g.sub.SetText(html.EscapeString(err.Error()))
			return
		}
		render(v)
	})
}

func fill[T any](g *gui, fetch func() (T, error), render func(T)) {
	async(g, fetch, func(v T, err error) {
		if err != nil {
			log.Print(err)
			return
		}
		render(v)
	})
}

func link(href, text string) string {
	return fmt.Sprintf(`<a href="%s" style="color:#e6e8ee; text-decoration:none">%s</a>`, html.EscapeString(href), html.EscapeString(text))
}

const dot = `<span style="color:#a7a7a7">  ·  </span>`

func (g *gui) hero(u string) {
	if u == "" {
		return
	}
	async(g, func() ([]byte, error) { return fetchCover(u), nil }, func(b []byte, _ error) {
		p := pixmap(b, heroSize, heroSize)
		if p == nil {
			return
		}
		g.art.SetPixmap(p)
		g.art.Show()
		g.browse.SetStyleSheet(fmt.Sprintf(
			"#browse { background: qlineargradient(x1:0, y1:0, x2:0, y2:1, stop:0 %s, stop:0.7 #121212); }", tint(p)))
	})
}

var tags = regexp.MustCompile(`<[^>]*>`)

func (g *gui) about(rich string) {
	plain := strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(rich, " ")))
	if plain == "" {
		return
	}
	g.more = rich
	if r := []rune(plain); len(r) > 420 {
		rich = html.EscapeString(string(r[:420])) + "… " + link("more:", "Read more")
	}
	g.body.SetText(rich)
	g.body.Show()
}

type sect struct {
	box  *qt.QWidget
	list *qt.QListWidget
	rows bool
}

func (g *gui) sect(title string, rows bool, w, h, text int) *sect {
	s := &sect{box: qt.NewQWidget2(), list: qt.NewQListWidget2(), rows: rows}
	col := qt.NewQVBoxLayout(s.box)
	col.SetContentsMargins(0, 0, 0, 0)
	col.SetSpacing(8)
	if title != "" {
		head := newLabel("section", qt.PlainText)
		head.SetText(title)
		col.AddWidget(head.QWidget)
	}
	col.AddWidget(s.list.QWidget)

	l := s.list
	l.SetFrameShape(qt.QFrame__NoFrame)
	l.SetVerticalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	l.SetTextElideMode(qt.ElideRight)
	if rows {
		l.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	} else {
		l.SetObjectName(*qt.NewQAnyStringView3("shelf"))
		l.SetViewMode(qt.QListView__IconMode)
		l.SetFlow(qt.QListView__LeftToRight)
		l.SetWrapping(false)
		l.SetMovement(qt.QListView__Static)
		l.SetWordWrap(true)
		l.SetHorizontalScrollMode(qt.QAbstractItemView__ScrollPerPixel)
		l.SetGridSize(qt.NewQSize2(w+26, h+text))
		l.SetFixedHeight(h + text + 12)
	}
	l.SetIconSize(qt.NewQSize2(w, h))
	l.Viewport().SetCursor(qt.NewQCursor2(qt.PointingHandCursor))
	l.OnItemClicked(func(it *qt.QListWidgetItem) { g.activate(it.Data(payloadRole).ToString()) })
	l.OnKeyPressEvent(func(super func(*qt.QKeyEvent), ev *qt.QKeyEvent) {
		it := l.CurrentItem()
		if k := qt.Key(ev.Key()); it == nil || k != qt.Key_Return && k != qt.Key_Enter {
			super(ev)
			return
		}
		g.activate(it.Data(payloadRole).ToString())
	})
	l.SetContextMenuPolicy(qt.CustomContextMenu)
	l.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		if it := l.ItemAt(pos); it != nil && g.c != nil {
			g.itemMenu(it, l.Viewport().MapToGlobalWithQPoint(pos))
		}
	})
	l.OnWheelEvent(func(super func(*qt.QWheelEvent), ev *qt.QWheelEvent) {
		if rows || ev.AngleDelta().X() == 0 {
			ev.Ignore()
			return
		}
		super(ev)
	})
	s.box.Hide()
	g.content.AddWidget(s.box)
	g.sects = append(g.sects, s)
	return s
}

func (g *gui) shelf(title string) *sect { return g.sect(title, false, 170, 170, 70) }
func (g *gui) faces(title string) *sect { return g.sect(title, false, 170, 170, 48) }
func (g *gui) rows(title string) *sect  { return g.sect(title, true, 44, 44, 0) }

func (s *sect) fit() {
	if s.rows {
		s.list.SetFixedHeight(s.list.SizeHintForRow(0)*s.list.Count() + 4)
	}
}

func (g *gui) add(s *sect, text, payload, cover string) *qt.QListWidgetItem {
	it := qt.NewQListWidgetItem7(text, s.list)
	it.SetData(payloadRole, qt.NewQVariant14(payload))
	if !s.rows {
		it.SetSizeHint(s.list.GridSize())
	}
	s.box.Show()
	s.fit()
	if cover == "" {
		return it
	}
	size := s.list.IconSize()
	async(g, func() ([]byte, error) { return fetchCover(cover), nil }, func(b []byte, _ error) {
		if p := pixmap(b, size.Width(), size.Height()); p != nil {
			it.SetIcon(qt.NewQIcon2(p))
			s.fit()
		}
	})
	return it
}

func (g *gui) addTrack(s *sect, text, payload, cover string, t Track) *qt.QListWidgetItem {
	it := g.add(s, text, payload, cover)
	it.SetData(trackRole, qt.NewQVariant14(fmt.Sprint(t.ID)))
	return it
}

func (g *gui) addAlbum(s *sect, a Album) {
	g.add(s, a.Title+"\n"+a.By(), "album:"+a.ID, a.Image.Small)
}

func (g *gui) addArtist(s *sect, a Artist) {
	cover := ""
	if a.Image != nil {
		cover = cmp.Or(a.Image.Medium, a.Image.Small)
	}
	g.add(s, a.Name, fmt.Sprint("artist:", a.ID), cover)
}

func (g *gui) addPlaylist(s *sect, p Playlist) {
	cover := ""
	if len(p.Images) > 0 {
		cover = p.Images[0]
	}
	g.add(s, p.Name+"\nPlaylist", fmt.Sprint("playlist:", p.ID), cover)
}

func (g *gui) addEvents(s *sect, evs []Event, withArtist bool) {
	for _, e := range evs {
		text := e.When() + "   ·   " + e.Where()
		if withArtist {
			text = e.When() + "   ·   " + e.Artist + "   ·   " + e.Where()
		}
		g.add(s, text, e.URL, "")
	}
}

func (g *gui) addTracks(s *sect, uri string, ts []Track, covers bool, by, entry string) {
	for i, t := range ts {
		text := fmt.Sprintf("%2d   %s", i+1, t.Title)
		if t.Version != "" {
			text += " (" + t.Version + ")"
		}
		if a := t.ArtistName(); a != by {
			text += "  ·  " + a
		}
		cover := ""
		if covers && t.Album != nil {
			cover = t.Album.Image.Thumbnail
		}
		it := g.addTrack(s, text+"   "+duration(t.Duration), fmt.Sprintf("play:%s?start=%d", uri, t.ID), cover, t)
		if entry != "" {
			it.SetData(entryRole, qt.NewQVariant14(fmt.Sprint(entry, "/", t.EntryID)))
		}
	}
}

var featured = [][2]string{
	{"NEW RELEASES", "new-releases-full"},
	{"PRESS AWARDS", "press-awards"},
	{"EDITOR'S PICKS", "editor-picks"},
	{"MOST STREAMED", "most-streamed"},
}

func (g *gui) showHome() {
	g.message("Home", "")
	playlists := g.shelf("YOUR PLAYLISTS")
	artists := g.faces("FAVORITE ARTISTS")
	albums := g.shelf("FAVORITE ALBUMS")
	tracks := g.rows("FAVORITE TRACKS")
	concerts := g.rows("UPCOMING CONCERTS · " + g.c.cfg.country())
	similar := g.faces("ARTISTS YOU MIGHT LIKE")

	if !g.c.cfg.HidePlaylists {
		fill(g, g.c.Playlists, func(ps []Playlist) {
			for _, p := range ps {
				g.addPlaylist(playlists, p)
			}
		})
	}
	async(g, g.c.Favorites, func(f Favorites, err error) {
		if err != nil {
			g.sub.SetText(html.EscapeString(err.Error()))
			return
		}
		for _, a := range f.Artists.Items {
			g.addArtist(artists, a)
		}
		for _, a := range f.Albums.Items {
			g.addAlbum(albums, a)
		}
		for _, t := range f.Tracks.Items {
			cover := ""
			if t.Album != nil {
				cover = t.Album.Image.Thumbnail
			}
			g.addTrack(tracks, t.Title+"  ·  "+t.ArtistName(), fmt.Sprint("play:qobuz://track/", t.ID), cover, t)
		}
		fill(g, func() ([]Event, error) { return g.favoriteEvents(f.Artists.Items), nil }, func(evs []Event) {
			g.addEvents(concerts, evs, true)
		})
		fill(g, func() ([]Artist, error) { return g.suggestArtists(f.Artists.Items), nil }, func(as []Artist) {
			for _, a := range as {
				g.addArtist(similar, a)
			}
		})
	})
	for _, f := range featured {
		s := g.shelf(f[0])
		fill(g, func() ([]Album, error) { return g.c.Featured(f[1]) }, func(as []Album) {
			for _, a := range as {
				g.addAlbum(s, a)
			}
		})
	}
}

func (g *gui) favoriteEvents(favs []Artist) []Event {
	var out []Event
	for _, a := range favs {
		evs, err := g.c.cfg.events(a.Name, g.c.cfg.country())
		if err != nil {
			log.Print(err)
		}
		out = append(out, evs...)
	}
	slices.SortStableFunc(out, func(a, b Event) int { return cmp.Compare(a.Date, b.Date) })
	return out[:min(len(out), 20)]
}

func (g *gui) suggestArtists(favs []Artist) []Artist {
	seen := map[int64]bool{}
	for _, a := range favs {
		seen[a.ID] = true
	}
	var out []Artist
	for _, i := range rand.Perm(len(favs))[:min(len(favs), 3)] {
		sim, err := g.c.Similar(fmt.Sprint(favs[i].ID))
		if err != nil {
			log.Print(err)
		}
		for _, a := range sim {
			if !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a)
			}
		}
	}
	return out
}

func (g *gui) showSearch(q string) {
	load(g, "“"+q+"”", func() (SearchResult, error) { return g.c.Search(q) }, func(r SearchResult) {
		artists, albums, tracks, playlists := g.faces("ARTISTS"), g.shelf("ALBUMS"), g.rows("TRACKS"), g.shelf("PLAYLISTS")
		for _, a := range r.Artists.Items {
			g.addArtist(artists, a)
		}
		for _, a := range r.Albums.Items {
			g.addAlbum(albums, a)
		}
		for _, t := range r.Tracks.Items {
			cover := ""
			if t.Album != nil {
				cover = t.Album.Image.Thumbnail
			}
			g.addTrack(tracks, t.Title+"  ·  "+t.ArtistName(), fmt.Sprint("play:qobuz://track/", t.ID), cover, t)
		}
		for _, p := range r.Playlists.Items {
			if !g.c.cfg.HidePlaylists {
				g.addPlaylist(playlists, p)
			}
		}
	})
}

func year(date string) string { return date[:min(len(date), 4)] }

func duration(s int) string { return fmt.Sprintf("%d:%02d", s/60, s%60) }

func (g *gui) showAlbum(id string) {
	load(g, "Album", func() (Album, error) { return g.c.Album(id) }, func(a Album) {
		g.title.SetText(a.Title)
		meta := []string{link(fmt.Sprint("artist:", a.Artist.ID), a.Artist.Name)}
		if a.Released != "" {
			meta = append(meta, year(a.Released))
		}
		for _, n := range []*Named{a.Genre, a.Label} {
			if n != nil {
				meta = append(meta, html.EscapeString(n.Name))
			}
		}
		meta = append(meta, fmt.Sprintf("%d tracks, %d min", a.TracksCount, a.Duration/60))
		if q := quality(Track{BitDepth: a.BitDepth, SampleRate: a.SampleRate}, g.c.cfg.Format); q != "" {
			meta = append(meta, `<span style="color:#33ccff">`+q+`</span>`)
		}
		g.sub.SetText(strings.Join(meta, dot))
		g.hero(a.Image.Large)
		about := a.Description
		if len(a.Awards) > 0 {
			var names []string
			for _, aw := range a.Awards {
				names = append(names, html.EscapeString(aw.Name))
			}
			about = "<p><b>Awards:</b> " + strings.Join(names, ", ") + "</p>" + about
		}
		g.about(about)

		g.viewURI = "qobuz://album/" + id
		g.showFavorite("album:" + id)
		g.playAll.SetVisible(a.Tracks != nil)
		if a.Tracks != nil {
			g.addTracks(g.rows(""), g.viewURI, a.Tracks.Items, false, a.Artist.Name, "")
		}
		if a.SameArtist != nil {
			same := g.shelf("MORE BY " + strings.ToUpper(a.Artist.Name))
			for _, o := range a.SameArtist.Items {
				g.add(same, o.Title+"\n"+year(o.Released), "album:"+o.ID, o.Image.Small)
			}
		}
		suggested := g.shelf("YOU MIGHT ALSO LIKE")
		fill(g, func() ([]Album, error) { return g.c.Suggest(id) }, func(as []Album) {
			for _, o := range as {
				g.addAlbum(suggested, o)
			}
		})
	})
}

func (g *gui) showPlaylist(id string) {
	load(g, "Playlist", func() (Playlist, error) { return g.c.Playlist(id) }, func(p Playlist) {
		g.title.SetText(p.Name)
		if len(p.Images) > 0 {
			g.hero(p.Images[0])
		}
		if p.Tracks == nil {
			return
		}
		g.sub.SetText(fmt.Sprintf("%d tracks", len(p.Tracks.Items)))
		g.viewURI = "qobuz://playlist/" + id
		g.playAll.SetVisible(true)
		entry := ""
		if p.Owner.ID == g.me.ID {
			entry = id
		}
		g.addTracks(g.rows(""), g.viewURI, p.Tracks.Items, true, "", entry)
	})
}

func (g *gui) showArtist(id string) {
	load(g, "Artist", func() (Artist, error) { return g.c.Artist(id) }, func(a Artist) {
		g.title.SetText(a.Name)
		if a.Image != nil {
			g.hero(a.Image.Large)
		}
		if a.Biography != nil {
			g.about(a.Biography.Content)
		}
		var tickets []string
		for _, s := range ticketSites(a.Name, g.c.cfg.country()) {
			tickets = append(tickets, link(s[1], s[0]))
		}
		sub := "Tickets: " + strings.Join(tickets, dot)
		g.sub.SetText(sub)

		g.viewURI = "qobuz://artist/" + id
		g.showFavorite("artist:" + id)
		releases := map[string]*sect{"album": g.shelf("ALBUMS"), "live": g.shelf("LIVE"), "epSingle": g.shelf("EPS & SINGLES")}
		popular, tour := g.rows("POPULAR"), g.rows("ON TOUR")
		releases["compilation"] = g.shelf("COMPILATIONS")
		photos, similar := g.sect("PHOTOS", false, 320, 180, 20), g.faces("SIMILAR ARTISTS")
		if a.Tracks != nil {
			g.playAll.SetVisible(len(a.Tracks.Items) > 0)
			seen := map[string]bool{}
			top := slices.DeleteFunc(slices.Clone(a.Tracks.Items), func(t Track) bool {
				dup := seen[t.Title]
				seen[t.Title] = true
				return dup
			})
			g.addTracks(popular, g.viewURI, top[:min(len(top), 5)], true, a.Name, "")
		}
		fill(g, func() ([]Releases, error) { return g.c.Releases(id) }, func(rs []Releases) {
			for _, r := range rs {
				if s := releases[r.Type]; s != nil && s.list.Count() == 0 {
					for _, al := range r.Items {
						g.add(s, al.Title+"\n"+year(al.Dates.Original), "album:"+al.ID, al.Image.Small)
					}
				}
			}
		})
		fill(g, func() ([]Event, error) { return g.c.cfg.events(a.Name, "") }, func(evs []Event) {
			g.addEvents(tour, evs[:min(len(evs), 12)], false)
		})
		fill(g, func() ([]Artist, error) { return g.c.Similar(id) }, func(as []Artist) {
			for _, o := range as {
				g.addArtist(similar, o)
			}
		})
		fill(g, func() (*ArtistArt, error) { return artistArt(a.Name) }, func(art *ArtistArt) {
			var meta []string
			for _, s := range []string{art.Genre, art.Origin} {
				if s != "" {
					meta = append(meta, html.EscapeString(s))
				}
			}
			if art.Formed != "" && art.Formed != "0" {
				meta = append(meta, "Since "+html.EscapeString(art.Formed))
			}
			if w := art.Website; w != "" {
				if !strings.Contains(w, "://") {
					w = "https://" + w
				}
				meta = append(meta, link(w, strings.TrimPrefix(art.Website, "www.")))
			}
			g.sub.SetText(strings.Join(append(meta, sub), dot))
			for _, u := range art.Photos {
				g.add(photos, "", u, u+"/medium")
			}
			if art.Logo != "" {
				async(g, func() ([]byte, error) { return fetchCover(art.Logo + "/medium"), nil }, func(b []byte, _ error) {
					if p := qt.NewQPixmap(); len(b) > 0 && p.LoadFromData4(b, "") {
						g.logo.SetPixmap(p.Scaled3(420, 90, qt.KeepAspectRatio, qt.SmoothTransformation))
						g.logo.Show()
						g.title.Hide()
					}
				})
			}
		})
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
	case "more":
		g.body.SetText(g.more)
	case "http", "https":
		qt.QDesktopServices_OpenUrl(qt.NewQUrl3(payload))
	}
}

func (g *gui) play(uri string) {
	go func() {
		if err := playURI(uri); err != nil {
			mainthread.Start(func() { g.sub.SetText(html.EscapeString(err.Error())) })
		}
	}()
}

func (g *gui) mpris(method string, args ...any) { g.mpris2(playerIface+"."+method, args...) }

func (g *gui) mpris2(method string, args ...any) {
	go func() {
		if o, err := player(); err == nil {
			o.Call(method, dbus.FlagNoAutoStart, args...)
		}
	}()
}

func (g *gui) nowPlayingBar() *qt.QWidget {
	bar := qt.NewQWidget2()
	bar.SetObjectName(*qt.NewQAnyStringView3("bar"))
	bar.SetAttribute(qt.WA_StyledBackground)
	rows := qt.NewQVBoxLayout(bar)
	rows.SetContentsMargins(12, 10, 16, 10)
	rows.SetSpacing(6)
	l, below := qt.NewQHBoxLayout2(), qt.NewQHBoxLayout2()
	l.SetSpacing(14)
	below.SetSpacing(14)
	rows.AddLayout(l.QLayout)
	rows.AddLayout(below.QLayout)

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

	btn := func(name, color, method string) *qt.QPushButton {
		b := iconButton(name, color, "")
		b.OnClicked(func() { g.mpris(method) })
		return b
	}
	prev, next := btn("prev", iconLight, "Previous"), btn("next", iconLight, "Next")
	np.play = btn("play", iconDark, "PlayPause")
	np.playIcon, np.pauseIcon = newIcon("play", iconDark, ""), newIcon("pause", iconDark, "")
	np.play.SetObjectName(*qt.NewQAnyStringView3("play"))
	np.play.SetFixedSize2(40, 40)

	np.bar = bar
	bar.OnPaintEvent(func(super func(*qt.QPaintEvent), ev *qt.QPaintEvent) {
		super(ev)
		if np.lengthUs <= 0 {
			return
		}
		w, h := float64(bar.Width()), float64(bar.Height())
		x := w * min(float64(g.position()/time.Microsecond)/float64(np.lengthUs), 1)
		p := qt.NewQPainter2(bar.QPaintDevice)
		defer p.End()
		p.SetRenderHint(qt.QPainter__Antialiasing)
		clip := qt.NewQPainterPath()
		clip.AddRoundedRect2(1, 1, w-2, h-2, 13, 13)
		p.SetClipPath(clip)
		fill := qt.NewQLinearGradient3(0, 0, x, 0)
		fill.SetColorAt(0, qt.NewQColor6("#15303b"))
		fill.SetColorAt(1, qt.NewQColor6("#16443a"))
		p.FillRect(qt.NewQRectF4(0, 0, x, h), qt.NewQBrush10(fill.QGradient))
	})
	smooth := qt.NewQTimer()
	smooth.OnTimeout(func() {
		if np.playing {
			bar.Update()
		}
	})
	smooth.Start(50)
	np.fav = iconButton("heart", iconDim, iconOn)
	np.fav.SetToolTip("Favorite this track")
	np.fav.SetCheckable(true)
	np.fav.OnClicked(func() {
		if g.c != nil && np.favKey != "" {
			g.setFavorite(np.favKey, np.fav.IsChecked())
		}
	})
	np.volume = qt.NewQSlider3(qt.Horizontal)
	np.volume.SetRange(0, 100)
	np.volume.SetValue(100)
	np.volume.SetFixedWidth(90)
	np.volume.SetToolTip("Volume")
	np.volume.SetFocusPolicy(qt.NoFocus)
	np.volume.OnValueChanged(func(v int) {
		g.mpris2("org.freedesktop.DBus.Properties.Set", playerIface, "Volume", dbus.MakeVariant(float64(v)/100))
	})
	np.artist.SetTextFormat(qt.RichText)
	np.artist.OnLinkActivated(g.activate)

	np.toggle = iconButton("expand", iconLight, "")
	expand := newIcon("expand", iconLight, "")
	expand.AddPixmap3(glyph("collapse", iconOn), qt.QIcon__Normal, qt.QIcon__On)
	np.toggle.SetIcon(expand)
	speaker := qt.NewQLabel2()
	speaker.SetPixmap(glyph("volume", iconDim).Scaled3(18, 18, qt.KeepAspectRatio, qt.SmoothTransformation))
	np.toggle.SetToolTip("Now playing and lyrics (Ctrl+N)")
	np.toggle.SetCheckable(true)
	np.toggle.OnClicked(func() { g.showNowPlaying(g.stack.CurrentIndex() == 0) })

	group := func(ws ...*qt.QWidget) (*qt.QWidget, *qt.QHBoxLayout) {
		w := qt.NewQWidget2()
		row := qt.NewQHBoxLayout(w)
		row.SetContentsMargins(0, 0, 0, 0)
		row.SetSpacing(14)
		for _, c := range ws {
			row.AddWidget(c)
		}
		return w, row
	}
	left, leftRow := group(np.cover.QWidget)
	leftRow.AddLayout2(text.QLayout, 1)
	controls, _ := group(prev.QWidget, np.play.QWidget, next.QWidget)
	right, rightRow := group(speaker.QWidget, np.volume.QWidget)
	rightRow.SetSpacing(8)
	rightRow.InsertStretch(0)
	for _, w := range []*qt.QWidget{np.title.QWidget, np.artist.QWidget, left, right} {
		w.SetMinimumWidth(0)
		w.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)
	}
	l.AddWidget2(left, 1)

	arrange := func(narrow bool) {
		for _, w := range []*qt.QWidget{np.times.QWidget, controls, np.fav.QWidget, np.toggle.QWidget, right} {
			l.RemoveWidget(w)
			below.RemoveWidget(w)
			rightRow.RemoveWidget(w)
		}
		if narrow {
			np.times.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)
			l.AddWidget(np.fav.QWidget)
			l.AddWidget(np.toggle.QWidget)
			below.AddWidget2(np.times.QWidget, 1)
			below.AddWidget(controls)
			below.AddWidget2(right, 1)
		} else {
			np.times.SetSizePolicy2(qt.QSizePolicy__Preferred, qt.QSizePolicy__Preferred)
			rightRow.InsertWidget(1, np.times.QWidget)
			rightRow.AddWidget(np.fav.QWidget)
			rightRow.AddWidget(np.toggle.QWidget)
			l.AddWidget(controls)
			l.AddWidget2(right, 1)
		}
	}
	arrange(false)

	bar.OnMousePressEvent(func(super func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if ev.Button() != qt.LeftButton {
			return
		}
		pt := ev.Position().ToPoint()
		origin := func(w *qt.QWidget) *qt.QPoint { return w.MapTo2(bar, qt.NewQPoint2(0, 0)) }
		near := func(w *qt.QWidget, width, pad int) bool {
			o := origin(w)
			return w.IsVisible() && qt.NewQRect4(o.X()-pad, o.Y()-pad, width+2*pad, w.Height()+2*pad).ContainsWithQPoint(pt)
		}
		text := func(l *qt.QLabel) int { return min(l.Width(), l.SizeHint().Width()) }
		album := func() {
			if np.albumID != "" {
				g.activate("album:" + np.albumID)
			}
		}
		switch {
		case pt.Y() < origin(np.artist.QWidget).Y() && near(np.title.QWidget, text(np.title), 12):
			album()
		case near(np.artist.QWidget, text(np.artist), 12):
			if np.artistLink != "" && pt.X()-origin(np.artist.QWidget).X() < np.artist.FontMetrics().HorizontalAdvance(np.artistText)+8 {
				g.activate(np.artistLink)
			} else {
				album()
			}
		case near(controls, controls.Width(), 18), near(np.fav.QWidget, np.fav.Width(), 10), near(np.toggle.QWidget, np.toggle.Width(), 10),
			near(speaker.QWidget, speaker.Width(), 10), near(np.volume.QWidget, np.volume.Width(), 12):
		case np.lengthUs > 0:
			at := ev.Position().X() / float64(bar.Width()) * float64(np.lengthUs)
			g.seekTo(time.Duration(at) * time.Microsecond)
			bar.Update()
		}
	})
	narrow := false
	bar.OnResizeEvent(func(super func(*qt.QResizeEvent), ev *qt.QResizeEvent) {
		super(ev)
		if n := bar.Width() < 860; n != narrow {
			narrow = n
			arrange(narrow)
		}
	})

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
	if v, ok := props["Volume"].Value().(float64); ok && !np.volume.IsSliderDown() {
		np.volume.BlockSignals(true)
		np.volume.SetValue(int(v*100 + 0.5))
		np.volume.BlockSignals(false)
	}
	if id, ok := strings.CutPrefix(string(np.trackID), "/org/qobuz/track/"); ok && np.trackID != prev {
		np.favKey = "track:" + id
		g.syncFavorites()
		g.loadTrack(id)
	}

	if status == "Stopped" {
		np.title.SetText("Nothing playing")
		np.artist.SetText("")
		np.times.SetText("")
		np.lengthUs = 0
		np.bar.Update()
		np.play.SetIcon(np.playIcon)
		return
	}
	np.title.SetText(`<a href="#" style="color:#e6e8ee; text-decoration:none">` + html.EscapeString(str("xesam:title")) + `</a>`)
	dim := func(href, text string) string {
		if strings.HasSuffix(href, ":") || strings.HasSuffix(href, ":0") {
			return html.EscapeString(text)
		}
		return fmt.Sprintf(`<a href="%s" style="color:#a7a7a7; text-decoration:none">%s</a>`, href, html.EscapeString(text))
	}
	artistID, _ := md["qobuz:artistId"].Value().(int64)
	np.artistText, np.artistLink = strings.Join(artists, ", "), ""
	if artistID != 0 {
		np.artistLink = fmt.Sprint("artist:", artistID)
	}
	np.artist.SetText(dim(fmt.Sprint("artist:", artistID), strings.Join(artists, ", ")) + "  ·  " + dim("album:"+np.albumID, str("xesam:album")))
	np.play.SetIcon(map[bool]*qt.QIcon{true: np.pauseIcon, false: np.playIcon}[status == "Playing"])
	np.lengthUs = length
	np.times.SetText(duration(int(pos/1e6)) + " / " + duration(int(length/1e6)))

	if art := str("mpris:artUrl"); art != np.coverURL {
		np.coverURL = art
		go func() {
			b := fetchCover(art)
			mainthread.Start(func() {
				if p := pixmap(b, 52, 52); p != nil && art == np.coverURL {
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
