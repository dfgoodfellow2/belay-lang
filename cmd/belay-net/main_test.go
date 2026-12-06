package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestForbiddenRanges(t *testing.T) {
	cases := []struct {
		ip   string
		bad  bool
		want string
	}{
		{"127.0.0.1", true, "loopback"},
		{"10.1.2.3", true, "private range"},
		{"192.168.1.1", true, "private range"},
		{"169.254.169.254", true, "link-local"},
		{"8.8.8.8", false, ""},
	}
	for _, tc := range cases {
		bad, why := forbidden(net.ParseIP(tc.ip))
		if bad != tc.bad || (tc.bad && !strings.Contains(why, tc.want)) {
			t.Fatalf("forbidden(%s) = %v %q, want %v %q", tc.ip, bad, why, tc.bad, tc.want)
		}
	}
}

func buildArgs(host, path string, max, conn, total int64, body string) map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	put := func(k string, v any) { b, _ := json.Marshal(v); m[k] = b }
	put("host", host)
	put("path", path)
	put("method", "GET")
	put("max_response_bytes", max)
	put("connect_timeout_ms", conn)
	put("total_timeout_ms", total)
	put("body", body)
	return m
}

func TestRequestRefusesLoopbackNamingAddress(t *testing.T) {
	allowLoopback = false
	res := doRequest(buildArgs("127.0.0.1:1", "/", 1024, 100, 200, ""))
	if !res.Refused || !strings.Contains(res.Reason, "127.0.0.1") {
		t.Fatalf("loopback = %+v, want refused naming 127.0.0.1", res)
	}
}

func TestRequestRefusesMetadata(t *testing.T) {
	allowLoopback = false
	res := doRequest(buildArgs("169.254.169.254", "/latest/meta-data", 1024, 100, 200, ""))
	if !res.Refused || !strings.Contains(res.Reason, "169.254.169.254") {
		t.Fatalf("metadata = %+v, want refused naming the address", res)
	}
}

// serve starts a hermetic TLS server reachable through the loopback escape.
func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	allowLoopback = true
	testSkipTLSVerify = true
	srv := httptest.NewTLSServer(h)
	t.Cleanup(func() { srv.Close(); allowLoopback = false; testSkipTLSVerify = false })
	return strings.TrimPrefix(srv.URL, "https://")
}

func TestRequestRoundTrip(t *testing.T) {
	host := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"ok":true}`)) })
	res := doRequest(buildArgs(host, "/x", 1024, 500, 2000, ""))
	if res.Refused || res.Status != 200 || res.Body != `{"ok":true}` {
		t.Fatalf("round-trip = %+v, want 200 body", res)
	}
	if len(res.Resolved) == 0 {
		t.Fatal("resolved-address record is empty")
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	host := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	res := doRequest(buildArgs(host, "/x", 1024, 500, 2000, ""))
	if res.Refused {
		t.Fatalf("redirect = %+v, want the 3xx returned", res)
	}
	if res.Status != http.StatusFound {
		t.Fatalf("status = %d, want 302 returned (not followed)", res.Status)
	}
}

func TestCapRefusedMidBody(t *testing.T) {
	host := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("x", 100)))
	})
	res := doRequest(buildArgs(host, "/x", 10, 500, 2000, ""))
	if !res.Refused || !strings.Contains(res.Reason, "max_response_bytes") {
		t.Fatalf("cap = %+v, want refused over the cap", res)
	}
}

func TestTimeoutRefused(t *testing.T) {
	host := serve(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		w.Write([]byte("late"))
	})
	res := doRequest(buildArgs(host, "/x", 1024, 50, 50, ""))
	if !res.Refused || !strings.Contains(res.Reason, "transport") {
		t.Fatalf("timeout = %+v, want a transport refusal", res)
	}
}

// F-J: the forbidden() widening — each range refused, naming it.
func TestForbiddenWidened(t *testing.T) {
	allowLoopback = false
	cases := []struct{ ip, want string }{
		{"100.64.0.1", "CGNAT"},
		{"64:ff9b::1", "NAT64"},
		{"0.1.2.3", "0.0.0.0/8"},
		{"2002::1", "6to4"},
		{"fec0::1", "site-local"},
		{"224.0.0.1", "multicast"},
	}
	for _, tc := range cases {
		bad, why := forbidden(net.ParseIP(tc.ip))
		if !bad || !strings.Contains(why, tc.want) {
			t.Fatalf("forbidden(%s) = %v %q, want refused naming %q", tc.ip, bad, why, tc.want)
		}
	}
}

// F-H: an overflowing cap is refused, not wrapped to an empty 200.
func TestCapCeilingRefused(t *testing.T) {
	allowLoopback = false
	res := doRequest(buildArgs("127.0.0.1:1", "/", 1<<50, 100, 200, ""))
	if !res.Refused || !strings.Contains(res.Reason, "out of range") {
		t.Fatalf("huge cap = %+v, want refused out of range", res)
	}
}
