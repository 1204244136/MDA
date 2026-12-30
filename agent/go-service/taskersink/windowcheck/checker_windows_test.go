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
		report occlusionReport
		err    error
	}
	clear := observation{}
	minimized := observation{err: errWindowMinimized}
	todeskTopmost := observation{report: occlusionReport{
		hitPoints:   map[string]int{"ToDesk.exe": 8},
		overlapping: []string{"ToDesk.exe"},
	}}
	codeBehind := observation{report: occlusionReport{
		hitPoints:        map[string]int{"Code.exe": 200},
		hasNonTopmostHit: true,
	}}
	codePlusTodesk := observation{report: occlusionReport{
		hitPoints:        map[string]int{"Code.exe": 200, "ToDesk.exe": 8},
		overlapping:      []string{"Code.exe", "ToDesk.exe"},
		hasNonTopmostHit: true,
	}}
	petTopmost := observation{report: occlusionReport{
		hitPoints: map[string]int{"WuwaTappo.exe": 40},
	}}
	petBehind := observation{report: occlusionReport{
		hitPoints:        map[string]int{"WuwaTappo.exe": 40},
		hasNonTopmostHit: true,
	}}
	lyricsLockedTopmost := observation{report: occlusionReport{
		overlapping: []string{"QQMusic.exe"},
	}}
	lyricsLockedBehind := observation{report: occlusionReport{
		overlapping:                     []string{"QQMusic.exe"},
		hasNonTopmostBlacklistedOverlap: true,
	}}
	multiBlocked := observation{report: occlusionReport{
		hitPoints:   map[string]int{"WuwaTappo.exe": 12},
		overlapping: []string{"cloudmusic.exe", "QQMusic.exe"},
	}}
	for _, tc := range []struct {
		name      string
		frames    []observation
		restores  int
		want      error
		wantDelay time.Duration
	}{
		{"无遮挡不抢焦点", []observation{clear}, 0, nil, 0},
		{"仅 ToDesk 置顶浮层放行且不抢焦点", []observation{todeskTopmost}, 0, nil, 0},
		{"非黑名单普通窗口拉起后放行", []observation{codeBehind, codeBehind, clear}, 1, nil, 200 * time.Millisecond},
		{"普通窗口拉起后仅剩 ToDesk 浮层提前结束等待", []observation{codePlusTodesk, todeskTopmost}, 1, nil, 100 * time.Millisecond},
		{"非黑名单普通窗口拉不动仍放行", []observation{codeBehind}, 1, nil, 500 * time.Millisecond},
		{"等待最小化还原", []observation{minimized, minimized, clear}, 1, nil, 200 * time.Millisecond},
		{"窗口仍处于最小化", []observation{minimized}, 1, errWindowMinimized, 500 * time.Millisecond},
		{"隐藏窗口不强行显示", []observation{{err: errWindowHidden}}, 0, errWindowHidden, 0},
		{"恢复期间游戏退出", []observation{codeBehind, {err: errInvalidWindow}}, 1, errInvalidWindow, 100 * time.Millisecond},
		{"置顶黑名单进程直接拦停", []observation{petTopmost}, 0, blockedBy("WuwaTappo.exe"), 0},
		{"非置顶黑名单窗口拉起后放行", []observation{petBehind, clear}, 1, nil, 100 * time.Millisecond},
		{"非置顶黑名单窗口拉不动则拦停", []observation{petBehind}, 1, blockedBy("WuwaTappo.exe"), 500 * time.Millisecond},
		{"置顶锁定桌面歌词直接拦停", []observation{lyricsLockedTopmost}, 0, blockedBy("QQMusic.exe"), 0},
		{"非置顶锁定桌面歌词拉起后放行", []observation{lyricsLockedBehind, clear}, 1, nil, 100 * time.Millisecond},
		{"多黑名单合并提示", []observation{multiBlocked}, 0, blockedBy("cloudmusic.exe, QQMusic.exe, WuwaTappo.exe"), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var checks, restores int
			var delay time.Duration
			err := ensureVisible(42, func(hwnd uintptr) (occlusionReport, error) {
				if hwnd != 42 || checks > 10 {
					t.Fatalf("unexpected inspection: hwnd=%d, checks=%d", hwnd, checks)
				}
				next := tc.frames[min(checks, len(tc.frames)-1)]
				checks++
				return next.report, next.err
			}, func(hwnd uintptr, restoreMinimized bool) {
				if hwnd != 42 || restoreMinimized != errors.Is(tc.frames[0].err, errWindowMinimized) {
					t.Fatalf("unexpected restore: hwnd=%d, minimized=%v", hwnd, restoreMinimized)
				}
				restores++
			}, func(d time.Duration) { delay += d })
			if !errors.Is(err, tc.want) || restores != tc.restores || checks < len(tc.frames) || delay != tc.wantDelay {
				t.Fatalf("err=%v (want %v), restores=%d (want %d), checks=%d, delay=%v (want %v)",
					err, tc.want, restores, tc.restores, checks, delay, tc.wantDelay)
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
