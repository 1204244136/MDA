package launchgamepc

import (
	"errors"
	"reflect"
	"testing"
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
	steps   []desktopState
	actions []string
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
