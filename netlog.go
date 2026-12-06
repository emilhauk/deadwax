package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
)

const (
	netBodyCap = 256 << 10
	netLogCap  = 16 << 20
)

type netEntry struct {
	Time       time.Time   `json:"time"`
	Proc       string      `json:"proc"`
	Method     string      `json:"method"`
	URL        string      `json:"url"`
	ReqHeader  http.Header `json:"req_header"`
	ReqBody    string      `json:"req_body,omitempty"`
	Status     int         `json:"status,omitempty"`
	RespHeader http.Header `json:"resp_header,omitempty"`
	RespBody   string      `json:"resp_body,omitempty"`
	Err        string      `json:"err,omitempty"`
	Ms         int64       `json:"ms"`
}

func netLogPath() string {
	d := os.Getenv("XDG_RUNTIME_DIR")
	if d == "" {
		return ""
	}
	return filepath.Join(d, "deadwax-net.jsonl")
}

func capped(b []byte) string {
	if len(b) > netBodyCap {
		return string(b[:netBodyCap]) + fmt.Sprintf("\n… %d more bytes", len(b)-netBodyCap)
	}
	return string(b)
}

type logTransport struct{}

func (logTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	path := netLogPath()
	if path == "" || strings.HasSuffix(req.URL.Path, "/user/login") {
		return http.DefaultTransport.RoundTrip(req)
	}
	e := netEntry{Time: time.Now(), Proc: "gui", Method: req.Method, URL: req.URL.String(), ReqHeader: req.Header.Clone()}
	if len(os.Args) > 1 {
		e.Proc = os.Args[1]
	}
	if e.ReqHeader.Get("X-User-Auth-Token") != "" {
		e.ReqHeader.Set("X-User-Auth-Token", "[redacted]")
	}
	if req.GetBody != nil {
		if r, err := req.GetBody(); err == nil {
			b, _ := io.ReadAll(r)
			e.ReqBody = capped(b)
		}
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		e.Err = err.Error()
	} else {
		b, rerr := io.ReadAll(res.Body)
		res.Body.Close()
		if rerr != nil {
			e.Err = rerr.Error()
		}
		res.Body = io.NopCloser(bytes.NewReader(b))
		e.Status, e.RespHeader, e.RespBody = res.StatusCode, res.Header, capped(b)
	}
	e.Ms = time.Since(e.Time).Milliseconds()

	line, _ := json.Marshal(e)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, serr := os.Stat(path); serr == nil && st.Size() > netLogCap {
		flags |= os.O_TRUNC
	}
	if f, ferr := os.OpenFile(path, flags, 0o600); ferr == nil {
		f.Write(append(line, '\n'))
		f.Close()
	}
	return res, err
}

func readNetLog(offset int64) (es []netEntry, next int64) {
	f, err := os.Open(netLogPath())
	if err != nil {
		return nil, 0
	}
	defer f.Close()
	if st, _ := f.Stat(); st != nil && st.Size() < offset {
		offset = 0
	}
	f.Seek(offset, io.SeekStart)
	r := bufio.NewReader(f)
	next = offset
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		next += int64(len(line))
		var e netEntry
		if json.Unmarshal(line, &e) == nil {
			es = append(es, e)
		}
	}
}

func headerText(h http.Header) string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		for _, v := range h[k] {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	return b.String()
}

func prettyBody(s string) string {
	var out bytes.Buffer
	if json.Indent(&out, []byte(s), "", "  ") == nil {
		return out.String()
	}
	return s
}

func (e netEntry) summary() string {
	status := fmt.Sprint(e.Status)
	if e.Err != "" {
		status = "ERR"
	}
	u := e.URL
	if i := strings.Index(u, "?"); i >= 0 {
		u = u[:i]
	}
	u = strings.TrimPrefix(strings.TrimPrefix(u, apiBase), "https://")
	return fmt.Sprintf("%s  %-6s %s  %-4s %s  %d ms", e.Time.Format("15:04:05"), e.Proc, status, e.Method, u, e.Ms)
}

func (e netEntry) detail() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n%s", e.Method, e.URL, headerText(e.ReqHeader))
	if e.ReqBody != "" {
		fmt.Fprintf(&b, "\n%s\n", prettyBody(e.ReqBody))
	}
	b.WriteString("\n────────────────────────────────────────\n\n")
	if e.Err != "" {
		fmt.Fprintf(&b, "error: %s\n", e.Err)
	}
	if e.Status != 0 {
		fmt.Fprintf(&b, "%d %s  (%d ms, %s)\n%s\n%s\n", e.Status, http.StatusText(e.Status), e.Ms, e.Proc, headerText(e.RespHeader), prettyBody(e.RespBody))
	}
	return b.String()
}

func (g *gui) toggleNetPanel() {
	if g.net != nil {
		g.net.SetVisible(!g.net.IsVisible())
		return
	}
	win := qt.NewQWidget2()
	g.net = win
	win.SetObjectName(*qt.NewQAnyStringView3("root"))
	win.SetWindowTitle(appName + " — network")
	win.SetStyleSheet(style)
	win.Resize(1200, 700)

	list := qt.NewQListWidget2()
	list.SetObjectName(*qt.NewQAnyStringView3("mono"))
	list.SetFrameShape(qt.QFrame__NoFrame)
	detail := qt.NewQPlainTextEdit2()
	detail.SetObjectName(*qt.NewQAnyStringView3("mono"))
	detail.SetReadOnly(true)
	detail.SetFrameShape(qt.QFrame__NoFrame)

	split := qt.NewQSplitter3(qt.Horizontal)
	split.AddWidget(list.QWidget)
	split.AddWidget(detail.QWidget)
	split.SetSizes([]int{520, 680})
	l := qt.NewQVBoxLayout(win)
	l.SetContentsMargins(14, 14, 14, 14)
	l.AddWidget(split.QWidget)

	var entries []netEntry
	var offset int64
	list.OnCurrentRowChanged(func(i int) {
		if i >= 0 && i < len(entries) {
			detail.SetPlainText(entries[i].detail())
		}
	})
	refresh := func() {
		if !win.IsVisible() {
			return
		}
		es, next := readNetLog(offset)
		if next < offset {
			entries = nil
			list.Clear()
		}
		offset = next
		follow := list.CurrentRow() == len(entries)-1
		for _, e := range es {
			entries = append(entries, e)
			list.AddItem(e.summary())
		}
		if len(es) > 0 && follow {
			list.SetCurrentRow(len(entries) - 1)
		}
	}
	t := qt.NewQTimer2(win.QObject)
	t.OnTimeout(refresh)
	t.Start(500)
	win.Show()
	refresh()
}
