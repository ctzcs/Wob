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

func TestCheckGitHubRelease(t *testing.T) {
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
	eng.apiBaseURL = srv.URL

	info, err := eng.Check(context.Background(), "demo/Wob", false)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !info.Available {
		t.Fatalf("expected Available=true, got false (cur=%s latest=%s)", info.CurrentVersion, info.LatestVersion)
	}
	if info.LatestVersion != "0.2.0" {
		t.Fatalf("expected LatestVersion=0.2.0, got %s", info.LatestVersion)
	}
	if !info.CanAutoInstall || info.AssetName != "Wob.exe" {
		t.Fatalf("expected Wob.exe auto-install asset, got (%v, %s)", info.CanAutoInstall, info.AssetName)
	}
}
