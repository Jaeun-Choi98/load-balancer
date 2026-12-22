package config

import "time"

// 관리 GUI 로그인 계정.
// 비밀번호는 평문 대신 sha256 해시(hex)를 넣는다: echo -n '<비밀번호>' | sha256sum
// (echo 에 -n 을 빼면 줄바꿈까지 해시되어 로그인이 되지 않는다)
const (
	AdminId             = "admin"
	AdminPasswordSHA256 = "8c6976e5b5410415bde908bd4dee15dfb167a9c873fc4bb8a81f6f2ab448a918" // 기본값 "admin", 운영 전에 반드시 바꾼다

	// 로그인 세션(JWT 쿠키) 유효 시간
	SessionTTL = 12 * time.Hour

	// ClusterKey 는 두 노드가 공유하는 비밀값이다. 로그인 쿠키와 노드 간 API 호출 토큰을 이 값으로 서명한다.
	// 두 노드를 같은 값으로 빌드해야 VIP 가 넘어가도 로그인이 유지되고 설정 동기화가 동작한다.
	// 이 값을 알면 로그인 없이 관리 API 를 호출할 수 있으므로 운영 전에 반드시 바꾼다.
	ClusterKey = "change-me-lb-cluster-key"

	// 노드 간 API 호출 토큰 유효 시간
	PeerTokenTTL = 30 * time.Second
)
