// Command belay-net is Belay's production network foreign, `go.net` (NET-2).
// It speaks the harness protocol exactly like `go.sqlite` and `go.auth_core`:
//
//	{"op":"call","fn":"go.net","args":{"op":".request","host":"...","path":"...","method":"GET","body":"","max_response_bytes":1048576,"connect_timeout_ms":2000,"total_timeout_ms":8000}}
//	{"ok":true,"result":{"status":200,"body":"...","resolved":["203.0.113.5"],"refused":false}}
//
// One request per process invocation, one JSON response on stdout. The kernel
// declares the policy (host allow-list at check time, caps/timeouts on the
// capability); the foreign ENFORCES it:
//
//   - resolve-once: resolve the host, then check EVERY resolved address before
//     connecting;
//   - range check: refuse private (RFC 1918), loopback, link-local (169.254,
//     incl. the cloud metadata endpoint), multicast, and unspecified addresses
//     NAMING the address;
//   - connect to the RESOLVED address (the hostname survives only for Host/SNI/
//     certificate verification) — the DNS-rebinding/TOCTOU defense;
//   - redirects are NOT followed: a redirect is returned as a response for the
//     caller to see (http.ErrUseLastResponse);
//   - TLS verifies against the ORIGINAL hostname;
//   - the response body is capped DURING read (refused mid-body, never
//     truncated silently);
//   - the connect/total deadlines are enforced.
//
// There is no password/token here. The transport uses Go's stdlib TLS: the TCB
// is the foreign's, audited, not the vendored C (docs/GRAMMAR.md).
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type request struct {
	Op   string                     `json:"op"`
	Fn   string                     `json:"fn"`
	Args map[string]json.RawMessage `json:"args"`
}

// result is the transport evidence. A refusal is `refused:true` with a reason
// (the kernel maps it to NetError.refused); a 2xx/other status is `status` with
// the body. `resolved` records the addresses the request was pinned to (audit).
type result struct {
	Status   int      `json:"status"`
	Body     string   `json:"body"`
	Resolved []string `json:"resolved,omitempty"`
	Refused  bool     `json:"refused,omitempty"`
	Reason   string   `json:"reason,omitempty"`
}

type response struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// allowLoopback is a TEST-ONLY escape so the refusal logic and a real 2xx/
// redirect/cap can be exercised hermetically against httptest. Production keeps
// it false (the range check refuses loopback).
var allowLoopback bool

// testSkipTLSVerify lets a hermetic httptest TLS server be reached in tests.
// Production keeps it false (TLS verifies against the original hostname).
var testSkipTLSVerify bool

func main() {
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadBytes('\n')
	if err != nil && strings.TrimSpace(string(line)) == "" {
		emit(response{Error: "protocol: no request on stdin"})
		return
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		emit(response{Error: "protocol: invalid request"})
		return
	}
	if req.Op != "call" {
		emit(response{Error: "protocol: unknown op"})
		return
	}
	op := strings.TrimPrefix(argString(req.Args, "op"), ".")
	if op != "request" {
		emit(response{Error: "protocol: unknown net op `" + op + "`"})
		return
	}
	emit(response{OK: true, Result: doRequest(req.Args)})
}

func emit(r response) {
	b, _ := json.Marshal(r)
	fmt.Println(string(b))
}

// doRequest is the policy-enforcing transport. It never panics; every refusal
// is a value.
func doRequest(args map[string]json.RawMessage) result {
	host := argString(args, "host")
	path := argString(args, "path")
	method := argString(args, "method")
	if method == "" {
		method = "GET"
	}
	body := argString(args, "body")
	maxBytes := argInt(args, "max_response_bytes")
	connectMS := argInt(args, "connect_timeout_ms")
	totalMS := argInt(args, "total_timeout_ms")
	if host == "" {
		return result{Refused: true, Reason: "empty host"}
	}
	if maxBytes <= 0 || connectMS <= 0 || totalMS <= 0 {
		return result{Refused: true, Reason: "net policy missing (max_response_bytes/connect_timeout_ms/total_timeout_ms must be positive)"}
	}
	// F-H: the cap must fit the reader arithmetic (the LimitReader uses max+1).
	// Refuse a degenerate/overflowing cap rather than wrapping to an empty 200.
	if maxBytes > 1<<40 {
		return result{Refused: true, Reason: "max_response_bytes out of range"}
	}

	// Split the host from its port (the URL keeps the host:port; DNS resolves
	// the bare hostname).
	hostname, port, herr := net.SplitHostPort(host)
	if herr != nil {
		hostname, port = host, "443"
	}

	// RESOLVE-ONCE, then check every address.
	ips, rerr := net.DefaultResolver.LookupIPAddr(context.Background(), hostname)
	if rerr != nil || len(ips) == 0 {
		return result{Refused: true, Reason: "cannot resolve " + host}
	}
	resolved := make([]string, 0, len(ips))
	for _, a := range ips {
		resolved = append(resolved, a.IP.String())
		if bad, why := forbidden(a.IP); bad {
			return result{Refused: true, Resolved: resolved,
				Reason: "refused " + a.IP.String() + ": " + why}
		}
	}

	// Connect to the RESOLVED address; the hostname survives only for TLS.
	dialIP := ips[0].IP.String()
	dialer := &net.Dialer{Timeout: time.Duration(connectMS) * time.Millisecond}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, net.JoinHostPort(dialIP, port))
		},
		TLSClientConfig: &tls.Config{ServerName: hostname, InsecureSkipVerify: testSkipTLSVerify},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   time.Duration(totalMS) * time.Millisecond,
		// Redirects are NOT followed: return the 3xx to the caller.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	url := "https://" + host + path
	req, nerr := http.NewRequest(method, url, strings.NewReader(body))
	if nerr != nil {
		return result{Refused: true, Resolved: resolved, Reason: "bad request: " + nerr.Error()}
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, derr := client.Do(req)
	if derr != nil {
		return result{Refused: true, Resolved: resolved, Reason: "transport: " + derr.Error()}
	}
	defer resp.Body.Close()

	// Cap DURING read: read at most max+1; over the cap is a refusal.
	limited := io.LimitReader(resp.Body, maxBytes+1)
	data, rerr2 := io.ReadAll(limited)
	if rerr2 != nil {
		return result{Refused: true, Resolved: resolved, Reason: "read: " + rerr2.Error()}
	}
	if int64(len(data)) > maxBytes {
		return result{Refused: true, Resolved: resolved,
			Reason: "response body exceeds max_response_bytes " + strconv.FormatInt(maxBytes, 10)}
	}
	return result{Status: resp.StatusCode, Body: string(data), Resolved: resolved}
}

// forbidden reports whether an address is off-limits and why.
func forbidden(ip net.IP) (bool, string) {
	if ip.IsLoopback() && !allowLoopback {
		return true, "loopback"
	}
	if ip.IsPrivate() {
		return true, "private range"
	}
	// F-J: check multicast BEFORE the link-local label (224.0.0.0/24 is
	// link-local multicast, but the label must say multicast, not IMDS).
	if ip.IsMulticast() {
		return true, "multicast"
	}
	if ip.IsLinkLocalUnicast() {
		return true, "link-local (metadata/IMDS)"
	}
	if ip.IsLinkLocalMulticast() {
		return true, "link-local multicast"
	}
	if ip.IsUnspecified() {
		return true, "unspecified"
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 {
			return true, "0.0.0.0/8"
		}
		// CGNAT 100.64.0.0/10
		if ip4[0] == 100 && (ip4[1]&0xC0) == 64 {
			return true, "CGNAT 100.64.0.0/10"
		}
	}
	if ip.To4() == nil {
		if ip16 := ip.To16(); ip16 != nil {
			// NAT64 64:ff9b::/96
			if ip16[0] == 0x00 && ip16[1] == 0x64 && ip16[2] == 0xff && ip16[3] == 0x9b {
				return true, "NAT64 64:ff9b::/96"
			}
			// 6to4 2002::/16
			if ip16[0] == 0x20 && ip16[1] == 0x02 {
				return true, "6to4 2002::/16"
			}
			// deprecated site-local fec0::/10
			if ip16[0] == 0xfe && (ip16[1]&0xC0) == 0xc0 {
				return true, "site-local fec0::/10"
			}
		}
	}
	return false, ""
}

func argString(args map[string]json.RawMessage, key string) string {
	raw, ok := args[key]
	if !ok {
		return ""
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func argInt(args map[string]json.RawMessage, key string) int64 {
	raw, ok := args[key]
	if !ok {
		return 0
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return int64(f)
	}
	return 0
}
