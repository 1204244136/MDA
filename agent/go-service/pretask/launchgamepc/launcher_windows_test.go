package launchgamepc

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/MaaXYZ/maa-framework-go/v4"
)

// 只在模拟控制器上回放启动器截图，不向真实窗口发送输入。
type launcherReplay struct {
	maa.BlankController
	frame  image.Image
	clicks atomic.Int32
}

func (c *launcherReplay) Screencap() (image.Image, bool) { return c.frame, true }

func (c *launcherReplay) Click(x, y int32) bool {
	c.clicks.Add(1)
	return image.Pt(int(x), int(y)).In(image.Rect(138, 622, 177, 650))
}

func TestLauncherPipelineReplay(t *testing.T) {
	lib, path := os.Getenv("MDA_MAA_LIB"), os.Getenv("MDA_LAUNCHER_BUTTON_PNG")
	if lib == "" || path == "" {
		t.Skip("set MDA_MAA_LIB and MDA_LAUNCHER_BUTTON_PNG for launcher button replay")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	button, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := maa.Init(maa.WithLibDir(lib)); err != nil {
		t.Fatal(err)
	}
	defer maa.Release()
	if err := maa.ConfigInitOption(t.TempDir(), "{}"); err != nil {
		t.Fatal(err)
	}
	res, err := maa.NewResource()
	if err != nil {
		t.Fatal(err)
	}
	defer res.Destroy()
	root, err := filepath.Abs("../../../..")
	if err != nil || !res.PostBundle(filepath.Join(root, "assets/resource")).Wait().Success() {
		t.Fatal("failed to load MDA resources", err)
	}

	frame := image.NewRGBA(image.Rect(0, 0, 1074, 720))
	replay := &launcherReplay{frame: frame}
	ctrl, err := maa.NewCustomController(replay)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Destroy()
	if !ctrl.PostConnect().Wait().Success() {
		t.Fatal("replay controller failed to connect")
	}
	tasker, err := maa.NewTasker()
	if err != nil {
		t.Fatal(err)
	}
	defer tasker.Destroy()
	if err := tasker.BindController(ctrl); err != nil {
		t.Fatal(err)
	}
	if err := tasker.BindResource(res); err != nil {
		t.Fatal(err)
	}
	if clicked, err := checkStartButton(tasker); err != nil || clicked || replay.clicks.Load() != 0 {
		t.Fatalf("blank frame: clicked=%t count=%d err=%v", clicked, replay.clicks.Load(), err)
	}
	// 将实测按钮局部图放回原始短边缩放空间，避免把账号信息纳入测试素材。
	draw.Draw(frame, image.Rect(0, 595, 320, 672), button, button.Bounds().Min, draw.Src)
	if clicked, err := checkStartButton(tasker); err != nil || !clicked || replay.clicks.Load() != 1 {
		t.Fatalf("ready frame: clicked=%t count=%d err=%v", clicked, replay.clicks.Load(), err)
	}
}
