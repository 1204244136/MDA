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

func ensureVisible(hwnd uintptr, inspect func(uintptr) (string, error), restore func(uintptr, bool), wait func(time.Duration)) error {
	blocker, err := inspect(hwnd)
	minimized := errors.Is(err, errWindowMinimized)
	if err != nil && !minimized {
		return err
	}
	if !minimized && blocker == "" {
		log.Debug().Uint("hwnd", uint(hwnd)).Msg("ScreenDC game window is unobstructed")
		return nil
	}
	log.Info().Uint("hwnd", uint(hwnd)).Str("blocker", blocker).Bool("minimized", minimized).
		Msg("Restoring game window before ScreenDC capture")
	restore(hwnd, minimized)

	// 等待异步窗口移动和最小化还原动画完成。只请求一次，发现无遮挡即可放行。
	for attempt := range 5 {
		wait(100 * time.Millisecond)
		blocker, err = inspect(hwnd)
		if errors.Is(err, errWindowMinimized) {
			continue
		}
		if err != nil {
			return err
		}
		if blocker == "" {
			log.Info().Uint("hwnd", uint(hwnd)).Int("checks", attempt+1).
				Msg("ScreenDC game window is unobstructed after recovery")
			return nil
		}
	}
	if err != nil {
		return err
	}
	return blockedBy(blocker)
}

var (
	showWindowAsync     = occlusionUser32.NewProc("ShowWindowAsync")
	setWindowPos        = occlusionUser32.NewProc("SetWindowPos")
	setForegroundWindow = occlusionUser32.NewProc("SetForegroundWindow")
)

func requestForeground(hwnd uintptr, minimized bool) {
	if !windows.IsWindow(windows.HWND(hwnd)) {
		return
	}
	if minimized {
		const swRestore = 9
		if ok, _, err := showWindowAsync.Call(hwnd, swRestore); ok == 0 {
			log.Warn().Err(err).Msg("Could not request game window restore")
		}
	}
	// 只调整游戏在普通窗口中的层级，不改变尺寸、位置或永久置顶状态。
	const swpNoSize, swpNoMove, swpNoActivate, swpAsyncWindowPos = 0x1, 0x2, 0x10, 0x4000
	if ok, _, err := setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate|swpAsyncWindowPos); ok == 0 {
		log.Warn().Err(err).Msg("Could not raise game window")
	}
	// Windows 可能拒绝切换焦点，能否截图以恢复后的客户区实测为准。
	if ok, _, _ := setForegroundWindow.Call(hwnd); ok == 0 {
		log.Debug().Msg("Foreground request declined, checking actual visibility")
	}
}
