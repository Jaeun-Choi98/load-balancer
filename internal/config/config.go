package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/go-ini/ini"
)

const (
	TEST    = 0
	PRODUCT = 1
)

type Configuration struct {
	// http-rest (관리 API)
	RestIp   string
	RestPort string
	Cors     []string
	TLS      int
	SSLCERT  string
	SSLKEY   string
	CACERT   string

	// log - 기동 시 초기값. 실행 중 변경은 logger.SetLevel/SetDump 가 담당한다.
	LogLevel string
	LogDump  bool

	// deploy env
	DeployMode int

	LBConfig
	HAConfig
}

// LBConfig 는 데이터 플레인(L4/L7 프록시) 공통 설정이다.
// 리스너/백엔드 풀은 LBConfigFile(JSON)에 둔다.
type LBConfig struct {
	LBConfigFile string
	DialTimeout  time.Duration // 백엔드 연결 타임아웃
	DrainTimeout time.Duration // 리스너 중지 시 기존 연결이 끝나길 기다리는 최대 시간
}

// HAConfig 는 LB 노드 이중화(active-standby) 설정이다.
type HAConfig struct {
	HAEnable    bool
	NodeId      string
	Priority    int
	HABind      string // 하트비트 수신 주소 (ip:port)
	HAPeer      string // 상대 노드 하트비트 주소 (ip:port)
	HAInterval  time.Duration
	HATimeout   time.Duration // 이 시간 동안 상대 하트비트가 없으면 장애로 판단
	Preempt     bool          // true면 우선순위가 높은 노드가 복귀 시 Active를 되찾는다
	VIP         string        // CIDR (예: 10.0.0.100/24). 비우면 VIP 제어를 하지 않는다
	VIPIface    string
	ScriptDir   string // VIP 제어 스크립트 임시 디렉터리
	ScriptShell string
	PeerAPI     string // 상대 노드 관리 API 주소 (예: http://10.0.0.2:8080). 비우면 설정 동기화를 하지 않는다
}

func NewConfiguration() (*Configuration, error) {
	cfgFile, err := ini.Load(EnvFile)
	if err != nil {
		logger.Infoln(err)
		return nil, err
	}
	return initConfig(cfgFile), nil
}

func initConfig(cfgFile *ini.File) *Configuration {
	config := &Configuration{}

	config.RestIp = cfgFile.Section("REST").Key("IP").MustString("")
	config.RestPort = cfgFile.Section("REST").Key("PORT").MustString("")
	config.TLS = cfgFile.Section("REST").Key("TLS").MustInt(0)
	config.SSLCERT = cfgFile.Section("REST").Key("SSLCERT").MustString("")
	config.SSLKEY = cfgFile.Section("REST").Key("SSLKEY").MustString("")
	config.CACERT = cfgFile.Section("REST").Key("CACERT").MustString("")
	corsStr := cfgFile.Section("REST").Key("CORS").MustString("*")
	var cors []string
	for _, orgin := range strings.Split(corsStr, ",") {
		cors = append(cors, fmt.Sprintf("http://%s", strings.TrimSpace(orgin)))
		if config.TLS > 0 {
			cors = append(cors, fmt.Sprintf("https://%s", strings.TrimSpace(orgin)))
		}
	}
	config.Cors = cors

	config.DeployMode = cfgFile.Section("DEPLOY_STAGE").Key("MODE").MustInt(TEST)

	config.LogLevel = cfgFile.Section("LOG").Key("LEVEL").MustString("INFO")
	config.LogDump = cfgFile.Section("LOG").Key("DUMP").MustBool(false)

	lb := cfgFile.Section("LB")
	config.LBConfigFile = lb.Key("CONFIG_FILE").MustString("lb.json")
	config.DialTimeout = time.Duration(lb.Key("DIAL_TIMEOUT_MS").MustInt(3000)) * time.Millisecond
	config.DrainTimeout = time.Duration(lb.Key("DRAIN_TIMEOUT_MS").MustInt(5000)) * time.Millisecond

	ha := cfgFile.Section("HA")
	config.HAEnable = ha.Key("ENABLE").MustBool(false)
	config.NodeId = ha.Key("NODE_ID").MustString("lb1")
	config.Priority = ha.Key("PRIORITY").MustInt(100)
	config.HABind = ha.Key("BIND").MustString(":7946")
	config.HAPeer = ha.Key("PEER").MustString("")
	config.HAInterval = time.Duration(ha.Key("INTERVAL_MS").MustInt(1000)) * time.Millisecond
	config.HATimeout = time.Duration(ha.Key("TIMEOUT_MS").MustInt(3000)) * time.Millisecond
	config.Preempt = ha.Key("PREEMPT").MustBool(false)
	config.VIP = ha.Key("VIP").MustString("")
	config.VIPIface = ha.Key("INTERFACE").MustString("")
	config.ScriptDir = ha.Key("SCRIPT_DIR").MustString("script")
	config.ScriptShell = ha.Key("SCRIPT_SHELL").MustString("/bin/sh")
	config.PeerAPI = strings.TrimRight(ha.Key("PEER_API").MustString(""), "/")

	return config
}
