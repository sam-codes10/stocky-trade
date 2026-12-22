package models

import "github.com/golang-jwt/jwt/v4"

type JwtClaims struct {
	UserId string
	Email string
	Role string
	jwt.RegisteredClaims
}

type UserSignup struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required,min=4"`
	Role     string `json:"-"`
}

type UserLogin struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
	Role     string `json:"role" validate:"required,oneof=client admin"`
}

type UserAuthRes struct {
	AuthToken string `json:"auth_token"`
	UserId    string `json:"user_id"`
	Role      string `json:"role"`
}
