package web

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// People type http:// (or leave it off, and the browser picks it). A TLS connection starts with a handshake record
// (0x16); anything else on an HTTPS port is plain HTTP, answered with a redirect to the same address over HTTPS.
type httpsOnly struct {
	net.Listener
	conns chan net.Conn
	errc  chan error
	done  chan struct{}
	once  sync.Once
}

// Close also lets go of a connection that was being handed over when the server stopped (a page relay's port
// closes when its modem goes).
func (h *httpsOnly) Close() error {
	h.once.Do(func() { close(h.done) })
	return h.Listener.Close()
}

// redirectPlainHTTP wraps a listener for ServeTLS: TLS connections go through, plain HTTP ones get a redirect.
func redirectPlainHTTP(l net.Listener) net.Listener {
	h := &httpsOnly{Listener: l, conns: make(chan net.Conn), errc: make(chan error, 1), done: make(chan struct{})}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				h.errc <- err
				return
			}
			go h.sort(c) // peeked off the accept loop: a client that sends nothing holds up no one else
		}
	}()
	return h
}

func (h *httpsOnly) sort(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReader(c)
	first, err := br.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	if first[0] == 0x16 {
		select {
		case h.conns <- &peekedConn{Conn: c, r: br}:
		case <-h.done:
			c.Close()
		}
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	writeRedirect(c, httpsURL(req.Host, "", req.URL.RequestURI()))
}

func (h *httpsOnly) Accept() (net.Conn, error) {
	select {
	case c := <-h.conns:
		return c, nil
	case <-h.done:
		return nil, net.ErrClosed
	case err := <-h.errc:
		h.errc <- err // every later Accept fails the same way
		return nil, err
	}
}

type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (p *peekedConn) Read(b []byte) (int, error) { return p.r.Read(b) }

var hostHeader = regexp.MustCompile(`^[A-Za-z0-9.:\[\]-]{1,255}$`)

// httpsURL is where a plain request for host goes: port "" keeps the host's own (the HTTPS port it came in on);
// a port replaces it (port 80's redirect, to the dashboard's port). "" when the host is not a host name.
func httpsURL(host, port, uri string) string {
	if !hostHeader.MatchString(host) {
		return ""
	}
	if port != "" {
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if port == "443" {
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
		} else {
			host = net.JoinHostPort(host, port)
		}
	}
	if !strings.HasPrefix(uri, "/") {
		uri = "/"
	}
	return "https://" + host + uri
}

func writeRedirect(c net.Conn, to string) {
	if to == "" {
		fmt.Fprint(c, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	body := "This page is served over HTTPS: " + to + "\n"
	fmt.Fprintf(c, "HTTP/1.1 308 Permanent Redirect\r\nLocation: %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", to, len(body), body)
}

// portRedirect answers plain HTTP on port 80 with a redirect to the dashboard's HTTPS port.
func portRedirect(dashPort string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to := httpsURL(r.Host, dashPort, r.URL.RequestURI())
		if to == "" {
			http.Error(w, "bad host", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, to, http.StatusPermanentRedirect)
	})
}
