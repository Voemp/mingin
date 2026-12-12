package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.1.0", 0},
		{"v0.1.0", "0.1.0", 0},
		{"V1.2.3", "v1.2.3", 0},
		{"1.2", "1.2.0", 0},
		{"0.2.0", "0.1.0", 1},
		{"0.1.0", "0.2.0", -1},
		{"1.0.0", "0.9.99", 1},
		{"1.0.0", "1.0.0-beta.1", 1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-rc.1", "1.0.0-beta.9", 1},
		{"1.0.0+build.1", "1.0.0+build.2", 0},
		{"1.0.1-alpha.1", "1.0.0", 1},
	}

	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestMatchReleaseAsset(t *testing.T) {
	assets := []githubAsset{
		{Name: "nelan-0.2.0-windows-amd64.zip", Size: 100, BrowserDownloadURL: "https://dl/win.zip"},
		{Name: "nelan-setup-0.2.0-windows-amd64.exe", Size: 200, BrowserDownloadURL: "https://dl/win-setup.exe"},
		{Name: "nelan-0.2.0-macos-arm64.dmg", Size: 300, BrowserDownloadURL: "https://dl/mac-arm64.dmg"},
		{Name: "nelan-0.2.0-macos-amd64.dmg", Size: 310, BrowserDownloadURL: "https://dl/mac-amd64.dmg"},
		{Name: "SHA256SUMS.txt", Size: 50, BrowserDownloadURL: "https://dl/SHA256SUMS.txt"},
	}

	// Windows writable -> zip
	a, sha, err := matchReleaseAsset(assets, "v0.2.0", "windows", "amd64", true)
	if err != nil {
		t.Fatalf("windows writable failed: %v", err)
	}
	if a.Name != "nelan-0.2.0-windows-amd64.zip" || sha != "https://dl/SHA256SUMS.txt" {
		t.Fatalf("got asset=%+v sha=%q", a, sha)
	}

	// Windows non-writable -> setup.exe
	a, sha, err = matchReleaseAsset(assets, "0.2.0", "windows", "amd64", false)
	if err != nil {
		t.Fatalf("windows non-writable failed: %v", err)
	}
	if a.Name != "nelan-setup-0.2.0-windows-amd64.exe" || sha != "https://dl/SHA256SUMS.txt" {
		t.Fatalf("got asset=%+v sha=%q", a, sha)
	}

	// Windows writable but zip missing -> fallback to setup.exe
	noZip := []githubAsset{
		{Name: "nelan-setup-0.2.0-windows-amd64.exe", Size: 200, BrowserDownloadURL: "https://dl/win-setup.exe"},
	}
	a, _, err = matchReleaseAsset(noZip, "0.2.0", "windows", "amd64", true)
	if err != nil || a.Name != "nelan-setup-0.2.0-windows-amd64.exe" {
		t.Fatalf("expected fallback to setup exe, got asset=%+v err=%v", a, err)
	}

	// macOS arm64 & amd64
	for _, arch := range []string{"arm64", "amd64"} {
		a, sha, err = matchReleaseAsset(assets, "0.2.0", "darwin", arch, true)
		if err != nil {
			t.Fatalf("darwin/%s failed: %v", arch, err)
		}
		want := fmt.Sprintf("nelan-0.2.0-macos-%s.dmg", arch)
		if a.Name != want || sha != "https://dl/SHA256SUMS.txt" {
			t.Fatalf("darwin/%s got asset=%+v sha=%q", arch, a, sha)
		}
	}

	// Unsupported OS
	if _, _, err := matchReleaseAsset(assets, "0.2.0", "linux", "amd64", true); err == nil {
		t.Fatal("expected unsupported OS error for linux")
	}
}

func TestManagerLifecycleDownloadVerifyAndInstall(t *testing.T) {
	payload := bytes.Repeat([]byte("nelan-binary-chunk-"), 8192) // ~155KB
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	assetName := "nelan-0.2.0-windows-amd64.zip"
	var serveCorruptChecksum atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			rel := githubRelease{
				TagName: "v0.2.0",
				HTMLURL: "https://github.com/Voemp/nelan/releases/tag/v0.2.0",
				Body:    "Release 0.2.0",
				Assets: []githubAsset{
					{
						Name:               assetName,
						Size:               int64(len(payload)),
						BrowserDownloadURL: srv.URL + "/download/" + assetName,
					},
					{
						Name:               "SHA256SUMS.txt",
						Size:               128,
						BrowserDownloadURL: srv.URL + "/download/SHA256SUMS.txt",
					},
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(rel)
		case "/download/" + assetName:
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			const chunk = 16 * 1024
			for off := 0; off < len(payload); off += chunk {
				end := min(off+chunk, len(payload))
				_, _ = w.Write(payload[off:end])
				if fl, ok := w.(http.Flusher); ok {
					fl.Flush()
				}
				time.Sleep(5 * time.Millisecond)
			}
		case "/download/SHA256SUMS.txt":
			digest := hexSum
			if serveCorruptChecksum.Load() {
				digest = "0000000000000000000000000000000000000000000000000000000000000000"
			}
			_, _ = fmt.Fprintf(w, "%s  %s\n", digest, assetName)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dlDir := t.TempDir()
	var appliedPath, appliedName string
	var exited atomic.Bool
	var logged []string

	mgr := NewManager(Options{
		CurrentVersion:  "0.1.0",
		DownloadDir:     dlDir,
		ReleaseURL:      srv.URL + "/releases/latest",
		GOOS:            "windows",
		GOARCH:          "amd64",
		DirWritable:     func() bool { return true },
		ApplyFunc:       func(_ context.Context, p, name string) error { appliedPath, appliedName = p, name; return nil },
		OnExitForUpdate: func() { exited.Store(true) },
		Logger:          func(lvl, msg string) { logged = append(logged, lvl+":"+msg) },
	})

	ch1, unsub1 := mgr.Subscribe()
	ch2, unsub2 := mgr.Subscribe()
	defer unsub1()
	defer unsub2()

	if err := mgr.Check(context.Background()); err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	// Both subscribers should receive notification.
	for i, ch := range []<-chan struct{}{ch1, ch2} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatalf("subscriber %d did not receive Check notification", i+1)
		}
	}
	// Idempotent unsubscribe.
	unsub2()
	unsub2()

	st := mgr.State()
	if st.Status != StatusAvailable || st.LatestVersion != "0.2.0" || st.AssetName != assetName {
		t.Fatalf("unexpected state after Check: %+v", st)
	}

	// First test checksum mismatch error & cleanup of .part file.
	serveCorruptChecksum.Store(true)
	if err := mgr.Download(context.Background()); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	stErr := mgr.State()
	if stErr.Status != StatusError || stErr.Error == "" || stErr.DownloadedPath != "" {
		t.Fatalf("unexpected state after checksum mismatch: %+v", stErr)
	}
	partPath := filepath.Join(dlDir, "updates", "0.2.0", assetName+".part")
	if _, err := os.Stat(partPath); !os.IsNotExist(err) {
		t.Fatalf("corrupt .part file should be deleted, stat err=%v", err)
	}

	// Now serve valid checksum and observe streaming progress -> StatusReady.
	serveCorruptChecksum.Store(false)
	var sawDownloading atomic.Bool
	var maxSeenProgress float32
	doneObserve := make(chan struct{})
	go func() {
		defer close(doneObserve)
		for {
			select {
			case <-ch1:
				s := mgr.State()
				if s.Status == StatusDownloading {
					sawDownloading.Store(true)
					if s.Progress > maxSeenProgress {
						maxSeenProgress = s.Progress
					}
				}
				if s.Status == StatusReady {
					return
				}
			case <-time.After(5 * time.Second):
				return
			}
		}
	}()

	if err := mgr.Download(context.Background()); err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	<-doneObserve

	if !sawDownloading.Load() {
		t.Fatal("expected to observe StatusDownloading progress notifications")
	}

	ready := mgr.State()
	if ready.Status != StatusReady || ready.Progress != 1 || ready.DownloadedBytes != int64(len(payload)) {
		t.Fatalf("unexpected ready state: %+v", ready)
	}
	gotBytes, err := os.ReadFile(ready.DownloadedPath)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("downloaded file mismatch: err=%v len=%d", err, len(gotBytes))
	}

	// Install & restart invokes ApplyFunc and OnExitForUpdate.
	if err := mgr.InstallAndRestart(context.Background()); err != nil {
		t.Fatalf("InstallAndRestart failed: %v", err)
	}
	if appliedPath != ready.DownloadedPath || appliedName != assetName || !exited.Load() {
		t.Fatalf("install hooks mismatch: path=%q name=%q exited=%v", appliedPath, appliedName, exited.Load())
	}
	if len(logged) == 0 {
		t.Fatal("expected logger to record update events")
	}
}

func TestManagerCheckSilentAndApplyError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/up-to-date":
			_ = json.NewEncoder(w).Encode(githubRelease{TagName: "v0.1.0"})
		case "/fail":
			http.Error(w, "upstream down", http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		CurrentVersion: "0.1.0",
		ReleaseURL:     srv.URL + "/up-to-date",
		DownloadDir:    t.TempDir(),
	})
	if err := mgr.CheckSilent(context.Background()); err != nil {
		t.Fatalf("CheckSilent up-to-date failed: %v", err)
	}
	if st := mgr.State(); st.Status != StatusUpToDate || !st.LastCheckSilent {
		t.Fatalf("unexpected silent up-to-date state: %+v", st)
	}

	mgrFail := NewManager(Options{
		CurrentVersion: "0.1.0",
		ReleaseURL:     srv.URL + "/fail",
		DownloadDir:    t.TempDir(),
	})
	if err := mgrFail.CheckSilent(context.Background()); err == nil {
		t.Fatal("expected error from failing silent check")
	}
	if st := mgrFail.State(); st.Status != StatusError || !st.LastCheckSilent || st.Error == "" {
		t.Fatalf("unexpected silent error state: %+v", st)
	}

	// ApplyFunc error keeps DownloadedPath for retry and does not call OnExitForUpdate.
	var exited atomic.Bool
	dummyFile := filepath.Join(t.TempDir(), "nelan.zip")
	_ = os.WriteFile(dummyFile, []byte("zip"), 0o644)
	mgrApplyErr := NewManager(Options{
		CurrentVersion:  "0.1.0",
		DownloadDir:     t.TempDir(),
		ApplyFunc:       func(context.Context, string, string) error { return errors.New("apply boom") },
		OnExitForUpdate: func() { exited.Store(true) },
	})
	mgrApplyErr.mu.Lock()
	mgrApplyErr.state.Status = StatusReady
	mgrApplyErr.state.LatestVersion = "0.2.0"
	mgrApplyErr.state.AssetName = "nelan-0.2.0-windows-amd64.zip"
	mgrApplyErr.state.DownloadedPath = dummyFile
	mgrApplyErr.mu.Unlock()

	if err := mgrApplyErr.InstallAndRestart(context.Background()); err == nil {
		t.Fatal("expected ApplyFunc error")
	}
	if exited.Load() {
		t.Fatal("OnExitForUpdate should not be called when ApplyFunc fails")
	}
	if st := mgrApplyErr.State(); st.Status != StatusError || st.DownloadedPath != dummyFile {
		t.Fatalf("expected StatusError with preserved DownloadedPath, got %+v", st)
	}
}
