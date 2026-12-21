package windowcheck

import (
	"errors"
	"testing"
	"time"

	"github.com/1204244136/MDA/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestScreenDCTarget(t *testing.T) {
	front := &pienv.Controller{Type: "Win32", Win32: &pienv.Win32Config{Screencap: "ScreenDC"}}
	for _, tc := range []struct {
		name, info string
		pi         *pienv.Controller
		want       uintptr
		fail       bool
	}{
		{"调试器没有 PI", `{"type":"win32","hwnd":3674720,"screencap_method":32}`, nil, 3674720, false},
		{"旧版前台控制器", `{"type":"win32","hwnd":10,"screencap_method":32,"mouse_method":1}`, front, 10, false},
		{"实际后台配置优先", `{"type":"win32","hwnd":10,"screencap_method":16}`, front, 0, false},
		{"多方式测速未指定 ScreenDC", `{"type":"win32","hwnd":10,"screencap_method":-1}`, front, 0, false},
		{"缺少截图方式时读取 PI", `{"type":"Win32","hwnd":10}`, front, 10, false},
		{"前台配置缺少窗口句柄", `{}`, front, 0, true},
		{"不猜测截图方式", `{"type":"win32","hwnd":10}`, nil, 0, false},
		{"非 Windows 控制器", `{"type":"adb","screencap_methods":32}`, front, 0, false},
		{"未绑定窗口", `{"type":"win32","screencap_method":32}`, nil, 0, true},
		{"无效信息", `{`, front, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := screenDCTarget(tc.info, tc.pi)
			if got != tc.want || (err != nil) != tc.fail {
				t.Fatalf("hwnd=%d, err=%v", got, err)
			}
		})
	}
}

func TestEnsureVisible(t *testing.T) {
	type observation struct {
		process string
		err     error
	}
	covered := observation{process: "Code.exe"}
	minimized := observation{err: errWindowMinimized}
	clear := observation{}
	for _, tc := range []struct {
		name     string
		frames   []observation
		restores int
		want     error
	}{
		{"无遮挡不抢焦点", []observation{clear}, 0, nil},
		{"窗口恢复后放行", []observation{covered, covered, clear}, 1, nil},
		{"等待最小化还原", []observation{minimized, minimized, clear}, 1, nil},
		{"仍被遮挡时报告当前进程", []observation{covered, {process: "overlay.exe"}}, 1, blockedBy("overlay.exe")},
		{"恢复期间游戏退出", []observation{covered, {err: errInvalidWindow}}, 1, errInvalidWindow},
		{"窗口仍处于最小化", []observation{minimized}, 1, errWindowMinimized},
		{"隐藏窗口不强行显示", []observation{{err: errWindowHidden}}, 0, errWindowHidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var checks, restores int
			var delay time.Duration
			err := ensureVisible(42, func(hwnd uintptr) (string, error) {
				if hwnd != 42 || checks > 10 {
					t.Fatalf("unexpected inspection: hwnd=%d, checks=%d", hwnd, checks)
				}
				next := tc.frames[min(checks, len(tc.frames)-1)]
				checks++
				return next.process, next.err
			}, func(hwnd uintptr, restoreMinimized bool) {
				if hwnd != 42 || restoreMinimized != (tc.frames[0] == minimized) {
					t.Fatalf("unexpected restore: hwnd=%d, minimized=%v", hwnd, restoreMinimized)
				}
				restores++
			}, func(d time.Duration) { delay += d })
			if !errors.Is(err, tc.want) || restores != tc.restores || checks < len(tc.frames) {
				t.Fatalf("err=%v, restores=%d, checks=%d", err, restores, checks)
			}
			if delay > 500*time.Millisecond || (tc.restores == 0 && delay != 0) {
				t.Fatalf("unexpected wait: %v", delay)
			}
		})
	}
}

func TestPendingWindowChecks(t *testing.T) {
	s := &checker{}
	for _, entry := range []string{"MaaTaskerPostStop", "QuotaDisplayMain", "MapPushingFlow", "CustomBurstMain"} {
		detail := maa.TaskerTaskDetail{TaskID: 1, Entry: entry}
		s.OnTaskerTask(nil, maa.EventStatusStarting, detail)
		_, pending := s.pending.Load(detail.TaskID)
		if pending != (entry == "MapPushingFlow" || entry == "CustomBurstMain") {
			t.Fatalf("entry=%s, pending=%v", entry, pending)
		}
		s.OnTaskerTask(nil, maa.EventStatusFailed, detail)
		if _, pending := s.pending.Load(detail.TaskID); pending {
			t.Fatal("task ended before its first node but still has a pending check")
		}
	}
}
