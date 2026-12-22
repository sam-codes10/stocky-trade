package controllers

import (
	"database/sql"
	"net/http"
	"stocky-trade/internal/apis/models"
	"stocky-trade/internal/apis/services"
	"stocky-trade/internal/worker"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
)

type Dependecies struct {
	DB          *sql.DB
	RedisClient *redis.Client
	RewardPool  *worker.RewardWorkerPool
}

type Controller struct {
	dependecies Dependecies
	services    *services.Service
}

func NewController(deps *Dependecies) *Controller {
	return &Controller{
		dependecies: *deps,
		services:    services.NewService(deps.DB, deps.RewardPool),
	}
}

// ClientSignup godoc
// @Summary      Register a new client user
// @Description  Creates a new user account with role "client" and returns a 1-hour JWT auth token.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      models.UserSignup  true  "Client signup payload"
// @Success      200      {object}  apihelpers.ApiRes{data=models.UserAuthRes}
// @Failure      400      {object}  map[string]string
// @Failure      409      {object}  apihelpers.ApiRes
// @Failure      500      {object}  apihelpers.ApiRes
// @Router       /auth/client-signup [post]
func (c *Controller) ClientSignup(ctx *gin.Context) {
	var params models.UserSignup
	if err := ctx.ShouldBindBodyWithJSON(&params); err != nil {
		logrus.WithError(err).Warn("ClientSignup: invalid request payload")
		ctx.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
		})
		return
	}

	params.Role = "client"
	logrus.WithFields(logrus.Fields{
		"email": params.Email,
		"role":  params.Role,
	}).Info("ClientSignup: request received")

	code, resp := c.services.UserSignup(&params)
	logrus.WithFields(logrus.Fields{
		"email":  params.Email,
		"role":   params.Role,
		"status": code,
	}).Info("ClientSignup: response sent")

	ctx.JSON(code, resp)
}

// UserLogin godoc
// @Summary      Log in a client or admin user
// @Description  Verifies email, role, and password against the stored hash and returns a 1-hour JWT auth token.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      models.UserLogin  true  "User login payload"
// @Success      200      {object}  apihelpers.ApiRes{data=models.UserAuthRes}
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  apihelpers.ApiRes
// @Failure      500      {object}  apihelpers.ApiRes
// @Router       /auth/user-login [post]
func (c *Controller) UserLogin(ctx *gin.Context) {
	var params models.UserLogin
	if err := ctx.ShouldBindBodyWithJSON(&params); err != nil {
		logrus.WithError(err).Warn("UserLogin: invalid request payload")
		ctx.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
		})
		return
	}

	logrus.WithFields(logrus.Fields{
		"email": params.Email,
		"role":  params.Role,
	}).Info("UserLogin: request received")

	code, resp := c.services.UserLogin(&params)
	logrus.WithFields(logrus.Fields{
		"email":  params.Email,
		"role":   params.Role,
		"status": code,
	}).Info("UserLogin: response sent")
	ctx.JSON(code, resp)
}

// AdminSignup godoc
// @Summary      Register a new admin user
// @Description  Creates a new user account with role "admin" and returns a 1-hour JWT auth token.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      models.UserSignup  true  "Admin signup payload"
// @Success      200      {object}  apihelpers.ApiRes{data=models.UserAuthRes}
// @Failure      400      {object}  map[string]string
// @Failure      409      {object}  apihelpers.ApiRes
// @Failure      500      {object}  apihelpers.ApiRes
// @Router       /auth/admin-signup [post]
func (c *Controller) AdminSignup(ctx *gin.Context) {
	var params models.UserSignup
	if err := ctx.ShouldBindBodyWithJSON(&params); err != nil {
		logrus.WithError(err).Warn("AdminSignup: invalid request payload")
		ctx.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
		})
		return
	}
	params.Role = "admin"
	logrus.WithFields(logrus.Fields{
		"email": params.Email,
		"role":  params.Role,
	}).Info("AdminSignup: request received")

	code, resp := c.services.UserSignup(&params)
	logrus.WithFields(logrus.Fields{
		"email":  params.Email,
		"role":   params.Role,
		"status": code,
	}).Info("AdminSignup: response sent")
	ctx.JSON(code, resp)
}
