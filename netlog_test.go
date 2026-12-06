package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNetLog(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Reply", "yes")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()

	req, _ := http.NewRequest("POST", srv.URL+"/thing?a=1", strings.NewReader("hello"))
	req.Header.Set("X-User-Auth-Token", "secret")
	res, err := (&http.Client{Transport: logTransport{}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	es, next := readNetLog(0)
	if len(es) != 1 || next == 0 {
		t.Fatalf("got %d entries, offset %d", len(es), next)
	}
	e := es[0]
	if e.Status != 200 || e.ReqBody != "hello" || e.RespBody != `{"ok":true}` || e.RespHeader.Get("X-Reply") != "yes" {
		t.Fatalf("bad entry %+v", e)
	}
	if d := e.detail(); strings.Contains(d, "secret") || !strings.Contains(d, "X-User-Auth-Token: [redacted]") {
		t.Fatalf("token not redacted:\n%s", d)
	}
	if more, _ := readNetLog(next); len(more) != 0 {
		t.Fatalf("reread returned %d entries", len(more))
	}
}
