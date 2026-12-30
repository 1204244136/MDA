package windowcheck

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDetectOcclusionInvalidHandle(t *testing.T) {
	if report, err := detectOcclusion(0); len(report.hitPoints) != 0 || len(report.overlapping) != 0 || !errors.Is(err, errInvalidWindow) {
		t.Fatalf("detectOcclusion(0) = %+v, %v", report, err)
	}
}

func TestScanClientArea(t *testing.T) {
	game := occlusionWindow{root: 10, pid: 42, rootOwner: 10}
	rect := windows.Rect{Left: -1920, Top: -200, Right: -640, Bottom: 520}
	lookupErr := errors.New("lookup failed")
	for _, tc := range []struct {
		name           string
		hit            occlusionWindow
		err            error
		wantPoints     map[string]int
		wantNonTopmost bool
	}{
		{"游戏子窗口", occlusionWindow{pid: 42, rootOwner: 11}, nil, nil, false},
		{"同一所有者的模态窗口", occlusionWindow{pid: 56, rootOwner: 10}, nil, nil, false},
		{"鼠标穿透浮层", occlusionWindow{pid: 56, clickThrough: true}, nil, nil, false},
		{"防截屏浮层", occlusionWindow{pid: 56, excludedFromCapture: true}, nil, nil, false},
		{"已销毁", occlusionWindow{}, errInvalidWindow, nil, false},
		{"已最小化", occlusionWindow{}, errWindowMinimized, nil, false},
		{"隐藏或已被 DWM 隐藏", occlusionWindow{}, errWindowHidden, nil, false},
		{"其他普通进程", occlusionWindow{pid: 56, rootOwner: 30}, nil, map[string]int{"proc56.exe": 4}, true},
		{"其他置顶进程", occlusionWindow{pid: 56, rootOwner: 30, topmost: true}, nil, map[string]int{"proc56.exe": 4}, false},
		{"查询失败", occlusionWindow{}, lookupErr, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			queries, samples, nameLookups := 0, 0, 0
			points, hasNonTopmost, err := scanClientArea(10, game, rect, func(x, y int32) uintptr {
				samples++
				if x < rect.Left || x >= rect.Right || y < rect.Top || y >= rect.Bottom {
					t.Fatalf("sample outside client: (%d, %d)", x, y)
				}
				if x-rect.Left < 40 && y-rect.Top < 40 {
					return 20
				}
				return 10
			}, func(hit uintptr) (occlusionWindow, error) {
				if hit != 20 {
					t.Fatalf("unexpected handle %d", hit)
				}
				queries++
				return tc.hit, tc.err
			}, func(pid uint32) string {
				nameLookups++
				return fmt.Sprintf("proc%d.exe", pid)
			})
			var wantErr error
			if tc.err == lookupErr {
				wantErr = lookupErr
			}
			if !errors.Is(err, wantErr) || hasNonTopmost != tc.wantNonTopmost || fmt.Sprint(points) != fmt.Sprint(tc.wantPoints) {
				t.Fatalf("scanClientArea = %v, nonTopmost=%v, err=%v", points, hasNonTopmost, err)
			}
			if queries != 1 {
				t.Fatalf("expected handle cache to inspect once, got %d", queries)
			}
			if tc.err != lookupErr && samples != 64*36 {
				t.Fatalf("expected full 64x36 scan, got %d samples", samples)
			}
			if len(tc.wantPoints) > 0 && nameLookups != 1 {
				t.Fatalf("expected pid name cache to lookup once, got %d", nameLookups)
			}
		})
	}
}

func TestScanClientAreaAccumulatesMultipleWindows(t *testing.T) {
	game := occlusionWindow{root: 10, pid: 42, rootOwner: 10}
	rect := windows.Rect{Left: -3, Right: 3, Bottom: 1}
	handles := []uintptr{0, 10, 20, 30, 31, 40}
	points, hasNonTopmost, err := scanClientArea(10, game, rect, func(x, _ int32) uintptr {
		return handles[x+3]
	}, func(hit uintptr) (occlusionWindow, error) {
		switch hit {
		case 20:
			return occlusionWindow{pid: 20, clickThrough: true}, nil
		case 30, 31:
			return occlusionWindow{pid: 30, topmost: true}, nil
		case 40:
			return occlusionWindow{pid: 40, excludedFromCapture: true}, nil
		default:
			return occlusionWindow{}, nil
		}
	}, func(pid uint32) string {
		return fmt.Sprintf("pid%d.exe", pid)
	})
	if err != nil || hasNonTopmost || len(points) != 1 || points["pid30.exe"] != 2 {
		t.Fatalf("points=%v, hasNonTopmost=%v, err=%v", points, hasNonTopmost, err)
	}
	if _, _, err := scanClientArea(10, game, windows.Rect{}, nil, nil, nil); err == nil {
		t.Fatal("empty client area accepted")
	}
}

func TestScanClientAreaRequiresAWindow(t *testing.T) {
	rect := windows.Rect{Right: 1280, Bottom: 720}
	_, _, err := scanClientArea(10, occlusionWindow{pid: 42}, rect, func(int32, int32) uintptr { return 0 }, nil, nil)
	if err == nil {
		t.Fatal("all samples missed every window but the screen was accepted")
	}
}

func TestScanOverlappingWindows(t *testing.T) {
	game := occlusionWindow{root: 10, pid: 42, rootOwner: 10}
	gameRect := windows.Rect{Left: 0, Top: 0, Right: 1280, Bottom: 720}
	chain := map[uintptr]uintptr{
		10: 20, // 隐藏
		20: 30, // 防截屏
		30: 40, // 游戏同进程
		40: 50, // 同所有者
		50: 60, // 不相交
		60: 70, // 点击穿透但重叠的桌面歌词（非置顶）
		70: 80, // 重复进程（置顶）
		80: 90, // 非黑名单重叠窗口
	}
	wins := map[uintptr]struct {
		win  occlusionWindow
		err  error
		rect windows.Rect
		name string
	}{
		20: {err: errWindowHidden},
		30: {win: occlusionWindow{pid: 30, excludedFromCapture: true}, rect: gameRect, name: "hidden.exe"},
		40: {win: occlusionWindow{pid: 42, rootOwner: 99}, rect: gameRect, name: "game.exe"},
		50: {win: occlusionWindow{pid: 50, rootOwner: 10}, rect: gameRect, name: "modal.exe"},
		60: {win: occlusionWindow{pid: 60}, rect: windows.Rect{Left: 1300, Top: 0, Right: 1500, Bottom: 100}, name: "far.exe"},
		70: {win: occlusionWindow{pid: 70, clickThrough: true, topmost: false}, rect: windows.Rect{Left: 100, Top: 600, Right: 500, Bottom: 700}, name: "qqmusic.exe"},
		80: {win: occlusionWindow{pid: 80, clickThrough: true, topmost: true}, rect: windows.Rect{Left: 100, Top: 600, Right: 500, Bottom: 700}, name: "QQMusic.exe"},
		90: {win: occlusionWindow{pid: 90, topmost: true}, rect: windows.Rect{Left: 0, Top: 0, Right: 50, Bottom: 50}, name: "ToDesk.exe"},
	}
	overlapping, nonTopmostBlacklisted, err := scanOverlappingWindows(
		10,
		game,
		gameRect,
		func(h uintptr) uintptr { return chain[h] },
		func(h uintptr) (occlusionWindow, error) { return wins[h].win, wins[h].err },
		func(h uintptr) (windows.Rect, bool) { return wins[h].rect, true },
		func(pid uint32) string { return wins[uintptr(pid)].name },
	)
	want := []string{"QQMusic.exe", "ToDesk.exe"}
	if err != nil || !nonTopmostBlacklisted || !slices.Equal(overlapping, want) {
		t.Fatalf("overlapping=%v, nonTopmostBlacklisted=%v, err=%v", overlapping, nonTopmostBlacklisted, err)
	}
}

func TestScanOverlappingWindowsCapsTraversal(t *testing.T) {
	calls := 0
	overlapping, nonTopmostBlacklisted, err := scanOverlappingWindows(
		10,
		occlusionWindow{root: 10, pid: 42},
		windows.Rect{Right: 100, Bottom: 100},
		func(h uintptr) uintptr {
			calls++
			return h + 1
		},
		func(uintptr) (occlusionWindow, error) { return occlusionWindow{}, errWindowHidden },
		func(uintptr) (windows.Rect, bool) { return windows.Rect{}, false },
		func(uint32) string { return "x.exe" },
	)
	if err != nil || nonTopmostBlacklisted || len(overlapping) != 0 || calls != maxWindows {
		t.Fatalf("overlapping=%v, nonTopmostBlacklisted=%v, err=%v, calls=%d", overlapping, nonTopmostBlacklisted, err, calls)
	}
}

func TestMatchBlacklist(t *testing.T) {
	for _, tc := range []struct {
		name   string
		report occlusionReport
		want   []string
	}{
		{
			name: "非黑名单进程不拦截",
			report: occlusionReport{
				hitPoints:   map[string]int{"ToDesk.exe": 10, "explorer.exe": 128, "Code.exe": 200},
				overlapping: []string{"ToDesk.exe", "explorer.exe", "wuwatappo.exe"},
			},
			want: nil,
		},
		{
			name: "桌宠仅点击命中时拦截",
			report: occlusionReport{
				hitPoints: map[string]int{"WuwaTappo.exe": 5},
			},
			want: []string{"WuwaTappo.exe"},
		},
		{
			name: "桌面歌词重叠命中时拦截",
			report: occlusionReport{
				overlapping: []string{"cloudmusic.exe", "QQMusic.exe"},
			},
			want: []string{"cloudmusic.exe", "QQMusic.exe"},
		},
		{
			name: "多路命中去重并排序",
			report: occlusionReport{
				hitPoints:   map[string]int{"wuwatappo.exe": 3, "avpui.exe": 2},
				overlapping: []string{"qqmusic.exe", "QQMusic.exe"},
			},
			want: []string{"avpui.exe", "QQMusic.exe", "wuwatappo.exe"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := matchBlacklist(tc.report)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("matchBlacklist = %v, want %v", got, tc.want)
			}
		})
	}
}
