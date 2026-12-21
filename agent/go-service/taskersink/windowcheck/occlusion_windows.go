package windowcheck

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	errInvalidWindow   = errors.New("invalid game window")
	errWindowMinimized = errors.New("game window is minimized")
	errWindowHidden    = errors.New("game window is hidden or cloaked")

	occlusionUser32        = windows.NewLazySystemDLL("user32.dll")
	occlusionSetThreadDPI  = occlusionUser32.NewProc("SetThreadDpiAwarenessContext")
	occlusionGetClientRect = occlusionUser32.NewProc("GetClientRect")
	occlusionToScreen      = occlusionUser32.NewProc("ClientToScreen")
	occlusionWindowAt      = occlusionUser32.NewProc("WindowFromPoint")
	occlusionGetAncestor   = occlusionUser32.NewProc("GetAncestor")
	occlusionIsIconic      = occlusionUser32.NewProc("IsIconic")
	occlusionGetStyle      = occlusionUser32.NewProc("GetWindowLongW")
)

// detectOcclusion 只检查客户区实际命中的窗口，避免将透明覆盖层的外接矩形当成遮挡。
func detectOcclusion(hwnd uintptr) (name string, err error) {
	if hwnd == 0 || !windows.IsWindow(windows.HWND(hwnd)) {
		return "", errInvalidWindow
	}
	// 客户区换算和命中测试必须在同一线程、同一物理像素坐标系中进行。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := occlusionSetThreadDPI.Find(); err != nil {
		return "", fmt.Errorf("SetThreadDpiAwarenessContext: %w", err)
	}
	const perMonitorV2 = ^uintptr(3)
	previous, _, callErr := occlusionSetThreadDPI.Call(perMonitorV2)
	if previous == 0 {
		return "", fmt.Errorf("SetThreadDpiAwarenessContext: %w", callErr)
	}
	defer func() {
		if ok, _, e := occlusionSetThreadDPI.Call(previous); ok == 0 {
			err = errors.Join(err, fmt.Errorf("restore thread DPI context: %w", e))
		}
	}()

	target, err := inspectOcclusionWindow(hwnd)
	if err != nil {
		return "", err
	}
	var rect windows.Rect
	if ok, _, e := occlusionGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 {
		return "", fmt.Errorf("GetClientRect: %w", e)
	}
	var origin struct{ X, Y int32 }
	if ok, _, e := occlusionToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); ok == 0 {
		return "", fmt.Errorf("ClientToScreen: %w", e)
	}
	rect.Left, rect.Top = rect.Left+origin.X, rect.Top+origin.Y
	rect.Right, rect.Bottom = rect.Right+origin.X, rect.Bottom+origin.Y
	pid, err := scanClientArea(hwnd, target, rect, windowAtPoint, inspectOcclusionWindow)
	if err != nil || pid == 0 {
		return "", err
	}
	return occludingProcessName(pid), nil
}

type occlusionWindow struct {
	pid          uint32
	rootOwner    uintptr
	clickThrough bool
}

func inspectOcclusionWindow(hwnd uintptr) (occlusionWindow, error) {
	const gaRoot, gaRootOwner = 2, 3
	root, _, _ := occlusionGetAncestor.Call(hwnd, gaRoot)
	if root == 0 {
		return occlusionWindow{}, errInvalidWindow
	}
	if iconic, _, _ := occlusionIsIconic.Call(root); iconic != 0 {
		return occlusionWindow{}, errWindowMinimized
	}
	if !windows.IsWindowVisible(windows.HWND(root)) {
		return occlusionWindow{}, errWindowHidden
	}
	var cloaked uint32
	if err := windows.DwmGetWindowAttribute(windows.HWND(root), windows.DWMWA_CLOAKED, unsafe.Pointer(&cloaked), uint32(unsafe.Sizeof(cloaked))); err != nil {
		return occlusionWindow{}, fmt.Errorf("DwmGetWindowAttribute: %w", err)
	}
	if cloaked != 0 {
		return occlusionWindow{}, errWindowHidden
	}
	var w occlusionWindow
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(root), &w.pid); err != nil {
		return occlusionWindow{}, fmt.Errorf("GetWindowThreadProcessId: %w", err)
	}
	w.rootOwner, _, _ = occlusionGetAncestor.Call(root, gaRootOwner)
	const gwlExStyle, layeredTransparent = ^uintptr(19), 0x00080000 | 0x00000020
	style, _, _ := occlusionGetStyle.Call(root, gwlExStyle)
	w.clickThrough = style&layeredTransparent == layeredTransparent
	return w, nil
}

func windowAtPoint(x, y int32) uintptr {
	// POINT 按值传参。负坐标屏幕的 x 不能符号扩展到 y。
	if unsafe.Sizeof(uintptr(0)) == 4 {
		hit, _, _ := occlusionWindowAt.Call(uintptr(x), uintptr(y))
		return hit
	}
	hit, _, _ := occlusionWindowAt.Call(uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32))
	return hit
}

func scanClientArea(hwnd uintptr, game occlusionWindow, rect windows.Rect, at func(int32, int32) uintptr, inspect func(uintptr) (occlusionWindow, error)) (uint32, error) {
	width, height := rect.Right-rect.Left, rect.Bottom-rect.Top
	if width <= 0 || height <= 0 {
		return 0, errors.New("game client area is empty")
	}
	// 每格只取中心点。相同的子窗口或浮层只需查一次进程及可见性。
	cols, rows := min(width, 64), min(height, 36)
	seen := make(map[uintptr]bool)
	hitWindow := false
	for row := range rows {
		y := rect.Top + (2*row+1)*height/(2*rows)
		for col := range cols {
			x := rect.Left + (2*col+1)*width/(2*cols)
			hit := at(x, y)
			if hit == 0 {
				continue
			}
			hitWindow = true
			if hit == hwnd || seen[hit] {
				continue
			}
			seen[hit] = true
			w, err := inspect(hit)
			switch err {
			case errInvalidWindow, errWindowMinimized, errWindowHidden:
				continue // 采样期间窗口可能已关闭或隐藏
			case nil:
			default:
				return 0, err
			}
			if !w.clickThrough && w.pid != game.pid && (game.rootOwner == 0 || w.rootOwner != game.rootOwner) {
				return w.pid, nil
			}
		}
	}
	if !hitWindow {
		return 0, errors.New("no window found at any game client sample")
	}
	return 0, nil
}

func occludingProcessName(pid uint32) string {
	fallback := fmt.Sprintf("PID %d", pid)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return fallback
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil || size == 0 {
		return fallback
	}
	return filepath.Base(windows.UTF16ToString(buf[:size]))
}
