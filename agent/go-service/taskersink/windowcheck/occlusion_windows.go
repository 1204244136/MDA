package windowcheck

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	gaRoot                 = 2
	gwHwndPrev             = 3
	gwOwner                = 4
	maxOwnerDepth          = 32
	maxWindows             = 1024
	gwlExStyle             = ^uintptr(19)
	wsExTopmost            = 0x00000008
	wsExLayered            = 0x00080000
	wsExTransparent        = 0x00000020
	wdaExcludeFromCapture  = 0x00000011
)

var (
	errInvalidWindow   = errors.New("invalid game window")
	errWindowMinimized = errors.New("game window is minimized")
	errWindowHidden    = errors.New("game window is hidden or cloaked")

	occlusionUser32             = windows.NewLazySystemDLL("user32.dll")
	occlusionSetThreadDPI       = occlusionUser32.NewProc("SetThreadDpiAwarenessContext")
	occlusionGetClientRect      = occlusionUser32.NewProc("GetClientRect")
	occlusionToScreen           = occlusionUser32.NewProc("ClientToScreen")
	occlusionWindowAt           = occlusionUser32.NewProc("WindowFromPoint")
	occlusionGetAncestor        = occlusionUser32.NewProc("GetAncestor")
	occlusionGetWindow          = occlusionUser32.NewProc("GetWindow")
	occlusionGetWindowRect      = occlusionUser32.NewProc("GetWindowRect")
	occlusionGetDisplayAffinity = occlusionUser32.NewProc("GetWindowDisplayAffinity")
	occlusionIsIconic           = occlusionUser32.NewProc("IsIconic")
	occlusionGetStyle           = occlusionUser32.NewProc("GetWindowLongW")
)

// hitBlacklist 按命中测试判定：仅收录已确认持续遮挡画面的桌宠、弹窗和悬浮工具。
// 刻意不包含 explorer.exe：MDA 在 MaaFramework 的 ensure_window_on_screen 之前执行，
// 且后台进程切 TOPMOST→NOTOPMOST 不激活无边框全屏游戏，任务栏可能暂留在游戏上方，仅打日志观察。
var hitBlacklist = []string{
	"wuwatappo.exe",           // 鸣潮桌宠
	"LenovoAppStore.exe",      // 联想应用商店
	"avpui.exe",               // 卡巴斯基
	"BaiduNetdiskUnite.exe",   // 百度网盘
	"TX Mascot.exe",           // 华硕天选姬
	"QMBootTimeOptimizer.exe", // 腾讯电脑管家开机优化
	"WiseTurbo.exe",           // Wise Care 365
}

// overlapBlacklist 按窗口矩形重叠判定：适合锁定后点击穿透但仍覆盖画面的桌面歌词。
var overlapBlacklist = []string{
	"QQMusic.exe",    // QQ 音乐桌面歌词
	"cloudmusic.exe", // 网易云音乐桌面歌词
}

type occlusionReport struct {
	hitPoints                       map[string]int // 64x36 网格命中测试中每个非游戏进程拦截的点数
	overlapping                     []string       // Z 序在游戏之上且与客户区重叠的可见窗口进程名（排序去重）
	hasNonTopmostHit                bool           // 是否存在非置顶普通窗口命中客户区（可通过拉前台恢复）
	hasNonTopmostBlacklistedOverlap bool           // 是否存在非置顶黑名单窗口与客户区重叠
}

// detectOcclusion 分别通过客户区命中测试和 Z 序矩形重叠采集遮挡进程，避免将透明覆盖层或防截屏浮层误判为遮挡。
func detectOcclusion(hwnd uintptr) (report occlusionReport, err error) {
	if hwnd == 0 || !windows.IsWindow(windows.HWND(hwnd)) {
		return occlusionReport{}, errInvalidWindow
	}
	// 客户区换算和命中测试必须在同一线程、同一物理像素坐标系中进行。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := occlusionSetThreadDPI.Find(); err != nil {
		return occlusionReport{}, fmt.Errorf("SetThreadDpiAwarenessContext: %w", err)
	}
	const perMonitorV2 = ^uintptr(3)
	previous, _, callErr := occlusionSetThreadDPI.Call(perMonitorV2)
	if previous == 0 {
		return occlusionReport{}, fmt.Errorf("SetThreadDpiAwarenessContext: %w", callErr)
	}
	defer func() {
		if ok, _, e := occlusionSetThreadDPI.Call(previous); ok == 0 {
			err = errors.Join(err, fmt.Errorf("restore thread DPI context: %w", e))
		}
	}()

	target, err := inspectOcclusionWindow(hwnd)
	if err != nil {
		return occlusionReport{}, err
	}
	var rect windows.Rect
	if ok, _, e := occlusionGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 {
		return occlusionReport{}, fmt.Errorf("GetClientRect: %w", e)
	}
	var origin struct{ X, Y int32 }
	if ok, _, e := occlusionToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); ok == 0 {
		return occlusionReport{}, fmt.Errorf("ClientToScreen: %w", e)
	}
	rect.Left, rect.Top = rect.Left+origin.X, rect.Top+origin.Y
	rect.Right, rect.Bottom = rect.Right+origin.X, rect.Bottom+origin.Y

	hitPoints, hasNonTopmostHit, err := scanClientArea(hwnd, target, rect, windowAtPoint, inspectOcclusionWindow, occludingProcessName)
	if err != nil {
		return occlusionReport{}, err
	}
	overlapping, hasNonTopmostBlacklistedOverlap, err := scanOverlappingWindows(target.root, target, rect, prevWindow, inspectOcclusionWindow, getWindowRect, occludingProcessName)
	if err != nil {
		return occlusionReport{}, err
	}
	return occlusionReport{
		hitPoints:                       hitPoints,
		overlapping:                     overlapping,
		hasNonTopmostHit:                hasNonTopmostHit,
		hasNonTopmostBlacklistedOverlap: hasNonTopmostBlacklistedOverlap,
	}, nil
}

type occlusionWindow struct {
	root                uintptr
	pid                 uint32
	rootOwner           uintptr
	clickThrough        bool
	topmost             bool
	excludedFromCapture bool
}

func inspectOcclusionWindow(hwnd uintptr) (occlusionWindow, error) {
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
	w := occlusionWindow{root: root}
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(root), &w.pid); err != nil {
		return occlusionWindow{}, fmt.Errorf("GetWindowThreadProcessId: %w", err)
	}
	w.rootOwner = getRootOwner(root)
	style, _, _ := occlusionGetStyle.Call(root, gwlExStyle)
	const layeredTransparent = wsExLayered | wsExTransparent
	w.clickThrough = style&layeredTransparent == layeredTransparent
	w.topmost = style&wsExTopmost != 0
	// 仅过滤 WDA_EXCLUDEFROMCAPTURE：WDA_MONITOR 在 ScreenDC 截图中表现为纯黑块，确实遮挡画面。
	if occlusionGetDisplayAffinity.Find() == nil {
		var affinity uint32
		if ok, _, _ := occlusionGetDisplayAffinity.Call(root, uintptr(unsafe.Pointer(&affinity))); ok != 0 && affinity == wdaExcludeFromCapture {
			w.excludedFromCapture = true
		}
	}
	return w, nil
}

// getRootOwner 沿 GW_OWNER 链向上查找顶层 owner，避免 GA_ROOTOWNER 在非 WS_POPUP 的 owned 窗口处提前停止。
func getRootOwner(hwnd uintptr) uintptr {
	current := hwnd
	for range maxOwnerDepth {
		if current == 0 {
			break
		}
		owner, _, _ := occlusionGetWindow.Call(current, gwOwner)
		if owner == 0 {
			break
		}
		current = owner
	}
	return current
}

func prevWindow(hwnd uintptr) uintptr {
	prev, _, _ := occlusionGetWindow.Call(hwnd, gwHwndPrev)
	return prev
}

func getWindowRect(hwnd uintptr) (windows.Rect, bool) {
	var rect windows.Rect
	ok, _, _ := occlusionGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, ok != 0
}

func intersects(a, b windows.Rect) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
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

func scanClientArea(
	hwnd uintptr,
	game occlusionWindow,
	rect windows.Rect,
	at func(int32, int32) uintptr,
	inspect func(uintptr) (occlusionWindow, error),
	nameOf func(uint32) string,
) (map[string]int, bool, error) {
	width, height := rect.Right-rect.Left, rect.Bottom-rect.Top
	if width <= 0 || height <= 0 {
		return nil, false, errors.New("game client area is empty")
	}
	type cachedHit struct {
		win     occlusionWindow
		ignored bool
	}
	// 缓存每个句柄的查询结果，但同一窗口每次命中采样点都计入 hitPoints。
	inspected := make(map[uintptr]cachedHit)
	pidNames := make(map[uint32]string)
	var hitPoints map[string]int
	hasNonTopmostHit := false

	cols, rows := min(width, 64), min(height, 36)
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
			if hit == hwnd {
				continue
			}
			cached, ok := inspected[hit]
			if !ok {
				w, err := inspect(hit)
				switch err {
				case errInvalidWindow, errWindowMinimized, errWindowHidden:
					cached = cachedHit{ignored: true}
				case nil:
					if w.clickThrough || w.excludedFromCapture || w.pid == game.pid || (game.rootOwner != 0 && w.rootOwner == game.rootOwner) {
						cached = cachedHit{ignored: true}
					} else {
						cached = cachedHit{win: w}
					}
				default:
					return nil, false, err
				}
				inspected[hit] = cached
			}
			if cached.ignored {
				continue
			}
			name, ok := pidNames[cached.win.pid]
			if !ok {
				name = nameOf(cached.win.pid)
				pidNames[cached.win.pid] = name
			}
			if hitPoints == nil {
				hitPoints = make(map[string]int)
			}
			hitPoints[name]++
			if !cached.win.topmost {
				hasNonTopmostHit = true
			}
		}
	}
	if !hitWindow {
		return nil, false, errors.New("no window found at any game client sample")
	}
	return hitPoints, hasNonTopmostHit, nil
}

func scanOverlappingWindows(
	gameRoot uintptr,
	game occlusionWindow,
	gameRect windows.Rect,
	prevOf func(uintptr) uintptr,
	inspect func(uintptr) (occlusionWindow, error),
	rectOf func(uintptr) (windows.Rect, bool),
	nameOf func(uint32) string,
) ([]string, bool, error) {
	pidNames := make(map[uint32]string)
	var overlapping []string
	hasNonTopmostBlacklistedOverlap := false
	current := gameRoot
	for range maxWindows {
		prev := prevOf(current)
		if prev == 0 {
			break
		}
		current = prev
		w, err := inspect(prev)
		switch err {
		case errInvalidWindow, errWindowMinimized, errWindowHidden:
			continue
		case nil:
		default:
			return nil, false, err
		}
		if w.excludedFromCapture || w.pid == game.pid || (game.rootOwner != 0 && w.rootOwner == game.rootOwner) {
			continue
		}
		rect, ok := rectOf(prev)
		if !ok || !intersects(rect, gameRect) {
			continue
		}
		name, ok := pidNames[w.pid]
		if !ok {
			name = nameOf(w.pid)
			pidNames[w.pid] = name
		}
		overlapping = append(overlapping, name)
		if !w.topmost && isInList(overlapBlacklist, name) {
			hasNonTopmostBlacklistedOverlap = true
		}
	}
	return sortUniqueFold(overlapping), hasNonTopmostBlacklistedOverlap, nil
}

func matchBlacklist(report occlusionReport) []string {
	var hits []string
	for p := range report.hitPoints {
		if isInList(hitBlacklist, p) {
			hits = append(hits, p)
		}
	}
	for _, p := range report.overlapping {
		if isInList(overlapBlacklist, p) {
			hits = append(hits, p)
		}
	}
	return sortUniqueFold(hits)
}

func isInList(list []string, name string) bool {
	return slices.ContainsFunc(list, func(entry string) bool { return strings.EqualFold(name, entry) })
}

func sortUniqueFold(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	slices.SortFunc(items, func(a, b string) int {
		if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return slices.CompactFunc(items, strings.EqualFold)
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
