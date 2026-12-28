package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const version = "1.0.1"
const repoURL = "https://github.com/AgentCode996/modbus-simulator"
const latestURL = "https://api.github.com/repos/AgentCode996/modbus-simulator/releases/latest"
const maxUpdateBytes = 64 * 1024 * 1024

var stableVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

type releaseAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
	State  string `json:"state"`
}
type githubRelease struct {
	Tag        string         `json:"tag_name"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Body       string         `json:"body"`
	Assets     []releaseAsset `json:"assets"`
}
type UpdateInfo struct {
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	Available  bool   `json:"available"`
	Notes      string `json:"notes"`
	Asset      string `json:"asset"`
	Digest     string `json:"digest"`
	Size       int64  `json:"size"`
	ReleaseURL string `json:"releaseURL"`
}

func versionParts(s string) ([3]int, error) {
	var out [3]int
	m := stableVersion.FindStringSubmatch(s)
	if m == nil {
		return out, fmt.Errorf("无效正式版本号")
	}
	for i := 0; i < 3; i++ {
		v, e := strconv.Atoi(m[i+1])
		if e != nil {
			return out, e
		}
		out[i] = v
	}
	return out, nil
}
func compareVersion(a, b string) (int, error) {
	x, e := versionParts(a)
	if e != nil {
		return 0, e
	}
	y, e := versionParts(b)
	if e != nil {
		return 0, e
	}
	for i := range x {
		if x[i] < y[i] {
			return -1, nil
		}
		if x[i] > y[i] {
			return 1, nil
		}
	}
	return 0, nil
}
func validateRelease(r githubRelease, current string) (UpdateInfo, releaseAsset, error) {
	v := UpdateInfo{Current: current, Latest: strings.TrimPrefix(r.Tag, "v"), ReleaseURL: repoURL + "/releases"}
	if r.Draft || r.Prerelease || !strings.HasPrefix(r.Tag, "v") {
		return v, releaseAsset{}, fmt.Errorf("不是正式发行版")
	}
	cmp, e := compareVersion(r.Tag, current)
	if e != nil {
		return v, releaseAsset{}, e
	}
	v.ReleaseURL = repoURL + "/releases/tag/" + r.Tag
	v.Notes = r.Body
	if len(v.Notes) > 16000 {
		v.Notes = string([]rune(v.Notes)[:min(len([]rune(v.Notes)), 8000)])
	}
	if cmp <= 0 {
		return v, releaseAsset{}, nil
	}
	v.Available = true
	name := "ModbusStudio-" + r.Tag + "-Windows-x64.zip"
	expected := repoURL + "/releases/download/" + r.Tag + "/" + name
	var chosen releaseAsset
	count := 0
	for _, a := range r.Assets {
		if a.Name == name {
			chosen = a
			count++
		}
	}
	if count != 1 || chosen.URL != expected || chosen.State != "uploaded" || chosen.Size <= 0 || chosen.Size > maxUpdateBytes {
		return v, releaseAsset{}, fmt.Errorf("新版发行缺少有效的 Windows 安装资产")
	}
	digest := strings.TrimPrefix(chosen.Digest, "sha256:")
	d, e := hex.DecodeString(digest)
	if e != nil || len(d) != 32 || chosen.Digest != "sha256:"+strings.ToLower(digest) {
		return v, releaseAsset{}, fmt.Errorf("新版缺少可信 SHA-256 校验值")
	}
	v.Asset = name
	v.Digest = chosen.Digest
	v.Size = chosen.Size
	return v, chosen, nil
}
func allowedUpdateHost(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "api.github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	return false
}
func updateClient() *http.Client {
	return &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !allowedUpdateHost(r.URL) {
			return fmt.Errorf("拒绝非预期的更新跳转")
		}
		return nil
	}}
}
func requestUpdate(ctx context.Context, c *http.Client, address string) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", address, nil)
	if e != nil {
		return nil, e
	}
	if !allowedUpdateHost(req.URL) {
		return nil, fmt.Errorf("更新源地址无效")
	}
	req.Header.Set("User-Agent", "ModbusStudio/"+version)
	req.Header.Set("Accept", "application/vnd.github+json")
	if req.URL.Hostname() == "github.com" {
		req.Header.Set("Accept", "application/octet-stream")
	}
	res, e := c.Do(req)
	if e != nil {
		return nil, fmt.Errorf("连接 GitHub 更新服务失败：%w", e)
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		if res.StatusCode == 404 {
			return nil, fmt.Errorf("还没有正式发布版本")
		}
		return nil, fmt.Errorf("GitHub 更新服务返回 HTTP %d", res.StatusCode)
	}
	return res, nil
}
func latestRelease(ctx context.Context, c *http.Client, current string) (UpdateInfo, releaseAsset, error) {
	res, e := requestUpdate(ctx, c, latestURL)
	if e != nil {
		return UpdateInfo{}, releaseAsset{}, e
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if e != nil {
		return UpdateInfo{}, releaseAsset{}, e
	}
	var release githubRelease
	if e = json.Unmarshal(b, &release); e != nil {
		return UpdateInfo{}, releaseAsset{}, fmt.Errorf("无法解析发行信息")
	}
	return validateRelease(release, current)
}
func verifiedDownload(ctx context.Context, c *http.Client, latest, digest string) (UpdateInfo, []byte, error) {
	v, a, e := latestRelease(ctx, c, version)
	if e != nil {
		return v, nil, e
	}
	if !v.Available || v.Latest != latest || v.Digest != digest {
		return v, nil, fmt.Errorf("发行版本已变化，请重新检查并确认")
	}
	res, e := requestUpdate(ctx, c, a.URL)
	if e != nil {
		return v, nil, e
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, a.Size+1))
	if e != nil {
		return v, nil, e
	}
	sum := sha256.Sum256(b)
	if int64(len(b)) != a.Size || "sha256:"+hex.EncodeToString(sum[:]) != a.Digest {
		return v, nil, fmt.Errorf("下载文件长度或 SHA-256 不符，未交付文件")
	}
	return v, b, nil
}
