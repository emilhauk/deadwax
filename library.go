package main

import (
	"fmt"
	"html"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
)

const (
	trackRole = payloadRole + 1
	entryRole = payloadRole + 2
)

func (g *gui) refreshLibrary() {
	c := g.c
	go func() {
		me, _ := c.User()
		fav, favErr := c.Favorites()
		pls, plErr := c.Playlists()
		mainthread.Start(func() {
			if c != g.c {
				return
			}
			if me.ID != 0 {
				g.me = me
				g.profile.SetText(strings.ToUpper(string([]rune(me.Name)[:1])))
			}
			if plErr == nil {
				g.pls = pls
			}
			if favErr != nil {
				return
			}
			g.favs = map[string]bool{}
			for _, a := range fav.Artists.Items {
				g.favs[fmt.Sprint("artist:", a.ID)] = true
			}
			for _, a := range fav.Albums.Items {
				g.favs["album:"+a.ID] = true
			}
			for _, t := range fav.Tracks.Items {
				g.favs[fmt.Sprint("track:", t.ID)] = true
			}
			g.syncFavorites()
		})
	}()
}

func (g *gui) mutate(f func() error, reload bool) {
	go func() {
		err := f()
		mainthread.Start(func() {
			g.refreshLibrary()
			if err != nil {
				g.sub.SetText(html.EscapeString(err.Error()))
				return
			}
			if reload && len(g.history) > 0 {
				g.history[len(g.history)-1]()
			}
		})
	}()
}

func (g *gui) showFavorite(key string) {
	g.favKey = key
	g.syncFavorites()
	g.fav.Show()
	g.share.Show()
}

func (g *gui) syncFavorites() {
	g.fav.SetChecked(g.favs[g.favKey])
	g.np.fav.SetChecked(g.favs[g.np.favKey])
}

func (g *gui) setFavorite(key string, on bool) {
	kind, id, _ := strings.Cut(key, ":")
	g.favs[key] = on
	g.syncFavorites()
	g.mutate(func() error { return g.c.SetFavorite(kind, id, on) }, false)
}

func (g *gui) itemMenu(it *qt.QListWidgetItem, at *qt.QPoint) {
	kind, id, _ := strings.Cut(it.Data(payloadRole).ToString(), ":")
	track := it.Data(trackRole).ToString()
	if track != "" {
		kind, id = "track", track
	}
	m := qt.NewQMenu(g.win)
	defer m.DeleteLater()
	switch kind {
	case "album", "artist", "track":
		key := kind + ":" + id
		label := "Add to favorites"
		if g.favs[key] {
			label = "Remove from favorites"
		}
		m.AddActionWithText(label).OnTriggered(func() { g.setFavorite(key, !g.favs[key]) })
		g.addShare(m, kind, id)
	case "playlist":
		i := slices.IndexFunc(g.pls, func(p Playlist) bool { return fmt.Sprint(p.ID) == id })
		if i < 0 {
			return
		}
		p, label, ask := g.pls[i], "Unfollow playlist", "Unfollow “%s”?"
		if p.Owner.ID == g.me.ID {
			label, ask = "Delete playlist", "Delete “%s”? This cannot be undone."
		}
		m.AddActionWithText(label).OnTriggered(func() {
			if qt.QMessageBox_Question(g.win, label, fmt.Sprintf(ask, p.Name)) == qt.QMessageBox__Yes {
				g.mutate(func() error { return g.c.RemovePlaylist(p, g.me.ID) }, true)
			}
		})
	default:
		return
	}
	if track != "" && !g.c.cfg.HidePlaylists {
		sub := m.AddMenuWithTitle("Add to playlist")
		for _, p := range g.pls {
			if p.Owner.ID == g.me.ID {
				sub.AddActionWithText(strings.ReplaceAll(p.Name, "&", "&&")).OnTriggered(func() {
					g.mutate(func() error { return g.c.AddToPlaylist(p.ID, track) }, false)
				})
			}
		}
		sub.AddSeparator()
		sub.AddActionWithText("New playlist…").OnTriggered(func() {
			name := strings.TrimSpace(qt.QInputDialog_GetText(g.win, "New playlist", "Name"))
			if name == "" {
				return
			}
			g.mutate(func() error {
				p, err := g.c.CreatePlaylist(name)
				if err != nil {
					return err
				}
				return g.c.AddToPlaylist(p.ID, track)
			}, false)
		})
		if entry := it.Data(entryRole).ToString(); entry != "" {
			m.AddActionWithText("Remove from this playlist").OnTriggered(func() {
				g.mutate(func() error { return g.c.RemoveFromPlaylist(entry) }, true)
			})
		}
	}
	m.ExecWithPos(at)
}

func (g *gui) profileMenu() {
	m := qt.NewQMenu(g.win)
	defer m.DeleteLater()
	if g.c == nil || g.c.cfg.Token == "" {
		m.AddActionWithText("Not signed in").SetEnabled(false)
	} else {
		if g.me.Name != "" {
			m.AddActionWithText(g.me.Name).SetEnabled(false)
			m.AddSeparator()
		}
		pl := m.AddActionWithText("Show playlists")
		pl.SetCheckable(true)
		pl.SetChecked(!g.c.cfg.HidePlaylists)
		pl.OnTriggeredWithChecked(func(on bool) {
			g.c.cfg.HidePlaylists = !on
			g.mutate(g.c.cfg.save, true)
		})
		secret := func(title, label string, value *string) {
			m.AddActionWithText(title + "…").OnTriggered(func() {
				ok := false
				v := qt.QInputDialog_GetText4(g.win, title, label, qt.QLineEdit__Normal, *value, &ok)
				if ok {
					*value = strings.TrimSpace(v)
					g.mutate(g.c.cfg.save, true)
				}
			})
		}
		secret("Ticketmaster key", "Discovery API key, for concert dates", &g.c.cfg.TicketmasterKey)
		secret("Bandsintown app id", "App id issued by Bandsintown, for concert dates", &g.c.cfg.BandsintownID)
		m.AddActionWithText("Sync launcher entries").OnTriggered(func() {
			g.mutate(func() error { return syncLauncher(g.c) }, false)
		})
		m.AddSeparator()
		m.AddActionWithText("Log out").OnTriggered(g.logout)
	}
	m.AddActionWithText("Stats for nerds").OnTriggered(g.toggleNetPanel)
	m.AddActionWithText("Quit").OnTriggered(qt.QCoreApplication_Quit)
	m.ExecWithPos(g.profile.MapToGlobalWithQPoint(qt.NewQPoint2(0, g.profile.Height()+6)))
}

func (g *gui) logout() {
	g.c.cfg.Token = ""
	if err := g.c.cfg.save(); err != nil {
		g.sub.SetText(html.EscapeString(err.Error()))
		return
	}
	go func() {
		if conn, err := bus(); err == nil {
			conn.Object(busName, objPath).Call(rootIface+".Quit", dbus.FlagNoAutoStart)
		}
	}()
	dropCache("")
	g.c, g.me, g.favs, g.pls, g.history = nil, User{}, map[string]bool{}, nil, nil
	g.back.SetVisible(false)
	g.profile.SetText("?")
	g.message("Not signed in", "Run `deadwax login` in a terminal, then reopen Deadwax.")
}
