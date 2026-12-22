package controllers

import (
	"net/http"
	"stocky-trade/internal/apis/apihelpers"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

func authorizeUserAccess(ctx *gin.Context) (string, bool) {
	userID := ctx.Param("userId")
	if err := uuid.Validate(userID); err != nil {
		logrus.WithError(err).WithField("user_id", userID).Warn("authorizeUserAccess: invalid userId param")
		ctx.JSON(http.StatusBadRequest, apihelpers.ApiRes{
			Status:  false,
			Message: "invalid userId parameter",
			Data:    nil,
		})
		return "", false
	}

	authUserID := ctx.GetString("user_id")
	authRole := ctx.GetString("user_role")

	if authRole != "admin" && authUserID != userID {
		logrus.WithFields(logrus.Fields{
			"auth_user_id": authUserID,
			"auth_role":    authRole,
			"target_id":    userID,
		}).Warn("authorizeUserAccess: forbidden access attempt")
		ctx.JSON(http.StatusForbidden, apihelpers.ApiRes{
			Status:  false,
			Message: "forbidden: cannot access another user's data",
			Data:    nil,
		})
		return "", false
	}

	return userID, true
}

// GetTodayStocks godoc
// @Summary      Get today's stock rewards for a user
// @Description  Returns all completed stock rewards granted to the user today. Clients can only access their own data; admins can access any user.
// @Tags         User Rewards
// @Produce      json
// @Param        Authorization  header    string  true  "JWT auth token"
// @Param        userId         path      string  true  "User UUID"
// @Success      200            {object}  apihelpers.ApiRes{data=[]models.TodayStockReward}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      403            {object}  apihelpers.ApiRes
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /user/today-stocks/{userId} [get]
func (c *Controller) GetTodayStocks(ctx *gin.Context) {
	userID, ok := authorizeUserAccess(ctx)
	if !ok {
		return
	}

	logrus.WithField("user_id", userID).Info("GetTodayStocks: request received")
	code, resp := c.services.GetTodayStocks(ctx.Request.Context(), userID)
	logrus.WithFields(logrus.Fields{
		"user_id": userID,
		"status":  code,
	}).Info("GetTodayStocks: response sent")
	ctx.JSON(code, resp)
}

// GetHistoricalINR godoc
// @Summary      Get historical INR value of a user's stock rewards
// @Description  Returns the daily INR value of completed stock rewards for all past days up to yesterday. Clients can only access their own data; admins can access any user.
// @Tags         User Rewards
// @Produce      json
// @Param        Authorization  header    string  true  "JWT auth token"
// @Param        userId         path      string  true  "User UUID"
// @Success      200            {object}  apihelpers.ApiRes{data=[]models.HistoricalINRValue}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      403            {object}  apihelpers.ApiRes
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /user/historical-inr/{userId} [get]
func (c *Controller) GetHistoricalINR(ctx *gin.Context) {
	userID, ok := authorizeUserAccess(ctx)
	if !ok {
		return
	}

	logrus.WithField("user_id", userID).Info("GetHistoricalINR: request received")
	code, resp := c.services.GetHistoricalINR(ctx.Request.Context(), userID)
	logrus.WithFields(logrus.Fields{
		"user_id": userID,
		"status":  code,
	}).Info("GetHistoricalINR: response sent")
	ctx.JSON(code, resp)
}

// GetUserStats godoc
// @Summary      Get user reward stats and portfolio INR value
// @Description  Returns total shares rewarded today grouped by stock symbol and the current INR value of the user's portfolio (holdings + net positions). Clients can only access their own data; admins can access any user.
// @Tags         User Rewards
// @Produce      json
// @Param        Authorization  header    string  true  "JWT auth token"
// @Param        userId         path      string  true  "User UUID"
// @Success      200            {object}  apihelpers.ApiRes{data=models.UserStatsRes}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      403            {object}  apihelpers.ApiRes
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /user/stats/{userId} [get]
func (c *Controller) GetUserStats(ctx *gin.Context) {
	userID, ok := authorizeUserAccess(ctx)
	if !ok {
		return
	}

	logrus.WithField("user_id", userID).Info("GetUserStats: request received")
	code, resp := c.services.GetUserStats(ctx.Request.Context(), userID)
	logrus.WithFields(logrus.Fields{
		"user_id": userID,
		"status":  code,
	}).Info("GetUserStats: response sent")
	ctx.JSON(code, resp)
}
