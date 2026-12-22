package controllers

import (
	"net/http"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"
	"stocky-trade/internal/apis/services"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

// GetRewardRequests godoc
// @Summary      List user reward requests for admin review
// @Description  Returns records from user_rewards filtered by status (defaults to PENDING).
// @Tags         Admin Rewards
// @Produce      json
// @Param        Authorization  header    string  true   "Admin JWT token"
// @Param        status         query     string  false  "Filter by status (PENDING, APPROVED, REJECTED, PROCESSING, COMPLETED, FAILED)"
// @Success      200            {object}  apihelpers.ApiRes{data=[]models.AdminRewardRequestItem}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      403            {object}  map[string]string
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /admin/reward [get]
func (c *Controller) GetRewardRequests(ctx *gin.Context) {
	status := ctx.Query("status")
	logrus.WithField("status_filter", status).Info("GetRewardRequests: request received")

	code, resp := c.services.GetRewardRequests(ctx.Request.Context(), status)
	logrus.WithFields(logrus.Fields{
		"status_filter": status,
		"status":        code,
	}).Info("GetRewardRequests: response sent")
	ctx.JSON(code, resp)
}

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

// GetLedger godoc
// @Summary      Get double-entry ledger entries and fee summary
// @Description  Returns internal double-entry ledger rows (STOCK, CASH, BROKERAGE, STT, GST, OTHER_FEE) along with debit/credit balance and charge totals. Admin only.
// @Tags         Admin Ledger
// @Produce      json
// @Param        Authorization  header    string  true   "Admin JWT token"
// @Param        user_id        query     string  false  "Filter by user UUID"
// @Param        order_id       query     string  false  "Filter by order UUID"
// @Param        entry_type     query     string  false  "Filter by entry type (DEBIT, CREDIT)"
// @Param        account_type   query     string  false  "Filter by account type (STOCK, CASH, BROKERAGE, STT, GST, OTHER_FEE)"
// @Success      200            {object}  apihelpers.ApiRes{data=models.LedgerRes}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      403            {object}  map[string]string
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /admin/ledger [get]
func (c *Controller) GetLedger(ctx *gin.Context) {
	filters := services.LedgerFilters{
		UserID:      ctx.Query("user_id"),
		OrderID:     ctx.Query("order_id"),
		EntryType:   ctx.Query("entry_type"),
		AccountType: ctx.Query("account_type"),
	}

	logrus.WithFields(logrus.Fields{
		"user_id":      filters.UserID,
		"order_id":     filters.OrderID,
		"entry_type":   filters.EntryType,
		"account_type": filters.AccountType,
	}).Info("GetLedger: request received")

	code, resp := c.services.GetLedger(ctx.Request.Context(), filters)
	logrus.WithField("status", code).Info("GetLedger: response sent")
	ctx.JSON(code, resp)
}
