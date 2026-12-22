package services

import (
	"database/sql"

	"errors"
	"net/http"
	"os"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"
	"stocky-trade/internal/worker"

	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"
)

type Service struct {
	DB         *sql.DB
	RewardPool *worker.RewardWorkerPool
}

func NewService(db *sql.DB, rewardPool *worker.RewardWorkerPool) *Service {
	return &Service{
		DB:         db,
		RewardPool: rewardPool,
	}
}

func (s *Service) UserSignup(params *models.UserSignup) (int, apihelpers.ApiRes) {
	var data models.UserAuthRes

	hashKey := os.Getenv("PASSWORD_HASH_KEY")
	if hashKey == "" {
		logrus.Error("UserSignup: missing PASSWORD_HASH_KEY")
		return apihelpers.SendInternalServerError("missing password hash configuration")
	}
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		logrus.Error("UserSignup: missing JWT_SECRET")
		return apihelpers.SendInternalServerError("missing jwt secret configuration")
	}

	peppered := apihelpers.PepperPassword(params.Password, hashKey)

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(peppered), bcrypt.DefaultCost)
	if err != nil {
		logrus.WithError(err).Error("UserSignup: failed to hash password")
		return apihelpers.SendInternalServerError("failed to hash password")
	}

	const query = `
		INSERT INTO users (email, password, role)
		VALUES ($1, $2, $3)
		ON CONFLICT (email) DO NOTHING
		RETURNING id, role
	`

	err = s.DB.QueryRow(query, params.Email, string(hashedPassword), params.Role).Scan(&data.UserId, &data.Role)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			logrus.WithFields(logrus.Fields{
				"email": params.Email,
				"role":  params.Role,
			}).Warn("UserSignup: email already exists")
			return http.StatusConflict, apihelpers.ApiRes{
				Status:  false,
				Message: "email already exists",
				Data:    nil,
			}
		}
		logrus.WithError(err).WithFields(logrus.Fields{
			"email": params.Email,
			"role":  params.Role,
		}).Error("UserSignup: failed to insert user")
		return apihelpers.SendInternalServerError("failed to create user")
	}

	token, err := apihelpers.GenerateAuthToken(data.UserId, params.Email, data.Role, jwtSecret)
	if err != nil {
		logrus.WithError(err).WithField("user_id", data.UserId).Error("UserSignup: failed to generate auth token")
		return apihelpers.SendInternalServerError("failed to generate auth token")
	}
	data.AuthToken = token

	logrus.WithFields(logrus.Fields{
		"user_id": data.UserId,
		"email":   params.Email,
		"role":    data.Role,
	}).Info("UserSignup: user created successfully")

	go s.AdmitUserReward(data.UserId, "welcome")

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Data:    data,
		Message: "success",
	}
}

func (s *Service) UserLogin(params *models.UserLogin) (int, apihelpers.ApiRes) {
	var data models.UserAuthRes

	hashKey := os.Getenv("PASSWORD_HASH_KEY")
	if hashKey == "" {
		logrus.Error("UserLogin: missing PASSWORD_HASH_KEY")
		return apihelpers.SendInternalServerError("missing password hash configuration")
	}
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		logrus.Error("UserLogin: missing JWT_SECRET")
		return apihelpers.SendInternalServerError("missing jwt secret configuration")
	}

	const query = `
		SELECT id, password, role
		FROM users
		WHERE email = $1 AND role = $2
	`

	var hashedPassword string
	err := s.DB.QueryRow(query, params.Email, params.Role).Scan(&data.UserId, &hashedPassword, &data.Role)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			logrus.WithFields(logrus.Fields{
				"email": params.Email,
				"role":  params.Role,
			}).Warn("UserLogin: user not found for email and role")
			return http.StatusUnauthorized, apihelpers.ApiRes{
				Status:  false,
				Message: "invalid email or password",
				Data:    nil,
			}
		}
		logrus.WithError(err).WithFields(logrus.Fields{
			"email": params.Email,
			"role":  params.Role,
		}).Error("UserLogin: failed to fetch user")
		return apihelpers.SendInternalServerError("failed to fetch user")
	}

	peppered := apihelpers.PepperPassword(params.Password, hashKey)
	if err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(peppered)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			logrus.WithFields(logrus.Fields{
				"user_id": data.UserId,
				"email":   params.Email,
				"role":    data.Role,
			}).Warn("UserLogin: invalid password")
			return http.StatusUnauthorized, apihelpers.ApiRes{
				Status:  false,
				Message: "invalid email or password",
				Data:    nil,
			}
		}
		logrus.WithError(err).WithField("user_id", data.UserId).Error("UserLogin: failed to verify password")
		return apihelpers.SendInternalServerError("failed to verify password")
	}

	token, err := apihelpers.GenerateAuthToken(data.UserId, params.Email, data.Role, jwtSecret)
	if err != nil {
		logrus.WithError(err).WithField("user_id", data.UserId).Error("UserLogin: failed to generate auth token")
		return apihelpers.SendInternalServerError("failed to generate auth token")
	}
	data.AuthToken = token

	logrus.WithFields(logrus.Fields{
		"user_id": data.UserId,
		"email":   params.Email,
		"role":    data.Role,
	}).Info("UserLogin: login successful")

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Data:    data,
		Message: "success",
	}
}
