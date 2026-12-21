package windowcheck

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDetectOcclusionInvalidHandle(t *testing.T) {
	if name, err := detectOcclusion(0); name != "" || !errors.Is(err, errInvalidWindow) {
		t.Fatalf("detectOcclusion(0) = %q, %v", name, err)
	}
}

func TestScanClientArea(t *testing.T) {
	game := occlusionWindow{pid: 42, rootOwner: 10}
	rect := windows.Rect{Left: -1920, Top: -200, Right: -640, Bottom: 520}
	lookupErr := errors.New("lookup failed")
	for _, tc := range []struct {
		name string
		hit  occlusionWindow
		err  error
		want uint32
	}{
		{"游戏子窗口", occlusionWindow{pid: 42, rootOwner: 11}, nil, 0},
		{"同一所有者的模态窗口", occlusionWindow{pid: 56, rootOwner: 10}, nil, 0},
		{"鼠标穿透浮层", occlusionWindow{pid: 56, clickThrough: true}, nil, 0},
		{"已销毁", occlusionWindow{}, errInvalidWindow, 0},
		{"已最小化", occlusionWindow{}, errWindowMinimized, 0},
		{"隐藏或已被 DWM 隐藏", occlusionWindow{}, errWindowHidden, 0},
		{"其他进程", occlusionWindow{pid: 56, rootOwner: 30}, nil, 56},
		{"查询失败", occlusionWindow{}, lookupErr, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			queries, samples := 0, 0
			got, err := scanClientArea(10, game, rect, func(x, y int32) uintptr {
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
			})
			var wantErr error
			if tc.err == lookupErr {
				wantErr = lookupErr
			}
			if got != tc.want || !errors.Is(err, wantErr) {
				t.Fatalf("scanClientArea = %d, %v", got, err)
			}
			if queries != 1 || (tc.want != 0 && samples != 1) {
				t.Fatalf("queries=%d samples=%d", queries, samples)
			}
		})
	}
}

func TestScanClientAreaContinuesPastIgnoredWindows(t *testing.T) {
	game := occlusionWindow{pid: 42, rootOwner: 10}
	rect := windows.Rect{Left: -2, Right: 2, Bottom: 1}
	got, err := scanClientArea(10, game, rect, func(x, _ int32) uintptr {
		return []uintptr{0, 10, 20, 30}[x+2]
	}, func(hit uintptr) (occlusionWindow, error) {
		return occlusionWindow{pid: uint32(hit), clickThrough: hit == 20}, nil
	})
	if err != nil || got != 30 {
		t.Fatalf("scanClientArea = %d, %v", got, err)
	}
	if _, err := scanClientArea(10, game, windows.Rect{}, nil, nil); err == nil {
		t.Fatal("empty client area accepted")
	}
}

func TestScanClientAreaRequiresAWindow(t *testing.T) {
	rect := windows.Rect{Right: 1280, Bottom: 720}
	_, err := scanClientArea(10, occlusionWindow{pid: 42}, rect, func(int32, int32) uintptr { return 0 }, nil)
	if err == nil {
		t.Fatal("all samples missed every window but the screen was accepted")
	}
}
