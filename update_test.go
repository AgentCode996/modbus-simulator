package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestVersionCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"v1.0.10", "1.0.9", 1}, {"v1.0.1", "1.0.1", 0}, {"1.2.0", "2.0.0", -1}, {"2.0.0", "1.99.99", 1}} {
		n, e := compareVersion(c.a, c.b)
		if n != c.want || e != nil {
			t.Fatal(c, n, e)
		}
	}
	for _, s := range []string{"v1.0.1-beta", "v01.2.3", "1.2", "v999999999999.2.3", "v1.0.1/evil"} {
		if _, e := compareVersion(s, version); e == nil {
			t.Fatal("invalid accepted", s)
		}
	}
}
func fixture(b []byte) githubRelease {
	sum := sha256.Sum256(b)
	tag := "v1.0.4"
	name := "ModbusStudio-" + tag + "-Windows-x64.zip"
	return githubRelease{Tag: tag, Body: "中文更新说明", Assets: []releaseAsset{{Name: name, URL: repoURL + "/releases/download/" + tag + "/" + name, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: int64(len(b)), State: "uploaded"}}}
}
func TestReleaseValidation(t *testing.T) {
	b := []byte("fake zip")
	r := fixture(b)
	v, a, e := validateRelease(r, version)
	if e != nil || !v.Available || v.Latest != "1.0.4" || a.Name != v.Asset {
		t.Fatal(v, a, e)
	}
	v, _, e = validateRelease(r, "1.0.4")
	if e != nil || v.Available {
		t.Fatal(v, e)
	}
	for _, mutate := range []func(*githubRelease){func(x *githubRelease) { x.Draft = true }, func(x *githubRelease) { x.Prerelease = true }, func(x *githubRelease) { x.Assets[0].Digest = "" }, func(x *githubRelease) { x.Assets[0].URL = "https://example.com/fake.zip" }, func(x *githubRelease) { x.Assets[0].Size = maxUpdateBytes + 1 }, func(x *githubRelease) { x.Assets = append(x.Assets, x.Assets[0]) }} {
		r := fixture(b)
		mutate(&r)
		if _, _, e := validateRelease(r, version); e == nil {
			t.Fatal("bad release accepted")
		}
	}
}

type roundFunc func(*http.Request) (*http.Response, error)

func (f roundFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func mockClient(rel githubRelease, data []byte) *http.Client {
	return &http.Client{Transport: roundFunc(func(req *http.Request) (*http.Response, error) {
		var b []byte
		if req.URL.String() == latestURL {
			b, _ = json.Marshal(rel)
		} else if req.URL.String() == rel.Assets[0].URL {
			b = data
		} else {
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b)), Request: req}, nil
	})}
}
func TestVerifiedDownload(t *testing.T) {
	data := []byte("synthetic zip bytes")
	r := fixture(data)
	a := r.Assets[0]
	v, b, e := verifiedDownload(context.Background(), mockClient(r, data), "1.0.4", a.Digest)
	if e != nil || !bytes.Equal(data, b) || !v.Available {
		t.Fatal(v, b, e)
	}
	for _, data2 := range [][]byte{[]byte("different bytes!!!"), append(bytes.Clone(data), 0), data[:2]} {
		if _, b, e := verifiedDownload(context.Background(), mockClient(r, data2), "1.0.4", a.Digest); e == nil || b != nil {
			t.Fatal("corrupt download accepted")
		}
	}
	for _, expected := range []string{"1.0.1", "1.0.5"} {
		if _, _, e := verifiedDownload(context.Background(), mockClient(r, data), expected, a.Digest); e == nil {
			t.Fatal("unconfirmed version accepted")
		}
	}
}
func TestRedirectPolicy(t *testing.T) {
	for _, s := range []string{"https://github.com/a", "https://release-assets.githubusercontent.com/a?x=y", "https://api.github.com/a", "https://objects.githubusercontent.com/a"} {
		u, _ := url.Parse(s)
		if !allowedUpdateHost(u) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"http://github.com/a", "https://github.com.evil.com/a", "https://user@github.com/a", "https://github.com:1234/a", "https://127.0.0.1/a"} {
		u, _ := url.Parse(s)
		if allowedUpdateHost(u) {
			t.Fatal(s)
		}
	}
}
func TestPreference(t *testing.T) {
	a := newApp()
	a.prefPath = t.TempDir() + "/settings/prefs.json"
	if e := a.savePreference(false); e != nil || a.autoUpdate {
		t.Fatal(e)
	}
	if e := a.savePreference(true); e != nil || !a.autoUpdate {
		t.Fatal(e)
	}
}

func TestOfficialManifestFallback(t *testing.T) {
	data := []byte("verified official asset")
	rel := fixture(data)
	a := rel.Assets[0]
	for _, bad := range []bool{false, true} {
		c := &http.Client{Transport: roundFunc(func(req *http.Request) (*http.Response, error) {
			status := 200
			hd := make(http.Header)
			var b []byte
			switch req.URL.String() {
			case repoURL + "/releases/latest":
				status = 302
				hd.Set("Location", repoURL+"/releases/tag/"+rel.Tag)
			case latestURL:
				status = 403
			case repoURL + "/releases/download/" + rel.Tag + "/update.json":
				m := UpdateManifest{1, rel.Tag, a.Name, a.Size, a.Digest}
				if bad {
					m.Digest = "sha256:bad"
				}
				b, _ = json.Marshal(m)
			case a.URL:
				b = data
			default:
				status = 404
			}
			return &http.Response{StatusCode: status, Header: hd, Body: io.NopCloser(bytes.NewReader(b)), Request: req}, nil
		}), CheckRedirect: func(r *http.Request, via []*http.Request) error { return nil }}
		v, b, e := verifiedDownload(context.Background(), c, "1.0.4", a.Digest)
		if bad {
			if e == nil || b != nil {
				t.Fatal("bad manifest accepted")
			}
		} else if e != nil || !bytes.Equal(b, data) || !v.Available {
			t.Fatal(v, b, e)
		}
	}
}
func TestCurrentReleaseNoAPI(t *testing.T) {
	requests := 0
	c := &http.Client{Transport: roundFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.String() != repoURL+"/releases/latest" {
			t.Fatal("unexpected request", req.URL)
		}
		h := make(http.Header)
		h.Set("Location", repoURL+"/releases/tag/v"+version)
		return &http.Response{StatusCode: 302, Header: h, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})}
	v, _, e := latestRelease(context.Background(), c, version)
	if e != nil || v.Available || v.Latest != version || requests != 1 {
		t.Fatal(v, e, requests)
	}
}
