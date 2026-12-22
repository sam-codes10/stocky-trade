package controllers

import (
	"net/http"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

// ApproveOrRejectRewardRequests godoc
// @Summary      Approve or reject pending user reward requests
// @Description  Updates PENDING records in user_rewards to APPROVED or REJECTED. Approved requests are enqueued to the reward worker pool.
// @Tags         Admin Rewards
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string                        true  "Admin JWT token"
// @Param        request        body      models.RewardDecisionRequest  true  "List of approve/reject decisions"
// @Success      200            {object}  apihelpers.ApiRes{data=models.RewardDecisionResult}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      403            {object}  map[string]string
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /admin/reward [post]
func (c *Controller) ApproveOrRejectRewardRequests(ctx *gin.Context) {
	var params models.RewardDecisionRequest
	if err := ctx.ShouldBindBodyWithJSON(&params); err != nil {
		logrus.WithError(err).Warn("ApproveOrRejectRewardRequests: invalid request payload")
		ctx.JSON(http.StatusBadRequest, apihelpers.ApiRes{
			Status:  false,
			Message: err.Error(),
			Data:    nil,
		})
		return
	}

	logrus.WithField("decision_count", len(params.Decisions)).Info("ApproveOrRejectRewardRequests: request received")

	code, resp := c.services.ApproveOrRejectRewardRequests(ctx.Request.Context(), &params)
	logrus.WithField("status", code).Info("ApproveOrRejectRewardRequests: response sent")
	ctx.JSON(code, resp)
}
