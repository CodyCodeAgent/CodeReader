package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
)

func TestLANSettings(t *testing.T) {
	local, err := lanAccess("", 0, "")
	if err != nil || local.address.IsValid() {
		t.Fatalf("unexpected LAN listener: %v %v", local, err)
	}
	for _, tc := range []struct {
		ip     string
		port   int
		cookie string
	}{
		{"", 3030, "session"}, {"0.0.0.0", 3030, "session"}, {"127.0.0.1", 3030, "session"},
		{"203.0.113.1", 3030, "session"}, {"10.0.0.8", 0, "session"}, {"10.0.0.8", 3030, ""},
		{"10.0.0.8", 3030, "bad name"},
	} {
		if _, err := lanAccess(tc.ip, tc.port, tc.cookie); err == nil {
			t.Errorf("invalid settings accepted: %v", tc)
		}
	}
}

func TestLANAccess(t *testing.T) {
	const host = "10.0.0.8:8787"
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/" || r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Forwarded-For") != "" {
			t.Error("login check forwarded request details")
		}
		switch r.Header.Get("Cookie") {
		case "demo_session=valid":
			w.WriteHeader(200)
		case "", "demo_session=expired":
			w.WriteHeader(401)
		case "demo_session=redirect":
			http.Redirect(w, r, "/login", 302)
		default:
			t.Error("unrelated cookies sent to login server")
			w.WriteHeader(400)
		}
	}))
	defer auth.Close()
	port := auth.Listener.Addr().(*net.TCPAddr).Port
	rule, err := lanAccess("10.0.0.8", port, "demo_session")
	if err != nil {
		t.Fatal(err)
	}
	rule.address = netip.MustParseAddrPort(host)
	a, _ := fixture(t)
	lan := a.readerHandler(rule)
	const workspace = "/api/workspace"
	const client = "192.168.9.42:3412"
	check := func(handler http.Handler, dst, peer, method, path, session, origin string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, "http://"+dst+path, nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Reader", "1")
		req.Header.Set("X-Forwarded-For", "10.0.0.1")
		req.Header.Set("Authorization", "ignored")
		req.AddCookie(&http.Cookie{Name: "other", Value: "unrelated"})
		if session != "" {
			req.AddCookie(&http.Cookie{Name: "demo_session", Value: session})
		}
		if origin != "" {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%s %s from %s: got %d, want %d", method, path, peer, w.Code, want)
		}
		if want == 401 && w.Header().Get("X-Reader-Login-Port") != strconv.Itoa(port) {
			t.Error("missing login port")
		}
	}
	check(lan, host, client, "GET", "/", "", "", 200)
	for _, path := range []string{workspace, "/api/directories", "/api/file?path=main.go", "/api/search", "/api/comments"} {
		check(lan, host, client, "GET", path, "", "", 401)
	}
	check(lan, host, client, "POST", workspace, "", "http://"+host, 401)
	for _, path := range []string{"/api/comments", "/api/comments/status"} {
		check(lan, host, client, "POST", path, "", "http://"+host, 401)
		check(lan, host, client, "POST", path, "valid", "http://elsewhere.invalid", 403)
	}
	check(lan, host, client, "POST", workspace, "valid", "http://elsewhere.invalid", 403)
	check(lan, host, client, "GET", workspace, "expired", "", 401)
	check(lan, host, client, "GET", workspace, "redirect", "", 503)
	for _, peer := range []string{client, "10.85.7.1:5512", "172.28.1.2:4321"} {
		check(lan, host, peer, "GET", workspace+"?repo=sample", "valid", "", 200)
	}
	check(lan, host, "203.0.113.7:3456", "GET", workspace, "valid", "", 403)
	check(lan, "localhost:8787", client, "GET", workspace, "valid", "", 403)
	check(lan, "10.0.0.8:1234", client, "GET", workspace, "valid", "", 403)
	check(a.handler(), host, client, "GET", workspace, "", "", 403)
	auth.Close()
	check(lan, host, client, "GET", workspace, "valid", "", 503)
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("session sent to public endpoint")
		}
		w.WriteHeader(200)
	}))
	defer public.Close()
	rule.authPort = public.Listener.Addr().(*net.TCPAddr).Port
	check(a.readerHandler(rule), host, client, "GET", workspace, "valid", "", 503)
}
