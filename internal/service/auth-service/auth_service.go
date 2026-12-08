package service

import (
	"crypto/hmac"
	"crypto/rand"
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

// signKey 는 프로세스가 뜰 때 한 번 만든다.
// GUI 의 재시작 버튼(프로세스 안에서 컨테이너만 다시 생성)을 눌러도 로그인이 유지되고,
// 프로세스를 다시 띄우면 기존 토큰은 모두 무효가 된다.
var signKey = func() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return k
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

	payload, err := json.Marshal(claims{Sub: id, Exp: time.Now().Add(config.SessionTTL).Unix()})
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
