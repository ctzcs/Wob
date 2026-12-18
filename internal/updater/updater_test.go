package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.2.0", "0.1.0", 1},
		{"0.1.0", "v0.1.0", 0},
		{"0.1.0", "0.2.0", -1},
		{"1.0.0", "1.0.0-beta.1", 1},
		{"1.0.0-beta.10", "1.0.0-beta.2", 1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"0.1.10", "0.1.2", 1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckGitHubLatestJSONManifest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/demo/Wob/releases/latest/download/latest.json":
			_ = json.NewEncoder(w).Encode(releaseManifest{
				Version:     "0.3.0",
				Tag:         "v0.3.0",
				PublishedAt: "2026-12-18T00:00:00Z",
				ReleaseURL:  "https://github.com/demo/Wob/releases/tag/v0.3.0",
				Notes:       "## 0.3.0\n- Zero rate limit manifest",
				Assets: []githubAsset{
					{Name: "Wob.exe", BrowserDownloadURL: "https://example.com/Wob.exe", Size: 12345},
				},
			})
		default:
			http.Error(w, "rate limit exceeded", http.StatusForbidden)
		}
	}))
	defer srv.Close()

	eng := NewEngine()
	eng.webBaseURL = srv.URL
	eng.apiBaseURL = srv.URL

	info, err := eng.Check(context.Background(), "demo/Wob", false)
	if err != nil {
		t.Fatalf("Check via latest.json failed: %v", err)
	}
	if !info.Available || info.LatestVersion != "0.3.0" || info.AssetName != "Wob.exe" {
		t.Fatalf("unexpected manifest UpdateInfo: %+v", info)
	}
}

func TestCheckGitHubRedirectFallbackWhenAPI403(t *testing.T) {
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/demo/Wob/releases/latest/download/latest.json":
			http.NotFound(w, r)
		case "/demo/Wob/releases/latest":
			w.Header().Set("Location", srvURL+"/demo/Wob/releases/tag/v0.2.5")
			w.WriteHeader(http.StatusFound)
		case "/demo/Wob/releases/download/v0.2.5/Wob.exe":
			w.Header().Set("Content-Length", "987654")
			w.WriteHeader(http.StatusOK)
		default:
			// Simulate api.github.com returning HTTP 403 rate limit
			http.Error(w, "API rate limit exceeded", http.StatusForbidden)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	eng := NewEngine()
	eng.webBaseURL = srv.URL
	eng.apiBaseURL = srv.URL

	info, err := eng.Check(context.Background(), "demo/Wob", false)
	if err != nil {
		t.Fatalf("Check via redirect fallback failed despite API 403: %v", err)
	}
	if !info.Available || info.LatestVersion != "0.2.5" || !info.CanAutoInstall || info.AssetName != "Wob.exe" || info.AssetSize != 987654 {
		t.Fatalf("unexpected redirect UpdateInfo: %+v", info)
	}
}

func TestCheckGitHubReleaseAPIFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/demo/Wob/releases/latest" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName:     "v0.2.0",
			Body:        "## 0.2.0\n- Added mouse side button support",
			HTMLURL:     "https://github.com/demo/Wob/releases/tag/v0.2.0",
			PublishedAt: "2026-12-18T00:00:00Z",
			Assets: []githubAsset{
				{Name: "wob-setup-0.2.0-amd64.exe", BrowserDownloadURL: "https://example.com/setup.exe", Size: 4096},
				{Name: "Wob.exe", BrowserDownloadURL: "https://example.com/Wob.exe", Size: 12000},
			},
		})
	}))
	defer srv.Close()

	eng := NewEngine()
	eng.webBaseURL = srv.URL
	eng.apiBaseURL = srv.URL

	info, err := eng.Check(context.Background(), "demo/Wob", false)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !info.Available || info.LatestVersion != "0.2.0" || !info.CanAutoInstall || info.AssetName != "Wob.exe" {
		t.Fatalf("unexpected API UpdateInfo: %+v", info)
	}
}
