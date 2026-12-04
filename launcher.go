package main

import (
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const entryPrefix = "deadwax-"

type launcherEntry struct {
	key, name, kind, uri, cover string
}

func dataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "share")
}

func iconDir() string { return filepath.Join(dataDir(), "icons", "hicolor", "256x256", "apps") }

func clean(s string) string { return strings.NewReplacer("\n", " ", "\r", " ").Replace(s) }

func syncLauncher(c *Client) error {
	fav, err := c.Favorites()
	if err != nil {
		return err
	}
	pls, err := c.Playlists()
	if err != nil {
		return err
	}

	var es []launcherEntry
	for _, a := range fav.Albums.Items {
		es = append(es, launcherEntry{"album-" + a.ID, a.Title + " — " + a.Artist.Name, "album", "qobuz://album/" + a.ID, a.Image.Small})
	}
	for _, a := range fav.Artists.Items {
		cover := ""
		if a.Image != nil {
			cover = a.Image.Small
		}
		es = append(es, launcherEntry{fmt.Sprint("artist-", a.ID), a.Name, "artist", fmt.Sprint("qobuz://artist/", a.ID), cover})
	}
	for _, t := range fav.Tracks.Items {
		cover := ""
		if t.Album != nil {
			cover = t.Album.Image.Small
		}
		es = append(es, launcherEntry{fmt.Sprint("track-", t.ID), "♪ " + t.Title + " — " + t.ArtistName(), "track", fmt.Sprint("qobuz://track/", t.ID), cover})
	}
	for _, p := range pls {
		cover := ""
		if len(p.Images) > 0 {
			cover = p.Images[0]
		}
		es = append(es, launcherEntry{fmt.Sprint("playlist-", p.ID), p.Name, "playlist", fmt.Sprint("qobuz://playlist/", p.ID), cover})
	}
	return writeEntries(es)
}

func writeEntries(es []launcherEntry) error {
	appDir := filepath.Join(dataDir(), "applications")
	for _, d := range []string{appDir, iconDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}

	keep := map[string]string{}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, e := range es {
		icon := "audio-x-generic"
		if e.cover != "" {
			icon = entryPrefix + e.key
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				fetchIcon(e.cover, filepath.Join(iconDir(), icon+".png"))
			})
		}
		keep[entryPrefix+e.key+".desktop"] = fmt.Sprintf("[Desktop Entry]\nType=Application\nName=%s\nGenericName=Qobuz %s\nKeywords=qobuz;%s;\nExec=%s play %s\nIcon=%s\nNoDisplay=false\nTerminal=false\n",
			clean(e.name), e.kind, e.kind, exe, e.uri, icon)
	}
	wg.Wait()
	for file, body := range keep {
		if err := os.WriteFile(filepath.Join(appDir, file), []byte(body), 0o644); err != nil {
			return err
		}
	}

	old, _ := filepath.Glob(filepath.Join(appDir, entryPrefix+"*.desktop"))
	for _, f := range old {
		if _, ok := keep[filepath.Base(f)]; !ok {
			os.Remove(f)
			os.Remove(filepath.Join(iconDir(), strings.TrimSuffix(filepath.Base(f), ".desktop")+".png"))
		}
	}
	return nil
}

func fetchIcon(src, dst string) {
	if _, err := os.Stat(dst); err == nil {
		return
	}
	res, err := http.Get(src)
	if err != nil {
		return
	}
	defer res.Body.Close()
	img, _, err := image.Decode(res.Body)
	if err != nil {
		return
	}
	f, err := os.Create(dst + ".tmp")
	if err != nil {
		return
	}
	if png.Encode(f, img) == nil && f.Close() == nil {
		os.Rename(dst+".tmp", dst)
	}
}
