package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func HashPassword(password string) (string, error) {
	hash, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return "", fmt.Errorf("Error hashing password: %w", err)
	}

	return hash, nil
}

func CheckPasswordHash(password string, hash string) (bool, error) {
	ok, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return false, fmt.Errorf("Error comparing password to hash: %w", err)
	}

	return ok, nil
}

func MakeJWT(userID uuid.UUID, tokenSecret string) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Issuer: "chirpy-access", IssuedAt: jwt.NewNumericDate(time.Now().UTC()), ExpiresAt: jwt.NewNumericDate(time.Now().UTC().Add(3600 * time.Second)), Subject: userID.String()})
	sign, err := token.SignedString([]byte(tokenSecret))
	if err != nil {
		return "", fmt.Errorf("Failed to sign token: %w", err)
	}
	return sign, nil
}

func ValidateJWT(tokenString, tokenSecret string) (uuid.UUID, error) {
	rc := jwt.RegisteredClaims{}
	/* Parse token from string, validated by secret */
	token, err := jwt.ParseWithClaims(tokenString, &rc, func(token *jwt.Token) (any, error) {
		return []byte(tokenSecret), nil
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("Failed to parse token: %w", err)
	}
	/* Get user ID from token */
	ID, err := token.Claims.GetSubject()
	if err != nil {
		return uuid.Nil, fmt.Errorf("Failed to parse subject from token: %w", err)
	}
	/* Turn token user ID string into UUID */
	tokenID, err := uuid.Parse(ID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("Failed to parse UUID from token string: %w", err)
	}

	return tokenID, nil
}

func GetBearerToken(headers http.Header) (string, error) {
	authHeader := headers.Get("Authorization")
	if authHeader == "" {
		return "", fmt.Errorf("Headers missing Authorization")
	}
	token := strings.TrimPrefix(authHeader, "Bearer ")
	return token, nil
}

func MakeRefreshToken() string {
	rando := make([]byte, 32)
	rand.Read(rando)
	return hex.EncodeToString(rando)
}

func GetAPIKey(headers http.Header) (string, error) {
	authHeader := headers.Get("Authorization")
	if authHeader == "" {
		return "", fmt.Errorf("Headers missing authorization")
	}

	token := strings.TrimPrefix(authHeader, "ApiKey ")
	return token, nil
}
