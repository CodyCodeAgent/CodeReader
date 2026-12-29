package main

import (
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"
)

// Each listener has its own policy. A loopback Host header on the LAN
// listener must never opt the caller into the local policy.
type access struct {
	address  netip.AddrPort
	authPort int
	cookie   string
}

func lanAccess(ip string, port int, cookie string) (access, error) {
	if ip == "" && port == 0 && cookie == "" {
		return access{}, nil
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4() || !addr.IsPrivate() {
		return access{}, errors.New("-lan-ip 须为开发机的私有 IPv4 地址")
	}
	if port < 1 || port > 65535 || (&http.Cookie{Name: cookie}).Valid() != nil {
		return access{}, errors.New("开启内网入口须配置 -auth-port 和 -auth-cookie")
	}
	return access{address: netip.AddrPortFrom(addr, 0), authPort: port, cookie: cookie}, nil
}

func (rule access) allowed(r *http.Request) bool {
	if !rule.address.IsValid() {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	}
	// Use the actual TCP peer, not client-supplied forwarding headers.
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && r.Host == rule.address.String() && peer.Addr().Is4() && peer.Addr().IsPrivate()
}

// Keep session checks on this machine. Never follow redirects, use an
// environment proxy, or send any other cookies, headers or source paths.
var sessionClient = &http.Client{
	Transport:     &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: time.Minute},
	Timeout:       2 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (rule access) check(r *http.Request, cookie *http.Cookie) int {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(rule.authPort)+"/", nil)
	if err != nil {
		return 0
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := sessionClient.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 32<<10))
	return resp.StatusCode
}

func (rule access) authorize(w http.ResponseWriter, r *http.Request) bool {
	cookie, err := r.Cookie(rule.cookie)
	if err == nil && cookie.Value != "" {
		// The check endpoint must reject anonymous requests. A public page
		// or a login service restarted without auth must not grant access.
		if rule.check(r, nil) != http.StatusUnauthorized {
			http.Error(w, "登录服务不可用或未启用身份验证", http.StatusServiceUnavailable)
			return false
		}
		switch rule.check(r, cookie) {
		case http.StatusOK:
			return true
		case http.StatusUnauthorized:
		default:
			http.Error(w, "登录服务不可用，请稍后重试", http.StatusServiceUnavailable)
			return false
		}
	}
	w.Header().Set("X-Reader-Login-Port", strconv.Itoa(rule.authPort))
	http.Error(w, "请先登录开发工作台，再返回此页。", http.StatusUnauthorized)
	return false
}

func (a *app) serve(port uint16, lan access) error {
	local, err := net.Listen("tcp4", netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port).String())
	if err != nil {
		return err
	}
	defer local.Close()
	if lan.address.IsValid() {
		// If port zero was requested, use the same assigned port for both.
		lan.address = netip.AddrPortFrom(lan.address.Addr(), local.Addr().(*net.TCPAddr).AddrPort().Port())
		remote, err := net.Listen("tcp4", lan.address.String())
		if err != nil {
			return err
		}
		defer remote.Close()
		go func() {
			if err := serveReader(remote, a.readerHandler(lan)); err != nil {
				log.Printf("内网入口停止: %v", err)
			}
		}()
	}
	return serveReader(local, a.handler())
}

func serveReader(ln net.Listener, handler http.Handler) error {
	srv := http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: time.Minute}
	log.Printf("Code Reader   http://%s", ln.Addr())
	return srv.Serve(ln)
}
