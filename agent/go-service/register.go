package main

import (
	"github.com/1204244136/MDA/agent/go-service/collectible"
	"github.com/1204244136/MDA/agent/go-service/common/centerpriority"
	"github.com/1204244136/MDA/agent/go-service/customburst"
	"github.com/1204244136/MDA/agent/go-service/equipmentreroll"
	"github.com/1204244136/MDA/agent/go-service/pkg/resource"
	"github.com/1204244136/MDA/agent/go-service/taskersink/aspectratio"
	"github.com/1204244136/MDA/agent/go-service/taskersink/hdrcheck"
	"github.com/1204244136/MDA/agent/go-service/taskersink/membership"
	"github.com/1204244136/MDA/agent/go-service/taskersink/processcheck"
	"github.com/1204244136/MDA/agent/go-service/taskersink/windowcheck"
	"github.com/rs/zerolog/log"
)

func registerAll() {
	// 先记录顶层任务，再允许其他监听器反向调用框架，避免首个节点回调重入时漏检。
	windowcheck.Register()

	// Resource Sink
	resource.EnsureResourcePathSink()

	// Common Custom
	centerpriority.Register()
	equipmentreroll.Register()
	customburst.Register()
	collectible.Register()

	// Pre-Check Custom
	aspectratio.Register()
	hdrcheck.Register()
	processcheck.Register()
	membership.Register()

	log.Info().
		Msg("All custom components and sinks registered successfully")
}
