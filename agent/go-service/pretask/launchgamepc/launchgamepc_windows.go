package launchgamepc

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"github.com/1204244136/MDA/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
	"golang.org/x/sys/windows"
)

type desktopState struct {
	launcher        *maa.DesktopWindow
	game            *maa.DesktopWindow
	launcherRunning bool
	gameRunning     bool
}

type desktop interface {
	inspect() (desktopState, error)
	open(manual string) error
	tryStart(window *maa.DesktopWindow) (bool, error)
	disconnect()
}

// Run 在 MXU 连接控制器前启动 NIKKE，只等待游戏窗口，登录由 EnterHall 处理。
func Run(args []string) error {
	var pc windowsDesktop
	defer pc.close()
	return launch(&pc, args, 5*time.Minute, 500*time.Millisecond)
}

func launch(pc desktop, args []string, timeout, interval time.Duration) error {
	const launcherWindowGrace = 2 * time.Second
	deadline := time.Now().Add(timeout)
	var noWindowSince time.Time
	var opened, waitingGame bool
	for {
		state, err := pc.inspect()
		if err != nil {
			return err
		}
		if state.game != nil {
			log.Info().Str("window", state.game.WindowName).Msg("NIKKE window ready for client connection")
			return nil
		}
		if time.Now().After(deadline) {
			if waitingGame {
				return errors.New(i18n.T("pretask.launch_game_pc.game_timeout"))
			}
			return errors.New(i18n.T("pretask.launch_game_pc.launcher_timeout"))
		}

		if !waitingGame {
			switch {
			case state.gameRunning:
				// 游戏进程早于 Unity 窗口创建，此时不能再点启动。
				log.Info().Msg("NIKKE is already running, waiting for its window")
				waitingGame = true
			case state.launcher != nil:
				noWindowSince = time.Time{}
				waitingGame, err = pc.tryStart(state.launcher)
				if err != nil {
					return err
				}
			case !opened:
				// 登录换窗也会短暂无窗。仅在进程持续驻留且无窗时，再执行一次启动器唤出托盘实例。
				if state.launcherRunning {
					if noWindowSince.IsZero() {
						noWindowSince = time.Now()
					}
					if time.Since(noWindowSince) < launcherWindowGrace {
						break
					}
					log.Info().Msg("NIKKE launcher running without a window, requesting tray restore")
				}
				manual, err := launcherOption(args)
				if err != nil {
					return err
				}
				if err := pc.open(manual); err != nil {
					return err
				}
				opened = true
			}
			if waitingGame {
				pc.disconnect()
				deadline = time.Now().Add(timeout)
			}
		}
		time.Sleep(interval)
	}
}

func launcherOption(args []string) (string, error) {
	var opts struct {
		Mode string `json:"LaunchGamePCLauncherPath"`
		Path struct {
			LauncherExe string `json:"LauncherExe"`
		} `json:"LaunchGamePCLauncherExe"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal([]byte(args[0]), &opts); err != nil {
			return "", fmt.Errorf("invalid LaunchGamePC options: %w", err)
		}
	}
	switch opts.Mode {
	case "", "Auto":
		return "", nil
	case "Manual":
		if strings.TrimSpace(opts.Path.LauncherExe) == "" {
			return "", errors.New(i18n.T("pretask.launch_game_pc.path"))
		}
		return opts.Path.LauncherExe, nil
	default:
		return "", fmt.Errorf("unknown launcher path mode %q", opts.Mode)
	}
}

func (*windowsDesktop) open(manual string) error {
	path, err := resolveLauncherPath(manual)
	if err != nil {
		return fmt.Errorf("%s %w", i18n.T("pretask.launch_game_pc.path"), err)
	}
	if err := startLauncher(path); err != nil {
		return fmt.Errorf("%s %w", i18n.T("pretask.launch_game_pc.start"), err)
	}
	log.Info().Str("path", path).Msg("started NIKKE launcher")
	return nil
}

func (*windowsDesktop) inspect() (desktopState, error) {
	var state desktopState
	list, err := maa.FindDesktopWindows()
	if err != nil {
		return state, err
	}
	for _, w := range list {
		switch {
		case w.ClassName == "UnityWndClass" && (strings.Contains(w.WindowName, "NIKKE") || strings.Contains(w.WindowName, "勝利女神：妮姬")):
			state.game = w
			return state, nil
		case w.ClassName == "TWINCONTROL" && w.WindowName == "NIKKE":
			state.launcher = w
		}
	}

	// 只读进程快照，涵盖启动器换窗间隙和游戏尚未创建窗口的阶段。
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return state, err
	}
	defer windows.CloseHandle(snapshot)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(snapshot, &p); err == nil; err = windows.Process32Next(snapshot, &p) {
		name := windows.UTF16ToString(p.ExeFile[:])
		if strings.EqualFold(name, "nikke.exe") {
			state.gameRunning = true
			return state, nil
		}
		if strings.EqualFold(name, launcherExeName) {
			state.launcherRunning = true
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return state, err
	}
	return state, nil
}
