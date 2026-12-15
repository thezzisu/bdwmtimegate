package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(data)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newMockReleaseServer(t *testing.T, latestTag string, assets map[string][]byte, overrideChecksums string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/"+latestTag, http.StatusFound)
	})
	mux.HandleFunc("/releases/download/", func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/releases/download/")
		parts := strings.SplitN(rel, "/", 2)
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		name := parts[1]
		if name == "checksums.txt" {
			if overrideChecksums != "" {
				_, _ = w.Write([]byte(overrideChecksums))
				return
			}
			var sb strings.Builder
			for fname, data := range assets {
				sum := sha256.Sum256(data)
				fmt.Fprintf(&sb, "%x  %s\n", sum, fname)
			}
			_, _ = w.Write([]byte(sb.String()))
			return
		}
		data, ok := assets[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestCompareVersions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"v0.9.9", "v1.0.0", -1, true},
		{"v1.0.0", "v1.0.0", 0, true},
		{"v1.0.1", "v1.0.0", 1, true},
		{"1.0.0", "v1.0.0", 0, true},
		{"v1.0.0-rc.1", "v1.0.0", -1, true},
		{"v1.0.0-rc.2", "v1.0.0-rc.10", -1, true},
		{"v1.0.0+meta1", "v1.0.0+meta2", 0, true},
		{"dev", "v1.0.0", 0, false},
		{"v1.0", "v1.0.0", 0, false},
	}
	for _, tc := range cases {
		got, ok := compareVersions(tc.a, tc.b)
		if ok != tc.ok || got != tc.want {
			t.Errorf("compareVersions(%q, %q) = (%d, %v), want (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}

func TestRunTarGzUpdateAndSymlink(t *testing.T) {
	t.Parallel()
	wantPayload := []byte("#!/bin/sh\necho new-bdwmtimegate\n")
	archive := buildTarGz(t, map[string][]byte{
		"LICENSE":             []byte("MIT"),
		"THIRD_PARTY_NOTICES": []byte("notices"),
		"bdwmtimegate":        wantPayload,
	})
	srv := newMockReleaseServer(t, "v1.0.1", map[string][]byte{
		"bdwmtimegate_1.0.1_linux_amd64.tar.gz": archive,
	}, "")

	tmp := t.TempDir()
	realExe := filepath.Join(tmp, "bdwmtimegate-real")
	if err := os.WriteFile(realExe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkExe := filepath.Join(tmp, "bdwmtimegate")
	if err := os.Symlink(realExe, linkExe); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	res, err := Run(context.Background(), Options{
		CurrentVersion: "v1.0.0",
		BaseURL:        srv.URL,
		GOOS:           "linux",
		GOARCH:         "amd64",
		Executable:     linkExe,
		HTTPClient:     srv.Client(),
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !res.UpdateAvailable || !res.Updated || res.TargetVersion != "v1.0.1" {
		t.Fatalf("unexpected result: %+v", res)
	}
	wantRealExe, err := filepath.EvalSymlinks(realExe)
	if err != nil {
		t.Fatal(err)
	}
	if res.Executable != wantRealExe {
		t.Errorf("Executable = %q, want resolved target %q", res.Executable, wantRealExe)
	}
	got, err := os.ReadFile(realExe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wantPayload) {
		t.Errorf("replaced binary = %q, want %q", got, wantPayload)
	}
}

func TestRunZipUpdate(t *testing.T) {
	t.Parallel()
	wantPayload := []byte("MZ-new-bdwmtimegate-exe")
	archive := buildZip(t, map[string][]byte{
		"LICENSE":             []byte("MIT"),
		"THIRD_PARTY_NOTICES": []byte("notices"),
		"bdwmtimegate.exe":    wantPayload,
	})
	srv := newMockReleaseServer(t, "v1.0.1", map[string][]byte{
		"bdwmtimegate_1.0.1_windows_amd64.zip": archive,
	}, "")

	tmp := t.TempDir()
	exe := filepath.Join(tmp, "bdwmtimegate.exe")
	if err := os.WriteFile(exe, []byte("old-exe"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := Run(context.Background(), Options{
		CurrentVersion: "v1.0.0",
		BaseURL:        srv.URL,
		GOOS:           "windows",
		GOARCH:         "amd64",
		Executable:     exe,
		HTTPClient:     srv.Client(),
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !res.Updated || res.TargetVersion != "v1.0.1" {
		t.Fatalf("unexpected result: %+v", res)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wantPayload) {
		t.Errorf("replaced binary = %q, want %q", got, wantPayload)
	}
}

func TestRunCheckOnlyAndUpToDate(t *testing.T) {
	t.Parallel()
	srv := newMockReleaseServer(t, "v1.0.0", nil, "")

	tmp := t.TempDir()
	exe := filepath.Join(tmp, "bdwmtimegate")
	if err := os.WriteFile(exe, []byte("keep-me"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := Run(context.Background(), Options{
		CurrentVersion: "v0.9.0",
		CheckOnly:      true,
		BaseURL:        srv.URL,
		GOOS:           "linux",
		GOARCH:         "amd64",
		Executable:     exe,
		HTTPClient:     srv.Client(),
	})
	if err != nil {
		t.Fatalf("check failed: %v", err)
	}
	if !res.UpdateAvailable || res.Updated {
		t.Fatalf("unexpected check result: %+v", res)
	}

	for _, cur := range []string{"v1.0.0", "v1.1.0"} {
		res, err := Run(context.Background(), Options{
			CurrentVersion: cur,
			BaseURL:        srv.URL,
			GOOS:           "linux",
			GOARCH:         "amd64",
			Executable:     exe,
			HTTPClient:     srv.Client(),
		})
		if err != nil {
			t.Fatalf("up-to-date (%s) failed: %v", cur, err)
		}
		if res.UpdateAvailable || res.Updated {
			t.Errorf("for current=%s got %+v, want UpdateAvailable=false Updated=false", cur, res)
		}
	}
}

func TestRunChecksumMismatchAborts(t *testing.T) {
	t.Parallel()
	archive := buildTarGz(t, map[string][]byte{"bdwmtimegate": []byte("tampered")})
	badChecksums := strings.Repeat("0", 64) + "  bdwmtimegate_1.0.0_linux_amd64.tar.gz\n"
	srv := newMockReleaseServer(t, "v1.0.0", map[string][]byte{
		"bdwmtimegate_1.0.0_linux_amd64.tar.gz": archive,
	}, badChecksums)

	tmp := t.TempDir()
	exe := filepath.Join(tmp, "bdwmtimegate")
	if err := os.WriteFile(exe, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := Run(context.Background(), Options{
		CurrentVersion: "v0.9.0",
		BaseURL:        srv.URL,
		GOOS:           "linux",
		GOARCH:         "amd64",
		Executable:     exe,
		HTTPClient:     srv.Client(),
	})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original" {
		t.Errorf("original binary corrupted on checksum failure: %q", got)
	}
}

func TestRunInvalidTagAndUnsupportedPlatform(t *testing.T) {
	t.Parallel()
	if _, err := Run(context.Background(), Options{
		TargetVersion: "../evil",
		GOOS:          "linux",
		GOARCH:        "amd64",
	}); err == nil {
		t.Fatal("expected error for invalid tag")
	}
	if _, err := Run(context.Background(), Options{
		TargetVersion: "v1.0.0",
		GOOS:          "plan9",
		GOARCH:        "amd64",
	}); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("expected unsupported platform error, got %v", err)
	}
}

func TestRunEmitsProgressStages(t *testing.T) {
	t.Parallel()
	payload := bytes.Repeat([]byte("A"), 128*1024)
	archive := buildTarGz(t, map[string][]byte{
		"bdwmtimegate": payload,
	})
	srv := newMockReleaseServer(t, "v1.0.2", map[string][]byte{
		"bdwmtimegate_1.0.2_linux_amd64.tar.gz": archive,
	}, "")

	tmp := t.TempDir()
	exe := filepath.Join(tmp, "bdwmtimegate")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}

	var stages []Stage
	var maxDownloaded int64
	var shaPrefix string
	res, err := Run(context.Background(), Options{
		CurrentVersion: "v1.0.1",
		BaseURL:        srv.URL,
		GOOS:           "linux",
		GOARCH:         "amd64",
		Executable:     exe,
		HTTPClient:     srv.Client(),
		OnProgress: func(ev ProgressEvent) {
			if len(stages) == 0 || stages[len(stages)-1] != ev.Stage {
				stages = append(stages, ev.Stage)
			}
			if ev.Downloaded > maxDownloaded {
				maxDownloaded = ev.Downloaded
			}
			if ev.SHA256Prefix != "" {
				shaPrefix = ev.SHA256Prefix
			}
		},
	})
	if err != nil || !res.Updated {
		t.Fatalf("Run failed: res=%+v err=%v", res, err)
	}
	wantStages := []Stage{
		StageChecking,
		StageResolved,
		StageChecksum,
		StageDownloading,
		StageVerifying,
		StageVerified,
		StageInstalling,
	}
	if len(stages) != len(wantStages) {
		t.Fatalf("stages = %v, want %v", stages, wantStages)
	}
	for i := range wantStages {
		if stages[i] != wantStages[i] {
			t.Errorf("stage[%d] = %q, want %q", i, stages[i], wantStages[i])
		}
	}
	if maxDownloaded != int64(len(archive)) {
		t.Errorf("maxDownloaded = %d, want %d", maxDownloaded, len(archive))
	}
	if len(shaPrefix) != 12 {
		t.Errorf("shaPrefix = %q, want 12 hex chars", shaPrefix)
	}
}
