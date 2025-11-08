// 文件路径: pkg/jwt/jwt.go
package jwt

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// CustomClaims 是我们自定义的 JWT 声明，增加了 userID 和 username
type CustomClaims struct {
	jwt.RegisteredClaims

	UserID    uint64 `json:"userID,omitempty"`
	UID       uint64 `json:"uid,omitempty"`
	UserType  uint64 `json:"user_type,omitempty"`
	Username  string `json:"username,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	PartnerID uint64 `json:"partner_id,omitempty"`
}

// JWT 结构体，用于管理 JWT 操作
type JWT struct {
	signingKey []byte
}

var (
	ErrTokenExpired     = errors.New("token is expired")
	ErrTokenNotValidYet = errors.New("token not active yet")
	ErrTokenMalformed   = errors.New("that's not a token")
	ErrTokenInvalid     = errors.New("couldn't handle this token")
)

// NewJWT 是 JWT 的构造函数
func NewJWT(signingKey string) *JWT {
	return &JWT{
		signingKey: []byte(signingKey),
	}
}

// GenerateToken 生成一个 JWT
func (j *JWT) GenerateToken(userID uint64, username string, expires time.Duration) (string, error) {
	claims := CustomClaims{
		UserID:   userID,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(expires)), // 过期时间
			IssuedAt:  jwt.NewNumericDate(time.Now()),              // 签发时间
			NotBefore: jwt.NewNumericDate(time.Now()),              // 生效时间
			Issuer:    "bet-server",                                // 签发者
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.signingKey)
}

// ParseToken 解析一个 JWT
func (j *JWT) ParseToken(tokenString string) (*CustomClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &CustomClaims{}, func(token *jwt.Token) (interface{}, error) {
		return j.signingKey, nil
	})

	if err != nil {
		if errors.Is(err, jwt.ErrTokenMalformed) {
			return nil, ErrTokenMalformed
		} else if errors.Is(err, jwt.ErrTokenExpired) || errors.Is(err, jwt.ErrTokenNotValidYet) {
			return nil, ErrTokenExpired
		} else {
			return nil, ErrTokenInvalid
		}
	}

	if claims, ok := token.Claims.(*CustomClaims); ok && token.Valid {
		return claims, nil
	}

	return nil, ErrTokenInvalid
}
