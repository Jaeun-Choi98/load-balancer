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
)
