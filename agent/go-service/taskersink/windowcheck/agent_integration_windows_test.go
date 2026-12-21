package windowcheck

import (
	"context"
	"encoding/json"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/1204244136/MDA/agent/go-service/pkg/i18n"
	"github.com/1204244136/MDA/agent/go-service/taskersink/aspectratio"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

type windowProbeController struct {
	maa.BlankController
	record  func(string)
	blocked atomic.Bool
}

func (c *windowProbeController) GetInfo() (string, bool) {
	if c.blocked.Load() {
		return `{"hwnd":0}`, true
	}
	return `{"hwnd":42}`, true
}

func (c *windowProbeController) Screencap() (image.Image, bool) {
	c.record("frame ")
	return c.BlankController.Screencap()
}

func (c *windowProbeController) Click(_, _ int32) bool {
	c.record("click ")
	return true
}

// TestWindowCheckAgentIPC 使用真实 Agent 子进程和虚拟控制器，不查询或操作系统窗口。
func TestWindowCheckAgentIPC(t *testing.T) {
	lib := os.Getenv("MDA_MAA_LIB")
	if lib == "" {
		t.Skip("设置 MDA_MAA_LIB 后运行窗口检查 IPC 测试")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	work := t.TempDir()
	must(maa.Init(maa.WithLibDir(lib), maa.WithStdoutLevel(maa.LoggingLevelOff),
		maa.WithJSONEncoder(json.Marshal), maa.WithJSONDecoder(json.Unmarshal)))
	defer maa.Release()

	// 双方以追加模式记录真实调用顺序，检查完成前的任何截图也会留在记录里。
	path := os.Getenv("MDA_WINDOWCHECK_TRACE")
	if path == "" {
		path = filepath.Join(work, "events")
	}
	events, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	must(err)
	defer events.Close()
	record := func(event string) {
		if _, err := events.WriteString(event); err != nil {
			t.Error(err)
		}
	}
	if id := os.Getenv("MDA_WINDOWCHECK_AGENT"); id != "" {
		i18n.Init()
		register(func(controller *maa.Controller) error {
			info, err := controller.GetInfo()
			if err != nil {
				return err
			}
			var probe struct{ HWND uintptr }
			if err := json.Unmarshal([]byte(info), &probe); err != nil {
				return err
			}
			if probe.HWND != 42 {
				record("blocked ")
				return blockedBy("Code.exe")
			}
			record("ready ")
			return nil
		})
		aspectratio.Register()
		must(maa.AgentServerStartUp(id))
		defer maa.AgentServerShutDown()
		maa.AgentServerJoin()
		return
	}

	probe := &windowProbeController{record: record}
	ctrl, err := maa.NewCustomController(probe)
	must(err)
	defer ctrl.Destroy()
	if !ctrl.PostConnect().Wait().Success() {
		t.Fatal("虚拟控制器连接失败")
	}
	// 预先建立分辨率缓存。任务开始时分辨率检查仍会反向调用控制器，但不需要再补抓环境帧。
	if !ctrl.PostScreencap().Wait().Success() {
		t.Fatal("虚拟控制器初始化分辨率失败")
	}
	res, err := maa.NewResource()
	must(err)
	defer res.Destroy()
	const pipeline = `{
		"QuotaDisplayMain": {"pre_delay":0,"post_delay":0},
		"DirectEntry": {"next":["WindowProbe"],"pre_delay":0,"post_delay":0},
		"WindowProbe": {"recognition":"Custom","custom_recognition":"Observe","action":"Custom","custom_action":"EnterNested","next":["Finish"],"pre_delay":0,"post_delay":0},
		"Nested": {"recognition":"Custom","custom_recognition":"Observe","action":"Click","pre_delay":0,"post_delay":0},
		"Finish": {"pre_delay":0,"post_delay":0}
	}`
	must(os.Mkdir(filepath.Join(work, "pipeline"), 0700))
	must(os.WriteFile(filepath.Join(work, "pipeline", "probe.json"), []byte(pipeline), 0600))
	if !res.PostBundle(work).Wait().Success() {
		t.Fatal("测试资源加载失败")
	}
	must(res.RegisterCustomRecognition("Observe", maa.CustomRecognitionFunc(func(_ *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
		record(arg.CurrentTaskName + " ")
		return &maa.CustomRecognitionResult{Box: maa.Rect{10, 10, 1, 1}}, true
	})))
	must(res.RegisterCustomAction("EnterNested", maa.CustomActionFunc(func(ctx *maa.Context, _ *maa.CustomActionArg) bool {
		detail, err := ctx.RunTask("Nested")
		return err == nil && detail != nil && detail.Status.Success()
	})))
	tasker, err := maa.NewTasker()
	must(err)
	defer tasker.Destroy()
	must(tasker.BindController(ctrl))
	must(tasker.BindResource(res))
	tasker.OnNodeActionInContext(func(_ *maa.Context, event maa.EventStatus, detail maa.NodeActionDetail) {
		if event == maa.EventStatusStarting {
			focus, _ := detail.Focus.(map[string]any)
			content, _ := focus[maa.EventNodeAction.Starting()].(string)
			if strings.Contains(content, "Code.exe") {
				record("warning ")
			}
		}
	})
	client, err := maa.NewAgentClient()
	must(err)
	defer client.Destroy()
	must(client.BindResource(res))
	must(client.RegisterTaskerSink(*tasker))
	must(client.SetTimeout(5 * time.Second))
	id, err := client.Identifier()
	must(err)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowCheckAgentIPC$")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "MDA_WINDOWCHECK_AGENT="+id, "MDA_WINDOWCHECK_TRACE="+path,
		`PI_CONTROLLER={"name":"Win32-Front","type":"Win32","win32":{"screencap":"ScreenDC"}}`)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	must(cmd.Start())
	defer func() {
		if t.Failed() {
			cancel()
		}
		if err := cmd.Wait(); err != nil && !t.Failed() {
			t.Error(err)
		}
	}()
	must(client.Connect())
	defer client.Disconnect()

	// 同一入口重复提交、停止后再启动，子任务与后续节点均不能重复检查。
	want := "frame " // 启动任务前的分辨率初始化
	const success = "ready frame WindowProbe frame Nested click "
	for _, tc := range []struct {
		entry   string
		blocked bool
		events  string
	}{
		{"QuotaDisplayMain", false, ""},
		{"WindowProbe", false, success},
		{"WindowProbe", false, success},
		{"WindowProbe", true, "blocked warning "},
		{"DirectEntry", false, success},
	} {
		probe.blocked.Store(tc.blocked)
		job := tasker.PostTask(tc.entry).Wait()
		want += tc.events
		got, err := os.ReadFile(path)
		must(err)
		if job.Success() == tc.blocked || string(got) != want {
			t.Fatalf("%s 状态 %v，调用顺序 %q，预期 %q", tc.entry, job.Status(), got, want)
		}
		// PostStop 的停止请求在被取消的任务后面出队，此时提交下一任务会被拒绝。
		for tasker.Stopping() {
			select {
			case <-ctx.Done():
				t.Fatal("等待停止请求完成超时")
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
}
