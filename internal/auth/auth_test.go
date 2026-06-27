package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHashPassword(t *testing.T) {
	password := "mysecretpassword"
	hashedPassword, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword returned an error: %v", err)
	}

	if hashedPassword == password {
		t.Errorf("Hashed password should not be the same as the original password")
	}

	if !CheckPasswordHash(password, hashedPassword) {
		t.Errorf("Hashed password does not match the original password")
	}
}

func TestCheckPasswordHash(t *testing.T) {
	password := "mysecretpassword"
	hashedPassword, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword returned an error: %v", err)
	}

	if !CheckPasswordHash(password, hashedPassword) {
		t.Errorf("CheckPasswordHash returned false for a valid password and hash")
	}

	if CheckPasswordHash("wrongpassword", hashedPassword) {
		t.Errorf("CheckPasswordHash returned true for an invalid password and hash")
	}
}

func TestMakeAndValidateJWT(t *testing.T) {
	tokenSecret := "mysecretkey"
	userID := "123e4567-e89b-12d3-a456-426614174000"
	expireIn := 1 * time.Hour

	token, err := MakeJWT(uuid.MustParse(userID), tokenSecret, expireIn)
	if err != nil {
		t.Fatalf("MakeJWT returned an error: %v", err)
	}

	validatedUserID, err := ValidateJWT(token, tokenSecret)
	if err != nil {
		t.Fatalf("ValidateJWT returned an error: %v", err)
	}

	if validatedUserID.String() != userID {
		t.Errorf("Validated user ID does not match the original user ID. Got %s, want %s", validatedUserID.String(), userID)
	}
}
