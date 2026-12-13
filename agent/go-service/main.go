package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	"github.com/1204244136/MDA/agent/go-service/pkg/i18n"
	"github.com/1204244136/MDA/agent/go-service/pkg/parentwatch"
	"github.com/1204244136/MDA/agent/go-service/pkg/pienv"
	"github.com/1204244136/MDA/agent/go-service/pretask/launchgamepc"
	"github.com/1204244136/MDA/agent/go-service/taskersink/membership"
	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

func main() {
	os.Exit(run())
}

func run() int {
	logFile, err := initLogger()
	if err != nil {
		log.Fatal().
			Err(err).
			Msg("Failed to initialize logger")
	}
	defer logFile.Close()
	// Shizuku 子进程没有桌面用户目录，配置随资源工作目录保留。
	if runtime.GOOS == "android" && os.Getenv("XDG_CONFIG_HOME") == "" {
		if err := os.Setenv("XDG_CONFIG_HOME", filepath.Join(getCwd(), "config")); err != nil {
			log.Fatal().Err(err).Msg("Failed to configure Android data directory")
		}
	}

	log.Info().
		Str("version", Version).
		Msg("MDA Agent Service")

	// 宿主机崩溃或被强杀时 MaaAgentServerJoin 会持续阻塞在 IPC 上，
	// 需要在检测到父进程退出后立刻收尾停表并终止当前进程。
	parentwatch.Start(func() {
		membership.Shutdown()
		_ = logFile.Close()
	})

	pienv.Init()
	i18n.Init()

	if len(os.Args) < 2 || (os.Args[1] == "--pretask" && (len(os.Args) < 3 || os.Args[2] != "LaunchGamePC" || len(os.Args) > 4)) {
		log.Error().Msg("Usage: go-service <identifier> | go-service --pretask LaunchGamePC [options-json]")
		return 1
	}

	// Initialize MAA framework first (required before any other MAA calls)
	// Android 由宿主提供 nativeLibraryDir，桌面继续使用 maafw 子目录。
	libDir := frameworkLibDir()
	log.Info().
		Str("libDir", libDir).
		Msg("Initializing MAA framework")
	if err := maa.Init(
		maa.WithLibDir(libDir),
		maa.WithJSONEncoder(json.Marshal),
		maa.WithJSONDecoder(json.Unmarshal),
	); err != nil {
		log.Fatal().
			Err(err).
			Msg("Failed to initialize MAA framework")
	}
	defer maa.Release()
	log.Info().
		Msg("MAA framework initialized")

	// Initialize toolkit config option
	userPath := getCwd()
	if err := maa.ConfigInitOption(userPath, "{}"); err != nil {
		log.Warn().
			Str("userPath", userPath).
			Err(err).
			Msg("Failed to init toolkit config option")
	} else {
		log.Info().
			Str("userPath", userPath).
			Msg("Toolkit config option initialized")
	}

	// PI 预任务在连接游戏之前独立运行，通过退出码通知客户端，不启动 Agent 或任务检查。
	if os.Args[1] == "--pretask" {
		if err := launchgamepc.Run(os.Args[3:]); err != nil {
			log.Error().Err(err).Msg(i18n.T("pretask.launch_game_pc.failed"))
			return 1
		}
		return 0
	}

	identifier := os.Args[len(os.Args)-1]
	log.Info().Str("identifier", identifier).Msg("Starting agent server")

	// Set version for membership debug-mode detection
	membership.SetVersion(Version)
	membership.SetClientName(pienv.ClientName())

	// Register all custom components and sinks
	registerAll()

	// Start the agent server
	if err := maa.AgentServerStartUp(identifier); err != nil {
		log.Fatal().
			Err(err).
			Msg("Failed to start agent server")
	}
	log.Info().
		Msg("Agent server started")

	// Wait for the server to finish
	maa.AgentServerJoin()

	// Shutdown
	maa.AgentServerShutDown()
	log.Info().
		Msg("Agent server shutdown")
	return 0
}

func frameworkLibDir() string {
	if path := os.Getenv("MAAFW_BINARY_PATH"); path != "" {
		return path
	}
	return filepath.Join(getCwd(), "maafw")
}

func getCwd() string {
	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return cwd
}
