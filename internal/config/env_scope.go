package config

// env.ini 키를 GUI 에서 다루는 방식에 따라 나눈다.
const (
	// EnvScopeCommon 은 두 노드 값이 같아야 하는 키다. GUI 는 한 칸으로 보여주고 두 노드에 함께 저장한다.
	EnvScopeCommon = "common"
	// EnvScopeNode 는 노드마다 다른 키다. GUI 는 노드별로 따로 보여주고 저장한다.
	EnvScopeNode = "node"
	// EnvScopeFixed 는 잘못 바꾸면 GUI 로 접속할 수 없게 되는 키다. GUI 에서는 바꿀 수 없고 env.ini 를 직접 고친다.
	EnvScopeFixed = "fixed"
)

var envScopes = map[string]string{
	"REST.IP":      EnvScopeFixed,
	"REST.PORT":    EnvScopeFixed,
	"REST.TLS":     EnvScopeFixed,
	"REST.SSLCERT": EnvScopeFixed,
	"REST.SSLKEY":  EnvScopeFixed,
	"REST.CACERT":  EnvScopeFixed,
	"REST.CORS":    EnvScopeCommon,

	"DEPLOY_STAGE.MODE": EnvScopeCommon,

	"LOG.LEVEL": EnvScopeCommon,
	"LOG.DUMP":  EnvScopeCommon,

	"LB.CONFIG_FILE":      EnvScopeFixed,
	"LB.DIAL_TIMEOUT_MS":  EnvScopeCommon,
	"LB.DRAIN_TIMEOUT_MS": EnvScopeCommon,

	"HA.ENABLE":       EnvScopeFixed,
	"HA.NODE_ID":      EnvScopeFixed,
	"HA.PRIORITY":     EnvScopeNode,
	"HA.BIND":         EnvScopeNode,
	"HA.PEER":         EnvScopeNode,
	"HA.INTERVAL_MS":  EnvScopeCommon,
	"HA.TIMEOUT_MS":   EnvScopeCommon,
	"HA.PREEMPT":      EnvScopeCommon,
	"HA.VIP":          EnvScopeFixed,
	"HA.INTERFACE":    EnvScopeFixed,
	"HA.SCRIPT_DIR":   EnvScopeCommon,
	"HA.SCRIPT_SHELL": EnvScopeCommon,
	"HA.PEER_API":     EnvScopeFixed,
}

// EnvScope 는 env.ini 키의 종류를 돌려준다. 목록에 없는 키는 노드별 키로 본다.
func EnvScope(section, key string) string {
	if s, ok := envScopes[section+"."+key]; ok {
		return s
	}
	return EnvScopeNode
}
