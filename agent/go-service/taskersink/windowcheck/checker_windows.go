package windowcheck

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/1204244136/MDA/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/MaaXYZ/maa-framework-go/v4/controller/win32"
	"github.com/rs/zerolog/log"
	"golang.org/x/sys/windows"
)

type blockedBy string

func (b blockedBy) Error() string { return "game window covered by " + string(b) }

func checkController(ctrl *maa.Controller) error {
	if ctrl == nil {
		return errors.New("no controller bound to tasker")
	}
	info, err := ctrl.GetInfo()
	if err != nil {
		return fmt.Errorf("get controller info: %w", err)
	}
	hwnd, err := screenDCTarget(info, pienv.GetController())
	if err != nil || hwnd == 0 {
		return err
	}
	return ensureVisible(hwnd, detectOcclusion, requestForeground, time.Sleep)
}

func screenDCTarget(info string, config *pienv.Controller) (uintptr, error) {
	// 调试器可以不传 PI_CONTROLLER。以实际绑定的控制器和窗口为准，不按名称猜测。
	var c struct {
		Type   string  `json:"type"`
		Window uintptr `json:"hwnd"`
		Method *int64  `json:"screencap_method"`
	}
	if err := json.Unmarshal([]byte(info), &c); err != nil {
		return 0, fmt.Errorf("decode controller info: %w", err)
	}
	if c.Type == "" && config != nil {
		c.Type = config.Type
	}
	if pienv.NormalizeControllerKind(c.Type) != pienv.ControllerKindWin32 {
		return 0, nil
	}
	if c.Method != nil {
		if *c.Method != int64(win32.ScreencapScreenDC) {
			return 0, nil
		}
	} else if config == nil || config.Win32 == nil || !strings.EqualFold(config.Win32.Screencap, "ScreenDC") {
		return 0, nil
	}
	if c.Window == 0 {
		return 0, errInvalidWindow
	}
	return c.Window, nil
}

func ensureVisible(hwnd uintptr, inspect func(uintptr) (occlusionReport, error), restore func(uintptr, bool), wait func(time.Duration)) error {
	report, err := inspect(hwnd)
	minimized := errors.Is(err, errWindowMinimized)
	if err != nil && !minimized {
		return err
	}
	needsRecovery := minimized || report.hasNonTopmostHit || report.hasNonTopmostBlacklistedOverlap
	if needsRecovery {
		log.Info().
			Uint("hwnd", uint(hwnd)).
			Bool("minimized", minimized).
			Any("points", report.hitPoints).
			Strs("overlapping", report.overlapping).
			Msg("Restoring game window before ScreenDC capture")
		restore(hwnd, minimized)

		// 等待异步窗口移动和最小化还原动画完成。只请求一次，无非置顶遮挡后即刻结束等待。
		for attempt := range 5 {
			wait(100 * time.Millisecond)
			report, err = inspect(hwnd)
			if errors.Is(err, errWindowMinimized) {
				continue
			}
			if err != nil {
				return err
			}
			if !report.hasNonTopmostHit && !report.hasNonTopmostBlacklistedOverlap {
				log.Debug().Uint("hwnd", uint(hwnd)).Int("checks", attempt+1).
					Msg("ScreenDC recovery finished without remaining non-topmost occlusion")
				break
			}
		}
		if err != nil {
			return err
		}
	}

	if len(report.hitPoints) > 0 || len(report.overlapping) > 0 {
		event := log.Info()
		if needsRecovery && report.hasNonTopmostHit {
			event = log.Warn()
		}
		event.
			Uint("hwnd", uint(hwnd)).
			Any("points", report.hitPoints).
			Strs("overlapping", report.overlapping).
			Msg("Detected windows above game client area before ScreenDC capture")
	} else if needsRecovery {
		log.Info().Uint("hwnd", uint(hwnd)).Msg("ScreenDC game window is unobstructed after recovery")
	} else {
		log.Debug().Uint("hwnd", uint(hwnd)).Msg("ScreenDC game window is unobstructed")
	}

	if matched := matchBlacklist(report); len(matched) > 0 {
		return blockedBy(strings.Join(matched, ", "))
	}
	return nil
}

var (
	showWindowAsync     = occlusionUser32.NewProc("ShowWindowAsync")
	setWindowPos        = occlusionUser32.NewProc("SetWindowPos")
	setForegroundWindow = occlusionUser32.NewProc("SetForegroundWindow")
	getForegroundWindow = occlusionUser32.NewProc("GetForegroundWindow")
)

func isForegroundOrOwned(hwnd uintptr) bool {
	fg, _, _ := getForegroundWindow.Call()
	if fg == 0 {
		return false
	}
	if fg == hwnd {
		return true
	}
	gameRoot, _, _ := occlusionGetAncestor.Call(hwnd, gaRoot)
	fgRoot, _, _ := occlusionGetAncestor.Call(fg, gaRoot)
	gameOwner := getRootOwner(gameRoot)
	return gameOwner != 0 && getRootOwner(fgRoot) == gameOwner
}

func isWindowTopmost(hwnd uintptr) bool {
	style, _, _ := occlusionGetStyle.Call(hwnd, gwlExStyle)
	return style&wsExTopmost != 0
}

func requestForeground(hwnd uintptr, minimized bool) {
	if !windows.IsWindow(windows.HWND(hwnd)) {
		return
	}
	wasForeground := isForegroundOrOwned(hwnd)
	if minimized {
		const swRestore = 9
		if ok, _, err := showWindowAsync.Call(hwnd, swRestore); ok == 0 {
			log.Warn().Err(err).Msg("Could not request game window restore")
		}
	}
	const swpNoSize, swpNoMove, swpNoActivate, swpShowWindow, swpAsyncWindowPos = 0x1, 0x2, 0x10, 0x40, 0x4000
	if ok, _, err := setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpShowWindow|swpAsyncWindowPos); ok == 0 {
		log.Warn().Err(err).Msg("Could not raise game window")
	}
	fgOK, _, _ := setForegroundWindow.Call(hwnd)
	if fgOK == 0 {
		log.Debug().Msg("Foreground request declined, falling back to topmost toggle")
	}
	// 后台进程调用 HWND_TOP 与 SetForegroundWindow 常被系统限制拒绝，改用临时 TOPMOST→NOTOPMOST 切换提升 Z 序。
	if fgOK == 0 || wasForeground || !isForegroundOrOwned(hwnd) {
		wasTopmost := isWindowTopmost(hwnd)
		hwndTopmost := ^uintptr(0)
		hwndNoTopmost := ^uintptr(1)
		if ok, _, err := setWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate|swpAsyncWindowPos); ok == 0 {
			log.Warn().Err(err).Msg("Could not temporarily promote game window to topmost")
		} else if !wasTopmost {
			if ok, _, err := setWindowPos.Call(hwnd, hwndNoTopmost, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate|swpAsyncWindowPos); ok == 0 {
				log.Warn().Err(err).Msg("Could not restore game window non-topmost state")
			}
		}
	}
}
