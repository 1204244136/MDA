package launchgamepc

import (
	"errors"
	"fmt"
	"unsafe"

	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/MaaXYZ/maa-framework-go/v4/controller/win32"
	"github.com/rs/zerolog/log"
	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	isIconic        = user32.NewProc("IsIconic")
	showWindowAsync = user32.NewProc("ShowWindowAsync")
)

type windowsDesktop struct {
	resource   *maa.Resource
	controller *maa.Controller
	tasker     *maa.Tasker
	handle     unsafe.Pointer
}

func (pc *windowsDesktop) disconnect() {
	if pc.tasker != nil {
		pc.tasker.Destroy()
		pc.tasker = nil
	}
	if pc.controller != nil {
		pc.controller.Destroy()
		pc.controller = nil
	}
	pc.handle = nil
}

func (pc *windowsDesktop) close() {
	pc.disconnect()
	if pc.resource != nil {
		pc.resource.Destroy()
	}
}

func (pc *windowsDesktop) connect(handle unsafe.Pointer) error {
	if pc.resource == nil {
		res, err := maa.NewResource()
		if err != nil {
			return err
		}
		pc.resource = res
		if job := res.PostBundle("resource").Wait(); !job.Success() {
			return fmt.Errorf("load launcher resource: %s", job.Status())
		}
	}
	ctrl, err := maa.NewWin32Controller(handle, win32.ScreencapScreenDC, win32.InputSeize, win32.InputSeize)
	if err != nil {
		return err
	}
	pc.controller = ctrl
	if job := ctrl.PostConnect().Wait(); !job.Success() {
		return fmt.Errorf("connect NIKKE launcher: %s", job.Status())
	}
	tasker, err := maa.NewTasker()
	if err != nil {
		return err
	}
	pc.tasker = tasker
	if err := tasker.BindController(ctrl); err != nil {
		return err
	}
	if err := tasker.BindResource(pc.resource); err != nil {
		return err
	}
	pc.handle = handle
	log.Info().Uint64("hwnd", uint64(uintptr(handle))).Msg("connected to NIKKE launcher")
	return nil
}

func (pc *windowsDesktop) tryStart(window *maa.DesktopWindow) (bool, error) {
	h := window.Handle
	// 登录完成时启动器会销毁旧窗口，同一进程以相同类名和标题新建窗口。
	if pc.handle != h {
		pc.disconnect()
	}
	if minimized, _, _ := isIconic.Call(uintptr(h)); minimized != 0 {
		const swRestore = 9
		showWindowAsync.Call(uintptr(h), swRestore)
		return false, nil
	}
	var err error
	if pc.controller == nil {
		err = pc.connect(h)
	}
	if err == nil {
		var clicked bool
		clicked, err = checkStartButton(pc.tasker)
		if err == nil {
			return clicked, nil
		}
	}
	// 枚举后、连接或截图期间也可能换窗。仅在原窗口失效时重新查找。
	if !windows.IsWindowVisible(windows.HWND(uintptr(h))) {
		pc.disconnect()
		return false, nil
	}
	return false, err
}

func checkStartButton(tasker *maa.Tasker) (bool, error) {
	job := tasker.PostTask("GameLauncherMain").Wait()
	if !job.Success() {
		return false, fmt.Errorf("launcher pipeline: %s", job.Status())
	}
	detail, err := job.GetDetail()
	if err != nil {
		return false, err
	}
	if len(detail.Nodes) == 0 {
		return false, errors.New("launcher pipeline returned no nodes")
	}
	last, err := detail.Nodes[len(detail.Nodes)-1].GetDetail()
	if err != nil {
		return false, err
	}
	switch last.Name {
	case "CommonEndTask":
		return false, nil
	case "GameLauncherClickStart":
		log.Info().Msg("clicked start in NIKKE launcher, waiting for game window")
		return true, nil
	default:
		return false, fmt.Errorf("unexpected launcher node %q", last.Name)
	}
}
