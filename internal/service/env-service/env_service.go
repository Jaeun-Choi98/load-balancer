package service

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/event"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/eventbus"
	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/go-ini/ini"
)

// EnvService 는 GUI 에서 env.ini 를 조회/수정하게 한다.
// env.ini 는 기동 시에만 읽으므로 저장한 값은 Restart 로 앱을 다시 띄워야 적용된다.
type EnvService struct {
	loaded    []byte // 기동 시점의 env.ini 내용. 지금 파일과 다르면 재시작이 필요하다
	startedAt string // 재시작하면 컨테이너와 함께 다시 만들어지므로 앱 시작 시각이 된다
}

func NewEnvService() *EnvService {
	b, err := os.ReadFile(config.EnvFile)
	if err != nil {
		logger.Warnf("[Env] failed to read %s: %v", config.EnvFile, err)
	}
	return &EnvService{loaded: b, startedAt: time.Now().Format(time.RFC3339Nano)}
}

func (e *EnvService) Get() (*service.EnvFile, error) {
	b, err := os.ReadFile(config.EnvFile)
	if err != nil {
		return nil, err
	}
	f, err := ini.Load(b)
	if err != nil {
		return nil, err
	}

	out := &service.EnvFile{Sections: []service.EnvSection{}, RestartRequired: !bytes.Equal(b, e.loaded), StartedAt: e.startedAt}
	for _, sec := range f.Sections() {
		if sec.Name() == ini.DefaultSection && len(sec.Keys()) == 0 {
			continue
		}
		s := service.EnvSection{Name: sec.Name(), Keys: []service.EnvKey{}}
		for _, k := range sec.Keys() {
			s.Keys = append(s.Keys, service.EnvKey{Key: k.Name(), Value: k.Value(), Comment: trimComment(k.Comment), Scope: config.EnvScope(sec.Name(), k.Name())})
		}
		out.Sections = append(out.Sections, s)
	}
	return out, nil
}

// Update 는 파일에 이미 있는 키의 값만 바꾼다. 키 추가/삭제는 하지 않는다.
// 재시작 후 기동에 실패하지 않도록 검사를 통과해야 저장한다.
func (e *EnvService) Update(sections []service.EnvSection) error {
	f, err := apply(sections)
	if err != nil {
		return err
	}
	return config.SaveEnvFile(f)
}

func (e *EnvService) Validate(sections []service.EnvSection) error {
	_, err := apply(sections)
	return err
}

// apply 는 지금 env.ini 에 값을 반영한 결과를 만들고 검사한다. 파일에는 쓰지 않는다.
func apply(sections []service.EnvSection) (*ini.File, error) {
	f, err := config.LoadEnvFile()
	if err != nil {
		return nil, err
	}
	for _, s := range sections {
		sec, err := f.GetSection(s.Name)
		if err != nil {
			return nil, fmt.Errorf("알 수 없는 섹션입니다: [%s]", s.Name)
		}
		for _, k := range s.Keys {
			key, err := sec.GetKey(k.Key)
			if err != nil {
				return nil, fmt.Errorf("알 수 없는 키입니다: [%s] %s", s.Name, k.Key)
			}
			if strings.ContainsAny(k.Value, "\r\n") {
				return nil, fmt.Errorf("[%s] %s: 줄바꿈은 넣을 수 없습니다", s.Name, k.Key)
			}
			v := strings.TrimSpace(k.Value)
			if config.EnvScope(s.Name, k.Key) == config.EnvScopeFixed && v != key.Value() {
				return nil, fmt.Errorf("[%s] %s: 접속에 영향을 주는 키라 화면에서 바꿀 수 없습니다. env.ini 를 직접 수정해 주세요", s.Name, k.Key)
			}
			key.SetValue(v)
		}
	}
	if err := config.ValidateEnv(f); err != nil {
		return nil, err
	}
	return f, nil
}

// Restart 는 app 에 재시작을 요청한다. app 이 정리를 마치면 main 이 env.ini 를 다시 읽어 띄운다.
func (e *EnvService) Restart() {
	eventbus.Publish(event.GetEventBus(), event.TopicRestart, event.RestartRequest{})
}

func trimComment(c string) string {
	lines := strings.Split(c, "\n")
	for i, l := range lines {
		l = strings.TrimSpace(l)
		l = strings.TrimLeft(l, ";#")
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
