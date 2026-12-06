# Deadwax

A Qobuz client for Linux, written for Hyprland. One Go binary with a Qt 6 window, and mpv doing the playback.

![Home](images/home.webp)

It is not certified by Qobuz. You need a Qobuz subscription and your own API app id and secret.

## What it does

Home lists your favorite artists, albums and tracks, artists similar to the ones you follow, upcoming concerts, and Qobuz's new releases and editor's picks.

| Artist | Album |
| --- | --- |
| ![Artist page](images/artist.webp) | ![Album page](images/album.webp) |

An artist page has the biography, a band logo and photos, releases grouped into albums, live albums, singles and compilations, popular tracks, tour dates and similar artists. An album page has the track list, label, genre and audio quality, more albums by the same artist, and suggestions.

| Now playing | Search |
| --- | --- |
| ![Now playing with lyrics](images/song.webp) | ![Search results](images/search.webp) |

The now-playing view shows synced lyrics from [LRCLIB](https://lrclib.net), credits and track details. Click a lyric line to jump there.

Other things worth knowing:

- The player bar's background fills as the track plays. Click an empty part of it to seek.
- Right-click an album, artist or track to favorite it, add it to a playlist or share it. Share copies a Qobuz link, or a song.link page that lists the release on Spotify, YouTube, Apple Music and others.
- The player runs as a separate daemon and speaks MPRIS, so media keys, `playerctl` and status bars work, and music keeps playing when you close the window.
- `deadwax sync` writes a launcher entry for every favorite and playlist, so you can start an album straight from hyprlauncher.
- Responses and cover images are cached on disk. Views open from the cache and refresh in the background. F5 forces a reload.

## Install

You need Go, the Qt 6 development files and mpv. On Arch that is `qt6-base` and `mpv`. On Debian and Ubuntu it is `qt6-base-dev` and `mpv`.

```bash
go build -o deadwax .
```

```bash
./deadwax install
```

`install` registers the D-Bus service for the player daemon, a `.desktop` entry and the icon, all under `~/.local/share`. They point at the binary where it is, so run it again if you move the binary.

Tagged releases have a prebuilt `deadwax-linux-amd64` binary, built on Ubuntu 24.04 against Qt 6.4.

## Set up

Put your Qobuz app id and secret in `~/.config/deadwax/config.json`:

```json
{
  "app_id": "...",
  "app_secret": "..."
}
```

Then sign in. This stores an auth token in the same file, not your password.

```bash
deadwax login
```

Optional settings in the same file:

| Key | What it does |
| --- | --- |
| `format_id` | Stream quality. 27 is hi-res FLAC up to 24-bit/192 kHz and the default, 7 is 24-bit/96 kHz, 6 is CD quality, 5 is MP3. |
| `ticketmaster_key` | A Ticketmaster Discovery API key. Turns on concert dates. |
| `bandsintown_app_id` | A Bandsintown app id. A second source of concert dates. |
| `country` | Two-letter country code for the home page's concerts. Defaults to your locale's. |
| `hide_playlists` | `true` hides playlists everywhere. |

Without a concert key, artist pages still link to ticket searches on Ticketmaster, Bandsintown and Songkick. The two keys and the playlist switch are also in the profile menu, top right.

## Commands

```
deadwax              open the window
deadwax play URI     play qobuz://{track,album,playlist,artist}/ID
deadwax login        sign in and store the auth token
deadwax sync         refresh the launcher entries from your favorites and playlists
deadwax install      register the D-Bus service and the app's .desktop entry
deadwax daemon       run the player (started on demand over D-Bus)
```

## Keys

| Key | Action |
| --- | --- |
| Ctrl+F, Ctrl+L | Focus the search field |
| Down | Move from the search field into the results |
| Enter | Open or play the selected item |
| Esc | Back |
| Ctrl+Space | Play or pause |
| Ctrl+Left, Ctrl+Right | Previous, next track |
| Ctrl+N | Now playing and lyrics |
| F5 | Clear the cache and reload |
| F12 | Network log |

## Where the data comes from

Music, metadata and biographies come from Qobuz. Lyrics come from LRCLIB. Band logos and photos come from [TheAudioDB](https://www.theaudiodb.com), matched by artist name, so some artists have none. Share links to other services are found through Deezer's open API.

The network log, under "Stats for nerds" in the profile menu, lists every request the app makes.
