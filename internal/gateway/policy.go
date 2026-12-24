// SPDX-License-Identifier: Apache-2.0

// The Content-Security-Policy (ADR 0025). Sandboxes supply content the web UI shows, so the
// browser is told to reach nothing but this server.

package gateway

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	cspHeader = "Content-Security-Policy"

	// mermaidFrameScript is the hash of the script of the frame Paseo draws Mermaid diagrams
	// in, which inherits the page's policy. test/mermaid-hash.sh checks it against the pinned
	// Paseo release.
	mermaidFrameScript = "'sha256-Mue9orFIP3fKboz0jd8Bp4Z1PUGTXbYK+Eak2Tw56dc='"

	// maxPage bounds a page read for its hashes, packed and unpacked. Paseo's is a few KiB.
	maxPage = 1 << 20
)

// errPage marks a page of the home server for which no policy can be made.
var errPage = errors.New("gateway: cannot make a Content-Security-Policy for this page")

// policy lets a page run scripts from this server and those with the given hashes. host, if
// set, is the public host name: older WebKit does not count its WebSockets as 'self'.
// formAction is off beside a policy of the home server's: its sign-in pages have none, since
// browsers apply it to the redirect that follows the form, which leads to the client.
func policy(host string, hashes []string, formAction bool) string {
	script := strings.Join(append(append([]string{"'self'", "'unsafe-eval'"}, hashes...), mermaidFrameScript), " ")
	connect := "'self' data: blob:"
	if host != "" {
		connect += " wss://" + host
	}
	p := "default-src 'self'; script-src " + script + "; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
		"font-src 'self' data:; media-src 'self' data: blob:; connect-src " + connect + "; worker-src 'self' blob:; " +
		"frame-src data: blob:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"
	if formAction {
		p += "; form-action 'self'"
	}
	return p
}

// askWhole has a request that may get a page answered with all of it, readable: a 304 or a
// part would leave the browser with a stored body and no policy that fits it.
func askWhole(h http.Header) {
	if h.Get("Sec-Fetch-Mode") != "navigate" && !strings.Contains(h.Get("Accept"), "text/html") {
		return
	}
	for _, name := range []string{"If-None-Match", "If-Modified-Since", "Range", "If-Range"} {
		h.Del(name)
	}
	h.Set("Accept-Encoding", "identity")
}

// isPage reports whether the response has a body that a browser may show as a page.
func isPage(res *http.Response) bool {
	switch res.StatusCode {
	case http.StatusSwitchingProtocols, http.StatusNoContent, http.StatusNotModified:
		return false
	}
	media, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	disposition, _, _ := strings.Cut(res.Header.Get("Content-Disposition"), ";")
	return res.Request.Method != http.MethodHead && strings.EqualFold(strings.TrimSpace(media), "text/html") &&
		!strings.EqualFold(strings.TrimSpace(disposition), "attachment")
}

// setPolicy adds the policy to a response of the home server.
func setPolicy(res *http.Response, host string) error {
	// A 304 updates the stored headers: the stored policy fits the stored body, ours would not.
	if res.StatusCode == http.StatusNotModified {
		return nil
	}
	var hashes []string
	if isPage(res) {
		var err error
		if hashes, err = readHashes(res); err != nil {
			return fmt.Errorf("%w: %w", errPage, err)
		}
		// The next one may have other scripts.
		res.Header.Del("ETag")
		res.Header.Del("Last-Modified")
		res.Header.Set("Cache-Control", "no-store")
	}
	res.Header.Add(cspHeader, policy(host, hashes, len(res.Header.Values(cspHeader)) == 0))
	return nil
}

// readHashes reads the page, leaves it in the response as it was and returns the hashes of
// its inline scripts.
func readHashes(res *http.Response) ([]string, error) {
	raw, err := readLimited(res.Body)
	if err != nil {
		return nil, err
	}
	_ = res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(raw))

	body := raw
	switch enc := strings.Join(res.Header.Values("Content-Encoding"), ","); strings.ToLower(enc) {
	case "", "identity":
	case "gzip":
		z, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		if body, err = readLimited(z); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("content encoding %q", enc)
	}
	return inlineScripts(body)
}

func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxPage+1))
	if err == nil && len(b) > maxPage {
		err = errors.New("the page is too large")
	}
	return b, err
}

func inlineScripts(page []byte) ([]string, error) {
	// The browser hashes what it decoded.
	if !utf8.Valid(page) {
		return nil, errors.New("the page is not UTF-8")
	}
	var hashes []string
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			if !errors.Is(z.Err(), io.EOF) {
				return nil, z.Err()
			}
			return hashes, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			if string(name) != "script" {
				continue
			}
			external := false
			for more {
				var key []byte
				key, _, more = z.TagAttr()
				external = external || string(key) == "src"
			}
			if !external && z.Next() == html.TextToken {
				sum := sha256.Sum256(z.Text())
				hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
			}
		}
	}
}
