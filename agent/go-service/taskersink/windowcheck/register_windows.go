// Package windowcheck 在 ScreenDC 任务使用首帧之前检查游戏窗口是否被遮挡。
package windowcheck

import (
	"errors"
	"sync"

	"github.com/1204244136/MDA/agent/go-service/pkg/i18n"
	"github.com/1204244136/MDA/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

type checker struct {
	pending sync.Map // 仅存顶层任务 ID，不跨回调持有框架句柄
	check   func(*maa.Controller) error
}

var _ maa.TaskerEventSink = (*checker)(nil)
var _ maa.ContextEventSink = (*checker)(nil)

// Register 为每个需要游戏画面的顶层任务注册一次窗口检查。
func Register() {
	register(checkController)
}

func register(check func(*maa.Controller) error) {
	s := &checker{check: check}
	maa.AgentServerAddTaskerSink(s)
	maa.AgentServerAddContextSink(s)
}

func (s *checker) OnTaskerTask(_ *maa.Tasker, event maa.EventStatus, detail maa.TaskerTaskDetail) {
	if event != maa.EventStatusStarting {
		s.pending.Delete(detail.TaskID)
		return
	}
	if detail.Entry != "MaaTaskerPostStop" && detail.Entry != "QuotaDisplayMain" {
		s.pending.Store(detail.TaskID, struct{}{})
	}
}

func (s *checker) OnNodePipelineNode(ctx *maa.Context, event maa.EventStatus, detail maa.NodePipelineNodeDetail) {
	if event != maa.EventStatusStarting {
		return
	}
	// Tasker 通知是单向的，PipelineNode.Starting 则在截图前同步等待 Agent 返回。
	// 先消费标记，防止子任务、后续节点或提示引起的重入再次触发检查。
	if _, ok := s.pending.LoadAndDelete(detail.TaskID); !ok {
		return
	}
	tasker := ctx.GetTasker()
	if tasker == nil {
		log.Error().Uint64("task_id", detail.TaskID).Msg("Window check has no tasker")
		return
	}
	if err := s.check(tasker.GetController()); err != nil {
		log.Error().Err(err).Uint64("task_id", detail.TaskID).Str("entry", detail.Name).
			Msg("Stopping task before the first screen recognition")
		message := i18n.T("tasker.window_check.unavailable")
		var blocked blockedBy
		if errors.As(err, &blocked) {
			message = i18n.T("tasker.window_check.blocked", string(blocked))
		}
		maafocus.Print(ctx, message)
		tasker.PostStop()
	}
}

func (*checker) OnNodeRecognitionNode(*maa.Context, maa.EventStatus, maa.NodeRecognitionNodeDetail) {}
func (*checker) OnNodeActionNode(*maa.Context, maa.EventStatus, maa.NodeActionNodeDetail)           {}
func (*checker) OnNodeNextList(*maa.Context, maa.EventStatus, maa.NodeNextListDetail)               {}
func (*checker) OnNodeRecognition(*maa.Context, maa.EventStatus, maa.NodeRecognitionDetail)         {}
func (*checker) OnNodeAction(*maa.Context, maa.EventStatus, maa.NodeActionDetail)                   {}
