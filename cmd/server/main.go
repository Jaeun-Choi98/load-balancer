package main

import (
	"context"
	"errors"
	"load-balancer/internal/app"
	"load-balancer/internal/config"
	"load-balancer/internal/container"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Jaeun-Choi98/modules/logger"
)

const restartDelay = 3 * time.Second

func main() {

	cfg, err := config.NewConfiguration()
	if err != nil {
		log.Printf("[Main] failed to create new configuration, err: %v", err)
		os.Exit(1)
	}

	level, levelErr := logger.ParseLevel(cfg.LogLevel)

	if _, err := logger.Init(logger.Options{
		Dir:        logger.DefaultDir,
		Level:      level,
		Dump:       cfg.LogDump,
		MaxAgeDays: logger.DefaultMaxAgeDays,
		Console:    os.Stderr,
	}); err != nil {
		log.Printf("[Main] failed to init logger, err: %v", err)
		os.Exit(1)
	}

	if levelErr != nil {
		logger.Warnf("[Main] %v, fallback to %s", levelErr, level)
	}
	logger.Infof("[Main] log level: %s, dump: %v", level, cfg.LogDump)

	var code int
	switch cfg.DeployMode {
	case config.TEST:
		code = Test(cfg)
	case config.PRODUCT:
		code = Product(cfg)
	default:
		log.Printf("[Main] undefined deploy stage, deploy mode: %v", cfg.DeployMode)
		code = 1
	}

	if err := logger.Close(); err != nil {
		log.Printf("[Main] failed to close logger: %v", err)
	}

	os.Exit(code)
}

func run(cfg *config.Configuration) (cause error, err error) {
	if err := container.NewContainer(cfg); err != nil {
		return nil, err
	}
	defer container.DelContainer()

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	a := app.NewApplication(cancel)
	a.Start()
	<-ctx.Done()

	return context.Cause(ctx), nil
}

func Product(cfg *config.Configuration) int {
	for {
		cause, err := run(cfg)
		if err != nil {
			log.Printf("[Main] failed to create container, err: %v", err)
			return 1
		}

		if errors.Is(cause, app.ErrRestart) {
			if cfg, err = reloadConfig(); err != nil {
				return 1
			}
			continue
		}

		if errors.Is(cause, app.ErrSignal) {
			log.Printf("[Main] main process terminated by user (%v)", cause)
			return 0
		}

		log.Printf("[Main] main process terminated abnormally (%v). restarting in %v.", cause, restartDelay)
		if !waitRestart(restartDelay) {
			log.Printf("[Main] received signal while waiting to restart. exit.")
			return 0
		}
	}
}

func Test(cfg *config.Configuration) int {
	cause, err := run(cfg)
	for err == nil && errors.Is(cause, app.ErrRestart) {
		if cfg, err = reloadConfig(); err != nil {
			return 1
		}
		cause, err = run(cfg)
	}
	if err != nil {
		log.Printf("[Main] failed to create container, err: %v", err)
		return 1
	}

	if errors.Is(cause, app.ErrSignal) {
		log.Printf("[Main] main process terminated by user (%v)", cause)
		return 0
	}
	log.Printf("[Main] main process terminated abnormally (%v)", cause)
	return 1
}

// reloadConfig 는 GUI 재시작 요청 시 env.ini 를 다시 읽는다.
// 로그 레벨/덤프는 새 값으로 바꾸고, 배포 모드(DEPLOY_STAGE) 변경은 프로세스를 다시 띄워야 적용된다.
func reloadConfig() (*config.Configuration, error) {
	cfg, err := config.NewConfiguration()
	if err != nil {
		log.Printf("[Main] failed to reload configuration, err: %v", err)
		return nil, err
	}
	if level, err := logger.ParseLevel(cfg.LogLevel); err == nil {
		logger.SetLevel(level)
	}
	logger.SetDump(cfg.LogDump)
	logger.Infof("[Main] restart requested, configuration reloaded")
	return cfg, nil
}

func waitRestart(d time.Duration) bool {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
