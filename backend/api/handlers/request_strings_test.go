package handlers

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"unsafe"

	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
)

// What outlives a request is copied from it: the server reuses a request's buffers for the
// next one, so a string that still points into them would change with it. A session made from
// a form body keeps its company whatever the connection sends next.
func TestSessionKeepsItsCompanyAfterTheRequest(t *testing.T) {
	s := newSessionServer(t)
	ln, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.app.Listener(ln) }()
	t.Cleanup(func() { _ = s.app.Shutdown() })
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Transport: &http.Transport{MaxConnsPerHost: 1}}
	defer client.CloseIdleConnections()
	base := "http://" + ln.Addr().String()
	post := func(path string, form string) int {
		resp, err := client.Post(base+path, "application/x-www-form-urlencoded", strings.NewReader(form))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	who := func() string {
		resp, err := client.Get(base + "/who")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	login := url.Values{"Company": {"alpha"}, "UserID": {"KARI"}, "Password": {"long-secret-1"}}.Encode()
	if status := post("/api/auth/login", login); status != 200 {
		t.Fatalf("login: %d", status)
	}
	if got := who(); got != "alpha with roles" {
		t.Fatalf("logged in: %q", got)
	}
	post("/api/auth/language", "Company=gamma&x=1")
	if got := who(); got != "alpha with roles" {
		t.Errorf("after the next form request: %q, want alpha", got)
	}
	if status := post("/api/auth/company", "Company=beta"); status != 200 {
		t.Fatalf("company: %d", status)
	}
	post("/api/auth/language", "Company=zeta")
	if got := who(); got != "beta with roles" {
		t.Errorf("after a company change and the next form request: %q, want beta", got)
	}
}

// The login guard's keys and the address the limits count by are copies, too.
func TestGuardKeysAreCopies(t *testing.T) {
	buffer := []byte("KARI-ONE")
	text := unsafe.String(&buffer[0], len(buffer))
	user, address := loginKey(text), middleware.AddressKey(text)
	copy(buffer, "KARI-TWO")
	if user != "KARI-ONE" || address != "KARI-ONE" {
		t.Errorf("the keys changed with the buffer: %q, %q", user, address)
	}
}
