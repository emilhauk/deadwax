package main

import (
	"bufio"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

const appName = "Deadwax"

//go:embed deadwax.svg
var icon string

const usage = `usage: deadwax [command]

  (none)        open the window
  play URI      play qobuz://{track,album,playlist,artist}/ID
  login         sign in and store the auth token
  sync          refresh the hyprlauncher entries from your favorites and playlists
  install       register the D-Bus service and the app's .desktop entry
  daemon        run the player (started on demand over D-Bus)
`

func main() {
	var err error
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "":
		runGUI()
	case "daemon":
		err = runDaemon()
	case "play":
		if len(os.Args) != 3 {
			err = fmt.Errorf("usage: deadwax play URI")
			break
		}
		err = playURI(os.Args[2])
	case "login":
		err = login()
	case "sync":
		var c *Client
		if c, err = newClient(); err == nil {
			err = syncLauncher(c)
		}
	case "install":
		err = install()
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "deadwax:", err)
		os.Exit(1)
	}
}

func login() error {
	c, err := newClient()
	if err != nil {
		return err
	}
	fmt.Print("Email: ")
	email, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Print("Password: ")
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return err
	}
	if err := c.Login(strings.TrimSpace(email), string(pw)); err != nil {
		return err
	}
	fmt.Println("Signed in. Syncing launcher entries…")
	return syncLauncher(c)
}

func install() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	files := map[string]string{
		filepath.Join(dataDir(), "dbus-1", "services", busName+".service"): fmt.Sprintf(
			"[D-BUS Service]\nName=%s\nExec=%s daemon\n", busName, exe),
		filepath.Join(dataDir(), "applications", "deadwax.desktop"): fmt.Sprintf(
			"[Desktop Entry]\nType=Application\nName=Deadwax\nGenericName=Music player\nComment=Stream music from Qobuz\nKeywords=music;qobuz;\nExec=%s\nIcon=deadwax\nStartupWMClass=deadwax\nCategories=AudioVideo;Audio;Player;\nTerminal=false\n", exe),
		filepath.Join(dataDir(), "icons", "hicolor", "scalable", "apps", "deadwax.svg"): icon,
	}
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", path)
	}
	return nil
}
