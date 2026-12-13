package launchgamepc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManualLauncherPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "NIKKE_LAUNCHER.EXE")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := resolveLauncherPath(`  "` + filepath.ToSlash(path) + `"  `)
	if err != nil || got != path {
		t.Fatalf("manual path = %q, %v; want %q", got, err, path)
	}

	for _, invalid := range []string{
		"  ", launcherExeName, filepath.Join(dir, "nikke.exe"),
		filepath.Join(dir, "missing", launcherExeName), `"` + path + `" "%1"`,
	} {
		if got, err := resolveLauncherPath(invalid); err == nil || got != "" {
			t.Errorf("unexpected manual match for %q: %q, %v", invalid, got, err)
		}
	}
	folder := filepath.Join(dir, "nested", launcherExeName)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveLauncherPath(folder); err == nil {
		t.Error("accepted directory as launcher")
	}
}

func TestRegisteredLauncherPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "游戏, NIKKE")
	dir := filepath.Join(root, "Launcher")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, launcherExeName)
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for source, got := range map[string]string{
		"DisplayIcon":      launcherFromUninstall(path, "", ""),
		"DisplayIconIndex": launcherFromUninstall(`"`+path+`",-1`, "", ""),
		"GameInstallPath":  launcherFromUninstall(filepath.Join(root, "old", launcherExeName), root, ""),
		"InstallLocation":  launcherFromUninstall("", "", dir),
		"Protocol":         launcherFromProtocol(`"` + path + `" "%1"`),
	} {
		if got != path {
			t.Errorf("%s = %q, want %q", source, got, path)
		}
	}
	if got := launcherFromProtocol(`"other.exe" "` + path + `"`); got != "" {
		t.Errorf("accepted a protocol command argument as launcher: %q", got)
	}
}

func TestInstalledLauncherPath(t *testing.T) {
	expected := os.Getenv("MDA_TEST_NIKKE_LAUNCHER")
	if expected == "" {
		t.Skip("set MDA_TEST_NIKKE_LAUNCHER to check local registry discovery")
	}
	got, err := resolveLauncherPath("")
	if err != nil || !strings.EqualFold(got, filepath.Clean(expected)) {
		t.Fatalf("auto path = %q, %v; want %q", got, err, expected)
	}
}
