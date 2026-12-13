package launchgamepc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const launcherExeName = "nikke_launcher.exe"

func resolveLauncherPath(manual string) (string, error) {
	if manual != "" {
		return validateLauncherPath(manual)
	}

	const uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\nikke_launcher`
	for _, view := range []struct {
		root registry.Key
		flag uint32
	}{
		{registry.CURRENT_USER, 0},
		{registry.LOCAL_MACHINE, registry.WOW64_32KEY},
		{registry.LOCAL_MACHINE, registry.WOW64_64KEY},
	} {
		k, err := registry.OpenKey(view.root, uninstallKey, registry.QUERY_VALUE|view.flag)
		if err != nil {
			continue
		}
		path := launcherFromUninstall(
			registryString(k, "DisplayIcon"),
			registryString(k, "GameInstallPath"),
			registryString(k, "InstallLocation"),
		)
		k.Close()
		if path != "" {
			return path, nil
		}
	}

	k, err := registry.OpenKey(registry.CLASSES_ROOT, `nikkelauncher\shell\open\command`, registry.QUERY_VALUE)
	if err == nil {
		command := registryString(k, "")
		k.Close()
		if path := launcherFromProtocol(command); path != "" {
			return path, nil
		}
	}
	return "", errors.New("NIKKE launcher not found in uninstall or protocol registry keys")
}

func registryString(k registry.Key, name string) string {
	value, typ, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	if typ == registry.EXPAND_SZ {
		value, err = registry.ExpandString(value)
		if err != nil {
			return ""
		}
	}
	return strings.TrimSpace(value)
}

func launcherFromUninstall(icon, gameDir, installDir string) string {
	// DisplayIcon 可能带图标索引，安装路径本身也可能含逗号。
	if i := strings.LastIndexByte(icon, ','); i >= 0 {
		if _, err := strconv.Atoi(strings.TrimSpace(icon[i+1:])); err == nil {
			icon = icon[:i]
		}
	}
	if path, err := validateLauncherPath(icon); err == nil {
		return path
	}
	// 国际服的 GameInstallPath 指向安装根目录，启动器在其 Launcher 子目录。
	for _, dir := range []string{gameDir, installDir} {
		dir = strings.Trim(dir, `"`)
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, sub := range []string{"Launcher", ""} {
			if path, err := validateLauncherPath(filepath.Join(dir, sub, launcherExeName)); err == nil {
				return path
			}
		}
	}
	return ""
}

func launcherFromProtocol(command string) string {
	// 只取可执行文件路径，不执行协议命令或传递 URL 占位参数。
	args, err := windows.DecomposeCommandLine(command)
	if err != nil || len(args) == 0 {
		return ""
	}
	path, _ := validateLauncherPath(args[0])
	return path
}

func validateLauncherPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Base(path), launcherExeName) {
		return "", fmt.Errorf("expected an absolute path to %s", launcherExeName)
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	return path, nil
}

func startLauncher(path string) error {
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
