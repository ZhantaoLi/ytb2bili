package auth

import "testing"

func TestJWTManagerDoesNotUseSharedDefaultSecret(t *testing.T) {
	first := NewJWTManager(&JWTConfig{})
	second := NewJWTManager(&JWTConfig{})

	token, err := first.GenerateToken("user-1", "user@example.test", "admin")
	if err != nil {
		t.Fatalf("GenerateToken() error = %v", err)
	}

	if _, err := second.ValidateToken(token); err == nil {
		t.Fatal("token signed by one empty-secret manager validated with another empty-secret manager")
	}
}

func TestValidateTokenRejectsRefreshToken(t *testing.T) {
	mgr := NewJWTManager(&JWTConfig{SecretKey: "unit-test-secret"})

	refreshToken, err := mgr.GenerateRefreshToken("user-1")
	if err != nil {
		t.Fatalf("GenerateRefreshToken() error = %v", err)
	}

	if _, err := mgr.ValidateToken(refreshToken); err == nil {
		t.Fatal("ValidateToken() accepted a refresh token as an access token")
	}

	newAccessToken, err := mgr.RefreshToken(refreshToken)
	if err != nil {
		t.Fatalf("RefreshToken() error = %v", err)
	}
	claims, err := mgr.ValidateToken(newAccessToken)
	if err != nil {
		t.Fatalf("ValidateToken(refreshed) error = %v", err)
	}
	if claims.UserID != "user-1" {
		t.Fatalf("claims.UserID = %q, want user-1", claims.UserID)
	}
}

