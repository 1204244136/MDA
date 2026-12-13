package launchgamepc

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MaaXYZ/maa-framework-go/v4"
)

func TestLauncherOption(t *testing.T) {
	for _, tc := range []struct {
		json string
		want string
		fail bool
	}{
		{`{}`, "", false},
		{`{"LaunchGamePCLauncherPath":"Auto","LaunchGamePCLauncherExe":{"LauncherExe":"unused"}}`, "", false},
		{`{"LaunchGamePCLauncherPath":"Manual","LaunchGamePCLauncherExe":{"LauncherExe":"D:\\Games\\nikke_launcher.exe"}}`, `D:\Games\nikke_launcher.exe`, false},
		{`{"LaunchGamePCLauncherPath":"Manual"}`, "", true},
		{`{"LaunchGamePCLauncherPath":"invalid"}`, "", true},
		{`{`, "", true},
	} {
		got, err := launcherOption([]string{tc.json})
		if got != tc.want || (err != nil) != tc.fail {
			t.Errorf("launcherOption(%s) = %q, %v", tc.json, got, err)
		}
	}
}

type replayDesktop struct {
	steps    []desktopState
	actions  []string
	openedAt time.Time
}

func (pc *replayDesktop) inspect() (desktopState, error) {
	if len(pc.steps) == 0 {
		return desktopState{}, errors.New("no more observations")
	}
	s := pc.steps[0]
	pc.steps = pc.steps[1:]
	return s, nil
}

func (pc *replayDesktop) open(path string) error {
	pc.openedAt = time.Now()
	if path == "" {
		path = "auto"
	}
	pc.actions = append(pc.actions, "open "+path)
	return nil
}

func (pc *replayDesktop) tryStart(w *maa.DesktopWindow) (bool, error) {
	pc.actions = append(pc.actions, w.WindowName)
	return w.WindowName == "ready", nil
}

func (pc *replayDesktop) disconnect() { pc.actions = append(pc.actions, "release") }

func TestLaunchSequence(t *testing.T) {
	login := desktopState{launcher: &maa.DesktopWindow{WindowName: "login"}}
	ready := desktopState{launcher: &maa.DesktopWindow{WindowName: "ready"}}
	gap := desktopState{launcherRunning: true}
	starting := desktopState{gameRunning: true, launcher: ready.launcher}
	running := desktopState{game: &maa.DesktopWindow{WindowName: "NIKKE"}, launcher: ready.launcher}
	for _, tc := range []struct {
		name    string
		steps   []desktopState
		actions []string
	}{
		{"running", []desktopState{running}, nil},
		{"game creating window", []desktopState{starting, ready, running}, []string{"release"}},
		{"reuse", []desktopState{ready, ready, starting, running}, []string{"ready", "release"}},
		{"login in progress", []desktopState{gap, login, gap, ready, running}, []string{"login", "ready", "release"}},
		{"cold start", []desktopState{{}, {}, login, {}, ready, ready, running}, []string{"open manual", "login", "ready", "release"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pc := &replayDesktop{steps: tc.steps}
			args := []string{`{"LaunchGamePCLauncherPath":"Manual","LaunchGamePCLauncherExe":{"LauncherExe":"manual"}}`}
			if err := launch(pc, args, time.Minute, 0); err != nil {
				t.Fatal(err)
			}
			if len(pc.steps) != 0 || !reflect.DeepEqual(pc.actions, tc.actions) {
				t.Fatalf("remaining steps %d, actions %v, want %v", len(pc.steps), pc.actions, tc.actions)
			}
		})
	}
}

func TestLaunchNeedsGameWindow(t *testing.T) {
	pc := &replayDesktop{steps: []desktopState{{gameRunning: true}}}
	if err := launch(pc, nil, time.Minute, 0); err == nil {
		t.Fatal("process without a window must not signal readiness")
	}
	pc = &replayDesktop{steps: []desktopState{{}}}
	if err := launch(pc, nil, -time.Second, 0); err == nil || len(pc.actions) > 0 {
		t.Fatal("expired request should stop without opening the launcher")
	}
}

func TestLauncherTrayWake(t *testing.T) {
	hidden := desktopState{launcherRunning: true}
	login := desktopState{launcher: &maa.DesktopWindow{WindowName: "login"}, launcherRunning: true}
	ready := desktopState{launcher: &maa.DesktopWindow{WindowName: "ready"}, launcherRunning: true}
	game := desktopState{game: &maa.DesktopWindow{WindowName: "NIKKE"}}
	manual := []string{`{"LaunchGamePCLauncherPath":"Manual","LaunchGamePCLauncherExe":{"LauncherExe":"manual"}}`}
	gap := slices.Repeat([]desktopState{hidden}, 3)
	tray := slices.Repeat([]desktopState{hidden}, 8)

	// 以正式轮询间隔覆盖登录换窗和托盘驻留，两者都可能暂时只看见启动器进程。
	for _, tc := range []struct {
		name    string
		args    []string
		steps   []desktopState
		actions []string
	}{
		{"automatic", nil, slices.Concat(tray, []desktopState{ready, ready, game}), []string{"open auto", "ready", "release"}},
		{"manual", manual, slices.Concat(tray, []desktopState{ready, game}), []string{"open manual", "ready", "release"}},
		{"separate gaps", nil, slices.Concat(gap, []desktopState{login}, gap, []desktopState{ready, game}), []string{"login", "ready", "release"}},
		{"cold start", manual, slices.Concat([]desktopState{{}}, tray, []desktopState{ready, game}), []string{"open manual", "ready", "release"}},
		{"after click", nil, slices.Concat([]desktopState{ready}, tray, []desktopState{game}), []string{"ready", "release"}},
		{"game starts during gap", nil, slices.Concat(gap, []desktopState{{gameRunning: true}}, tray, []desktopState{game}), []string{"release"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pc := &replayDesktop{steps: tc.steps}
				start := time.Now()
				if err := launch(pc, tc.args, time.Minute, 500*time.Millisecond); err != nil {
					t.Fatal(err)
				}
				if len(pc.steps) != 0 || !reflect.DeepEqual(pc.actions, tc.actions) {
					t.Fatalf("remaining steps %d, actions %v, want %v", len(pc.steps), pc.actions, tc.actions)
				}
				if !pc.openedAt.IsZero() {
					want := time.Duration(0)
					if tc.steps[0].launcherRunning {
						want = 2 * time.Second
					}
					if delay := pc.openedAt.Sub(start); delay != want {
						t.Fatalf("open delay %v, want %v", delay, want)
					}
				}
			})
		})
	}
}

func TestTrayWakeDoesNotRepeatOnTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := &replayDesktop{steps: slices.Repeat([]desktopState{{launcherRunning: true}}, 610)}
		err := launch(pc, nil, 5*time.Minute, 500*time.Millisecond)
		if err == nil || len(pc.steps) == 0 || !reflect.DeepEqual(pc.actions, []string{"open auto"}) {
			t.Fatalf("expected timeout after one wake, got actions %v, err %v", pc.actions, err)
		}
	})
}
