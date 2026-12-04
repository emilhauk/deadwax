package main

import (
	"cmp"
	"fmt"
	"html"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
)

const (
	coverSize  = 380
	lyricOn    = "color: #ffffff;"
	lyricOff   = "color: rgba(255,255,255,0.38);"
	lyricPlain = "color: rgba(255,255,255,0.88);"
)

type section struct{ head, body *qt.QLabel }

func (s section) set(rich string) {
	s.body.SetText(rich)
	s.head.SetVisible(rich != "")
	s.body.SetVisible(rich != "")
}

type npView struct {
	page                         *qt.QWidget
	cover                        *qt.QLabel
	title, links, quality        *qt.QLabel
	credits, details, about, bio section
	lyrics                       *qt.QScrollArea
	lyricBox                     *qt.QVBoxLayout
	anim                         *qt.QPropertyAnimation
	lines                        []*qt.QLabel
	synced                       []lyricLine
	cur                          int
	userScrolled                 time.Time
	gen                          int
	coverURL                     string
	tabs                         *qt.QWidget
	info                         *qt.QScrollArea
	showDetails                  bool
}

func (v *npView) resync() {
	if v.cur >= 0 {
		v.lines[v.cur].SetStyleSheet(lyricOff)
	}
	v.cur = -2
}

func (v *npView) relayout() {
	v.resync()
	narrow := v.page.Width() < 860
	v.tabs.SetVisible(narrow)
	v.info.SetVisible(!narrow || v.showDetails)
	v.lyrics.SetVisible(!narrow || !v.showDetails)
	if narrow {
		v.info.SetMinimumWidth(0)
		v.info.SetMaximumWidth(16777215)
	} else {
		v.info.SetFixedWidth(coverSize + 30)
	}
}

func newLabel(name string, format qt.TextFormat) *qt.QLabel {
	l := qt.NewQLabel2()
	l.SetObjectName(*qt.NewQAnyStringView3(name))
	l.SetTextFormat(format)
	l.SetWordWrap(true)
	return l
}

func scrollArea(w *qt.QWidget) *qt.QScrollArea {
	a := qt.NewQScrollArea2()
	a.SetWidgetResizable(true)
	a.SetFrameShape(qt.QFrame__NoFrame)
	a.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	a.SetWidget(w)
	return a
}

func (g *gui) nowPlayingPage() *qt.QWidget {
	v := &g.view
	v.page = qt.NewQWidget2()
	v.page.SetObjectName(*qt.NewQAnyStringView3("npPage"))
	v.page.SetAttribute(qt.WA_StyledBackground)
	outer := qt.NewQVBoxLayout(v.page)
	outer.SetContentsMargins(28, 16, 8, 0)
	outer.SetSpacing(12)
	v.tabs = qt.NewQWidget2()
	tabs := qt.NewQHBoxLayout(v.tabs)
	tabs.SetContentsMargins(0, 0, 0, 0)
	for i, name := range []string{"Lyrics", "Details"} {
		b := qt.NewQPushButton3(name)
		b.SetObjectName(*qt.NewQAnyStringView3("tab"))
		b.SetCheckable(true)
		b.SetChecked(i == 0)
		b.SetAutoExclusive(true)
		b.SetFocusPolicy(qt.NoFocus)
		b.OnClicked(func() { v.showDetails = i == 1; v.relayout() })
		tabs.AddWidget(b.QWidget)
	}
	tabs.AddStretch()
	outer.AddWidget(v.tabs)
	l := qt.NewQHBoxLayout2()
	l.SetSpacing(36)
	outer.AddLayout2(l.QLayout, 1)
	v.page.OnResizeEvent(func(super func(*qt.QResizeEvent), ev *qt.QResizeEvent) {
		super(ev)
		v.relayout()
	})

	info := qt.NewQWidget2()
	col := qt.NewQVBoxLayout(info)
	col.SetContentsMargins(0, 0, 14, 24)
	col.SetSpacing(6)
	v.cover = qt.NewQLabel2()
	v.cover.SetFixedSize2(coverSize, coverSize)
	v.title = newLabel("npBig", qt.PlainText)
	v.title.SetText("Nothing playing")
	v.links = newLabel("npLinks", qt.RichText)
	v.links.OnLinkActivated(func(link string) {
		g.showNowPlaying(false)
		g.activate(link)
	})
	v.quality = newLabel("quality", qt.PlainText)
	col.AddWidget(v.cover.QWidget)
	col.AddSpacing(14)
	col.AddWidget(v.title.QWidget)
	col.AddWidget(v.links.QWidget)
	col.AddWidget(v.quality.QWidget)
	sec := func(title string) section {
		s := section{newLabel("section", qt.PlainText), newLabel("", qt.RichText)}
		s.head.SetText(title)
		col.AddSpacing(18)
		col.AddWidget(s.head.QWidget)
		col.AddWidget(s.body.QWidget)
		s.set("")
		return s
	}
	v.credits = sec("CREDITS")
	v.details = sec("DETAILS")
	v.about = sec("ABOUT THE ALBUM")
	v.bio = sec("ABOUT THE ARTIST")
	col.AddStretch()
	v.info = scrollArea(info)
	l.AddWidget(v.info.QWidget)

	body := qt.NewQWidget2()
	v.lyricBox = qt.NewQVBoxLayout(body)
	v.lyricBox.SetContentsMargins(0, 24, 24, 320)
	v.lyricBox.SetSpacing(18)
	v.lyricBox.AddStretch()
	v.lyrics = scrollArea(body)
	v.lyrics.SetVerticalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	v.lyrics.OnWheelEvent(func(super func(*qt.QWheelEvent), ev *qt.QWheelEvent) {
		v.userScrolled = time.Now()
		v.anim.Stop()
		super(ev)
	})
	v.anim = qt.NewQPropertyAnimation4(v.lyrics.VerticalScrollBar().QObject, []byte("value"), v.page.QObject)
	v.anim.SetDuration(450)
	v.anim.SetEasingCurve(qt.NewQEasingCurve3(qt.QEasingCurve__OutCubic))
	l.AddWidget2(v.lyrics.QWidget, 1)

	t := qt.NewQTimer()
	t.OnTimeout(g.tickLyrics)
	t.Start(100)
	return v.page
}

func (g *gui) showNowPlaying(on bool) {
	g.np.toggle.SetChecked(on)
	if on == (g.stack.CurrentIndex() == 1) {
		return
	}
	g.stack.SetCurrentIndex(map[bool]int{false: 0, true: 1}[on])
	g.view.resync()
	g.view.userScrolled = time.Time{}
}

func (g *gui) loadTrack(id string) {
	v := &g.view
	v.gen++
	gen := v.gen
	for _, s := range []section{v.credits, v.details, v.about, v.bio} {
		s.set("")
	}
	v.quality.SetText("")
	g.setLyrics(nil, []string{"Looking for lyrics…"}, lyricOff)
	if g.c == nil {
		return
	}
	post := func(f func()) {
		mainthread.Start(func() {
			if gen == v.gen {
				f()
			}
		})
	}
	go func() {
		t, err := g.c.Track(id)
		if err != nil {
			post(func() { g.setLyrics(nil, []string{err.Error()}, lyricOff) })
			return
		}
		post(func() { g.renderTrack(t) })
		go func() {
			l, err := fetchLyrics(t)
			post(func() { g.renderLyrics(l, err) })
		}()
		if t.Album != nil {
			go func() {
				if a, err := g.c.Album(t.Album.ID); err == nil {
					post(func() { g.renderAlbum(t, a) })
				}
			}()
		}
		if t.Performer != nil {
			go func() {
				if a, err := g.c.Artist(strconv.FormatInt(t.Performer.ID, 10)); err == nil && a.Biography != nil {
					post(func() { v.bio.set(a.Biography.Content) })
				}
			}()
		}
	}()
}

func (g *gui) renderTrack(t Track) {
	v := &g.view
	title := t.Title
	if t.Version != "" {
		title += " (" + t.Version + ")"
	}
	v.title.SetText(title)
	link := func(href, text string) string {
		return fmt.Sprintf(`<a href="%s" style="color:#e6e8ee; text-decoration:none">%s</a>`, href, html.EscapeString(text))
	}
	var links []string
	if t.Performer != nil {
		links = append(links, link(fmt.Sprint("artist:", t.Performer.ID), t.Performer.Name))
	}
	if t.Album != nil {
		links = append(links, link("album:"+t.Album.ID, t.Album.Title))
		if len(t.Album.Released) >= 4 {
			links = append(links, t.Album.Released[:4])
		}
	}
	v.links.SetText(strings.Join(links, `<span style="color:#a7a7a7">  ·  </span>`))
	q := quality(t, g.c.cfg.Format)
	if t.Explicit {
		q = strings.TrimPrefix(q+" · Explicit", " · ")
	}
	v.quality.SetText(q)
	v.credits.set(creditsHTML(t.Performers))
	v.details.set(detailsHTML(t, t.Album))
	if t.Album != nil {
		g.setCover(t.Album.Image.Large)
	}
}

func (g *gui) renderAlbum(t Track, a Album) {
	v := &g.view
	v.details.set(detailsHTML(t, &a))
	about := a.Description
	if len(a.Awards) > 0 {
		var names []string
		for _, aw := range a.Awards {
			names = append(names, html.EscapeString(aw.Name))
		}
		about = "<p><b>Awards:</b> " + strings.Join(names, ", ") + "</p>" + about
	}
	v.about.set(about)
}

func (g *gui) setCover(u string) {
	v := &g.view
	if u == v.coverURL {
		return
	}
	v.coverURL = u
	go func() {
		b := fetchCover(u)
		mainthread.Start(func() {
			p := pixmap(b, coverSize)
			if p == nil || u != v.coverURL {
				return
			}
			v.cover.SetPixmap(p)
			v.page.SetStyleSheet(fmt.Sprintf(
				"#npPage { background: qlineargradient(x1:0, y1:0, x2:0, y2:1, stop:0 %s, stop:0.8 #121212); }", tint(p)))
		})
	}()
}

func tint(p *qt.QPixmap) string {
	c := p.ToImage().Scaled3(1, 1, qt.IgnoreAspectRatio, qt.SmoothTransformation).PixelColor(0, 0)
	out := qt.NewQColor()
	out.SetHsv(c.HsvHue(), min(c.HsvSaturation()+30, 200), min(c.Value(), 110))
	return out.Name()
}

func (g *gui) renderLyrics(l *Lyrics, err error) {
	switch {
	case err != nil:
		g.setLyrics(nil, []string{"Couldn't load lyrics: " + err.Error()}, lyricOff)
	case l == nil:
		g.setLyrics(nil, []string{"No lyrics found for this track"}, lyricOff)
	case l.Instrumental:
		g.setLyrics(nil, []string{"♪  Instrumental"}, lyricOff)
	case len(l.Synced) > 0:
		texts := make([]string, len(l.Synced))
		for i, ln := range l.Synced {
			texts[i] = cmp.Or(ln.Text, "♪")
		}
		g.setLyrics(l.Synced, texts, lyricOff)
	default:
		g.setLyrics(nil, strings.Split(strings.TrimSpace(l.Plain), "\n"), lyricPlain)
	}
}

func (g *gui) setLyrics(synced []lyricLine, texts []string, color string) {
	v := &g.view
	for _, l := range v.lines {
		l.Hide()
		l.DeleteLater()
	}
	v.lines, v.synced, v.cur = nil, synced, -2
	for i, s := range texts {
		l := newLabel("lyric", qt.PlainText)
		l.SetText(s)
		l.SetStyleSheet(color)
		if synced != nil {
			at := synced[i].At
			l.SetCursor(qt.NewQCursor2(qt.PointingHandCursor))
			l.OnMousePressEvent(func(super func(*qt.QMouseEvent), ev *qt.QMouseEvent) { g.seekTo(at) })
		}
		v.lyricBox.InsertWidget(v.lyricBox.Count()-1, l.QWidget)
		v.lines = append(v.lines, l)
	}
	v.anim.Stop()
	v.lyrics.VerticalScrollBar().SetValue(0)
}

func (g *gui) seekTo(at time.Duration) {
	us := int64(at / time.Microsecond)
	g.np.posUs, g.np.posAt, g.np.seekAt = us, time.Now(), time.Now()
	g.view.userScrolled = time.Time{}
	g.mpris("SetPosition", g.np.trackID, us)
}

func (g *gui) tickLyrics() {
	v := &g.view
	if v.synced == nil || g.stack.CurrentIndex() != 1 {
		return
	}
	pos := g.position()
	i := sort.Search(len(v.synced), func(i int) bool { return v.synced[i].At > pos }) - 1
	if i == v.cur {
		return
	}
	if v.cur >= 0 {
		v.lines[v.cur].SetStyleSheet(lyricOff)
	}
	v.cur = i
	target := 0
	if i >= 0 {
		l := v.lines[i]
		l.SetStyleSheet(lyricOn)
		target = l.Y() + l.Height()/2 - v.lyrics.Viewport().Height()/2
	}
	if time.Since(v.userScrolled) < 4*time.Second {
		return
	}
	sb := v.lyrics.VerticalScrollBar()
	v.anim.Stop()
	v.anim.SetStartValue(qt.NewQVariant4(sb.Value()))
	v.anim.SetEndValue(qt.NewQVariant4(max(0, min(target, sb.Maximum()))))
	v.anim.Start()
}

func quality(t Track, format int) string {
	bits, khz := t.BitDepth, t.SampleRate
	switch format {
	case 5:
		return "MP3 · 320 kbps"
	case 6:
		bits, khz = min(bits, 16), min(khz, 44.1)
	case 7:
		bits, khz = min(bits, 24), min(khz, 96)
	}
	if bits == 0 {
		return ""
	}
	s := fmt.Sprintf("FLAC · %d-bit / %s kHz", bits, strconv.FormatFloat(khz, 'f', -1, 64))
	if bits > 16 {
		s += " · Hi-Res"
	}
	return s
}

type credit struct {
	Name  string
	Roles []string
}

var camel = regexp.MustCompile(`([a-z])([A-Z])`)

func parseCredits(s string) []credit {
	var out []credit
	idx := map[string]int{}
	for part := range strings.SplitSeq(s, " - ") {
		f := strings.Split(part, ",")
		name := strings.TrimSpace(f[0])
		if name == "" {
			continue
		}
		i, ok := idx[name]
		if !ok {
			i, idx[name] = len(out), len(out)
			out = append(out, credit{Name: name})
		}
		for _, r := range f[1:] {
			if r = camel.ReplaceAllString(strings.TrimSpace(r), "$1 $2"); r != "" && !slices.Contains(out[i].Roles, r) {
				out[i].Roles = append(out[i].Roles, r)
			}
		}
	}
	return out
}

func creditsHTML(performers string) string {
	var b strings.Builder
	for _, c := range parseCredits(performers) {
		fmt.Fprintf(&b, `<p style="margin:0 0 8px 0"><b>%s</b><br><span style="color:#a7a7a7">%s</span></p>`,
			html.EscapeString(c.Name), html.EscapeString(strings.Join(c.Roles, ", ")))
	}
	return b.String()
}

func detailsHTML(t Track, a *Album) string {
	var b strings.Builder
	add := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, `<tr><td style="color:#a7a7a7; padding-right:16px">%s</td><td>%s</td></tr>`,
				k, html.EscapeString(v))
		}
	}
	if t.Composer != nil {
		add("Composer", t.Composer.Name)
	}
	add("Work", t.Work)
	if a != nil {
		if a.Label != nil {
			add("Label", a.Label.Name)
		}
		if a.Genre != nil {
			add("Genre", a.Genre.Name)
		}
		add("Released", a.Released)
		if a.TracksCount > 0 {
			add("Track", fmt.Sprintf("%d of %d", t.Number, a.TracksCount))
		}
		add("UPC", a.UPC)
	}
	add("Length", duration(t.Duration))
	add("ISRC", t.ISRC)
	add("Copyright", t.Copyright)
	return `<table cellspacing="0" cellpadding="2">` + b.String() + "</table>"
}
