package service

import (
	"bytes"
	"fmt"
	"os"
	"strings"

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
	loaded []byte // 기동 시점의 env.ini 내용. 지금 파일과 다르면 재시작이 필요하다
}

func NewEnvService() *EnvService {
	b, err := os.ReadFile(config.EnvFile)
	if err != nil {
		logger.Warnf("[Env] failed to read %s: %v", config.EnvFile, err)
	}
	return &EnvService{loaded: b}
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

	out := &service.EnvFile{Sections: []service.EnvSection{}, RestartRequired: !bytes.Equal(b, e.loaded)}
	for _, sec := range f.Sections() {
		if sec.Name() == ini.DefaultSection && len(sec.Keys()) == 0 {
			continue
		}
		s := service.EnvSection{Name: sec.Name(), Keys: []service.EnvKey{}}
		for _, k := range sec.Keys() {
			s.Keys = append(s.Keys, service.EnvKey{Key: k.Name(), Value: k.Value(), Comment: trimComment(k.Comment)})
		}
		out.Sections = append(out.Sections, s)
	}
	return out, nil
}

// Update 는 파일에 이미 있는 키의 값만 바꾼다. 키 추가/삭제는 하지 않는다.
// 재시작 후 기동에 실패하지 않도록 검사를 통과해야 저장한다.
func (e *EnvService) Update(sections []service.EnvSection) error {
	f, err := config.LoadEnvFile()
	if err != nil {
		return err
	}
	for _, s := range sections {
		sec, err := f.GetSection(s.Name)
		if err != nil {
			return fmt.Errorf("알 수 없는 섹션입니다: [%s]", s.Name)
		}
		for _, k := range s.Keys {
			key, err := sec.GetKey(k.Key)
			if err != nil {
				return fmt.Errorf("알 수 없는 키입니다: [%s] %s", s.Name, k.Key)
			}
			if strings.ContainsAny(k.Value, "\r\n") {
				return fmt.Errorf("[%s] %s: 줄바꿈은 넣을 수 없습니다", s.Name, k.Key)
			}
			key.SetValue(strings.TrimSpace(k.Value))
		}
	}
	if err := config.ValidateEnv(f); err != nil {
		return err
	}
	return config.SaveEnvFile(f)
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
