package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"load-balancer/internal/config"
)

var (
	ErrInvalidLogin = errors.New("invalid id or password")
	ErrInvalidToken = errors.New("invalid token")
)

// signKey 는 두 노드가 공유하는 config.ClusterKey 로 만든다.
// 같은 키로 서명하므로 VIP 가 상대 노드로 넘어가거나 프로세스를 다시 띄워도 로그인이 유지되고,
// 노드 간 API 호출 토큰도 상대 노드에서 검증된다.
var signKey = func() []byte {
	k := sha256.Sum256([]byte("lb-session\x00" + config.ClusterKey))
	return k[:]
}()

// jwtHeader 는 {"alg":"HS256","typ":"JWT"} 를 base64url 로 인코딩한 값이다.
const jwtHeader = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9"

type claims struct {
	Sub string `json:"sub"`
	Exp int64  `json:"exp"`
}

// AuthService 는 config 에 고정된 관리자 계정으로 로그인하고 HS256 JWT 를 발급/검증한다.
// 외부 JWT 모듈 없이 표준 라이브러리(hmac, sha256)로 서명한다.
type AuthService struct{}

func NewAuthService() *AuthService {
	return &AuthService{}
}

func (a *AuthService) Login(id, password string) (string, error) {
	sum := sha256.Sum256([]byte(password))
	idOk := subtle.ConstantTimeCompare([]byte(id), []byte(config.AdminId)) == 1
	pwOk := subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(config.AdminPasswordSHA256)) == 1
	if !idOk || !pwOk {
		return "", ErrInvalidLogin
	}

	return issue(id, config.SessionTTL)
}

// PeerToken 은 상대 노드 관리 API 를 호출할 때 Authorization: Bearer 로 보내는 짧은 토큰이다.
func (a *AuthService) PeerToken(nodeId string) (string, error) {
	return issue("peer:"+nodeId, config.PeerTokenTTL)
}

func issue(sub string, ttl time.Duration) (string, error) {
	payload, err := json.Marshal(claims{Sub: sub, Exp: time.Now().Add(ttl).Unix()})
	if err != nil {
		return "", err
	}
	unsigned := jwtHeader + "." + base64.RawURLEncoding.EncodeToString(payload)
	return unsigned + "." + sign(unsigned), nil
}

func (a *AuthService) Verify(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != jwtHeader {
		return "", ErrInvalidToken
	}
	if !hmac.Equal([]byte(parts[2]), []byte(sign(parts[0]+"."+parts[1]))) {
		return "", ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalidToken
	}
	var c claims
	if err := json.Unmarshal(payload, &c); err != nil || c.Sub == "" {
		return "", ErrInvalidToken
	}
	if time.Now().Unix() >= c.Exp {
		return "", ErrInvalidToken
	}
	return c.Sub, nil
}

func sign(unsigned string) string {
	m := hmac.New(sha256.New, signKey)
	m.Write([]byte(unsigned))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
