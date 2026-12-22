package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/go-ini/ini"
)

// EnvFile 은 실행 위치(cmd/server) 기준 env.ini 경로다.
const EnvFile = "env.ini"

var ifaceRegexp = regexp.MustCompile(`^[A-Za-z0-9_.:@-]+$`)

func LoadEnvFile() (*ini.File, error) {
	return ini.Load(EnvFile)
}

// SaveEnvFile 은 임시 파일에 쓴 뒤 rename 해서 저장 도중 파일이 깨지지 않게 한다.
func SaveEnvFile(f *ini.File) error {
	ini.PrettyFormat = false // 정렬용 공백 없이 기존 KEY=VALUE 형식을 유지한다
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(EnvFile), ".env-*.ini")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), EnvFile)
}

// ValidateEnv 는 재시작 후 기동에 실패하지 않도록 값의 형식을 검사한다.
// initConfig 는 형식이 틀린 값을 조용히 기본값으로 바꾸므로 원문 문자열을 직접 본다.
func ValidateEnv(f *ini.File) error {
	str := func(sec, key string) string { return f.Section(sec).Key(key).String() }
	intIn := func(sec, key string, min, max int) error {
		v := str(sec, key)
		if v == "" {
			return nil // 기본값 사용
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < min || n > max {
			return fmt.Errorf("[%s] %s: %d~%d 사이의 숫자여야 합니다", sec, key, min, max)
		}
		return nil
	}
	boolean := func(sec, key string) error {
		v := str(sec, key)
		if v == "" {
			return nil
		}
		if _, err := strconv.ParseBool(v); err != nil {
			return fmt.Errorf("[%s] %s: 0/1 또는 true/false 여야 합니다", sec, key)
		}
		return nil
	}

	checks := []error{
		intIn("REST", "PORT", 1, 65535),
		intIn("REST", "TLS", 0, 1),
		intIn("DEPLOY_STAGE", "MODE", TEST, PRODUCT),
		boolean("LOG", "DUMP"),
		intIn("LB", "DIAL_TIMEOUT_MS", 1, 3600_000),
		intIn("LB", "DRAIN_TIMEOUT_MS", 0, 3600_000),
		boolean("HA", "ENABLE"),
		intIn("HA", "PRIORITY", 1, 255),
		intIn("HA", "INTERVAL_MS", 1, 3600_000),
		intIn("HA", "TIMEOUT_MS", 1, 3600_000),
		boolean("HA", "PREEMPT"),
	}
	if err := errors.Join(checks...); err != nil {
		return err
	}
	if str("REST", "PORT") == "" {
		return errors.New("[REST] PORT: 값이 필요합니다")
	}
	if _, err := logger.ParseLevel(f.Section("LOG").Key("LEVEL").MustString("INFO")); err != nil {
		return fmt.Errorf("[LOG] LEVEL: %v", err)
	}

	// HA 설정은 NewHAService 의 검사와 같은 조건이다. 틀리면 재시작 시 컨테이너 생성에 실패한다.
	cfg := initConfig(f)
	if !cfg.HAEnable {
		return nil
	}
	if cfg.HAPeer == "" {
		return errors.New("[HA] PEER: HA 사용 시 값이 필요합니다")
	}
	if _, err := net.ResolveUDPAddr("udp", cfg.HAPeer); err != nil {
		return fmt.Errorf("[HA] PEER: 주소 형식이 올바르지 않습니다 (%v)", err)
	}
	if len(cfg.NodeId) == 0 || len(cfg.NodeId) > 64 {
		return errors.New("[HA] NODE_ID: 1~64자여야 합니다")
	}
	if cfg.HATimeout <= cfg.HAInterval {
		return errors.New("[HA] TIMEOUT_MS: INTERVAL_MS 보다 커야 합니다")
	}
	if cfg.PeerAPI != "" {
		if u, err := url.Parse(cfg.PeerAPI); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
			return errors.New("[HA] PEER_API: http://IP:포트 형식이어야 합니다 (예: http://10.0.0.2:8080)")
		}
	}
	if cfg.VIP != "" {
		if _, _, err := net.ParseCIDR(cfg.VIP); err != nil {
			return errors.New("[HA] VIP: CIDR 형식이어야 합니다 (예: 10.0.0.100/24)")
		}
		if !ifaceRegexp.MatchString(cfg.VIPIface) {
			return errors.New("[HA] INTERFACE: 인터페이스 이름이 올바르지 않습니다")
		}
	}
	return nil
}
