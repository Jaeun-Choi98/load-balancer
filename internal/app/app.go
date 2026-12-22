package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"load-balancer/internal/container"
	"load-balancer/internal/event"

	"github.com/Jaeun-Choi98/modules/eventbus"
	"github.com/Jaeun-Choi98/modules/logger"
)

var (
	ErrSignal = errors.New("terminated by signal")
	ErrPanic  = errors.New("terminated by panic")
	// ErrRestart 는 GUI 재시작 요청이다. main 은 env.ini 를 다시 읽고 바로 다시 띄운다.
	ErrRestart = errors.New("restart requested")
)

type Application struct {
	wg            sync.WaitGroup
	mainCtxCancel context.CancelCauseFunc

	stopOnce  sync.Once
	signalErr atomic.Pointer[error]
	done      chan struct{}
}

func NewApplication(cancel context.CancelCauseFunc) *Application {
	return &Application{
		mainCtxCancel: cancel,
		done:          make(chan struct{}),
	}
}

func (a *Application) safeGo(name string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf("[App][%s] panic: %v\n%s", name, r, debug.Stack())
				a.stop(fmt.Errorf("%w: [%s] %v", ErrPanic, name, r))
			}
		}()
		fn()
	}()
}

func (a *Application) Start() {
	a.handleSignal()

	// stop 은 REST 서버 종료(진행 중인 요청 완료 대기)를 포함하므로 요청 처리 흐름 밖에서 실행한다
	eventbus.Subscribe(event.GetEventBus(), event.TopicRestart, func(event.RestartRequest) (any, error) {
		go a.stop(ErrRestart)
		return nil, nil
	})

	// 헬스체크는 역할과 무관하게 항상 돈다
	container.GetLBService().Start()

	// 상대가 Active 이고 설정이 다르면 상대 설정을 받아온 뒤 HA 를 시작한다 (예전 설정으로 Active 가 되지 않게)
	container.GetClusterService().InitialSync()

	// HA 가 역할을 정하면 데이터 플레인(L4/L7 리스너)이 켜지고 꺼진다
	a.safeGo("ha", func() { container.GetHAService().Start() })

	// 상대 노드와 LB 설정이 같은지 주기적으로 확인한다
	a.safeGo("cluster", func() { container.GetClusterService().Start() })

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		if err := container.GetRESTServer().Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Infof("[App] Failed to start REST server:\n\t%v", err)
		}
	}()
}

func (a *Application) handleSignal() {
	signalChan := make(chan os.Signal, 1)
	signal.Notify(signalChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		defer signal.Stop(signalChan)

		select {
		case sig := <-signalChan:
			switch sig {
			case syscall.SIGINT:
				logger.Infof("[App] user use ctrl+c(signal: %v)", sig)
			case syscall.SIGTERM:
				logger.Infof("[App] received exit(signal: %v)", sig)
			}
			a.stop(fmt.Errorf("%w: %v", ErrSignal, sig))
		case <-a.done:
		}
	}()
}

// stop 은 시그널/panic 어느 쪽에서 불려도 정리를 한 번만 수행하고, 끝나면 원인을 main 에 넘긴다.
// panic 정리 도중 시그널이 들어오면 그 호출은 정리가 끝날 때까지 기다리고, 원인은 시그널로 바뀐다.
func (a *Application) stop(cause error) {
	if errors.Is(cause, ErrSignal) {
		a.signalErr.CompareAndSwap(nil, &cause)
	}

	a.stopOnce.Do(func() {
		logger.Infof("[App] Shutting down... (cause: %v)", cause)
		a.shutdown()

		if sigErr := a.signalErr.Load(); sigErr != nil {
			cause = *sigErr
		}
		close(a.done)
		a.mainCtxCancel(cause)
	})
}

// Shutdown order: SSE → REST → Cluster → HA(데이터 플레인 중지, VIP 해제, 상대에 종료 통지) → LB(헬스체크) → EventBus.
// HA 를 먼저 내려야 상대 노드가 바로 Active 를 이어받는다.
func (a *Application) shutdown() {
	// SSE 연결은 끊기 전까지 REST Shutdown 이 기다리므로 먼저 닫는다
	container.GetSseManager().Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := container.GetRESTServer().Shutdown(ctx); err != nil {
		logger.Infof("[App] Error during REST shutdown: %v", err)
	}

	container.GetClusterService().Shutdown()
	container.GetHAService().Shutdown()

	if err := container.GetLBService().Close(); err != nil {
		logger.Infof("[App] Failed to close LBService:\n\t%v", err)
	}
	event.GetEventBus().Close()

	a.wg.Wait()
	logger.Infoln("[App] Application terminated")
}
