package controllers

import (
	"net/http"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

// GetStockDetails godoc
// @Summary      Fetch stock metadata and prices by symbol
// @Description  Returns stock metadata from stocks_price. Pass optional query param "symbol" to filter by symbol (returns 404 if not found).
// @Tags         User Portfolio & Orders
// @Produce      json
// @Param        Authorization  header    string  true   "JWT auth token"
// @Param        symbol         query     string  false  "Stock symbol (e.g. INFY, TCS)"
// @Success      200            {object}  apihelpers.ApiRes{data=[]models.StockDetails}
// @Failure      401            {object}  map[string]string
// @Failure      404            {object}  apihelpers.ApiRes
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /user/stock-details [get]
func (c *Controller) GetStockDetails(ctx *gin.Context) {
	symbol := ctx.Query("symbol")
	logrus.WithField("symbol", symbol).Info("GetStockDetails: request received")

	code, resp := c.services.GetStockDetails(ctx.Request.Context(), symbol)
	logrus.WithFields(logrus.Fields{
		"symbol": symbol,
		"status": code,
	}).Info("GetStockDetails: response sent")
	ctx.JSON(code, resp)
}

// GetPortfolio godoc
// @Summary      Get user's holdings portfolio
// @Description  Returns holdings per stock symbol with current INR value. Clients can only access their own portfolio; admins can access any user.
// @Tags         User Portfolio & Orders
// @Produce      json
// @Param        Authorization  header    string  true  "JWT auth token"
// @Param        userId         path      string  true  "User UUID"
// @Success      200            {object}  apihelpers.ApiRes{data=models.PortfolioRes}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      403            {object}  apihelpers.ApiRes
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /user/portfolio/{userId} [get]
func (c *Controller) GetPortfolio(ctx *gin.Context) {
	userID, ok := authorizeUserAccess(ctx)
	if !ok {
		return
	}

	logrus.WithField("user_id", userID).Info("GetPortfolio: request received")
	code, resp := c.services.GetPortfolio(ctx.Request.Context(), userID)
	logrus.WithFields(logrus.Fields{
		"user_id": userID,
		"status":  code,
	}).Info("GetPortfolio: response sent")
	ctx.JSON(code, resp)
}

// PlaceOrder godoc
// @Summary      Place a BUY or SELL stock order
// @Description  Creates a PENDING order in order_details, submits it to the exchange, and marks it ACCEPTED with execution_id.
// @Tags         User Portfolio & Orders
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string                    true  "JWT auth token"
// @Param        request        body      models.PlaceOrderRequest  true  "Order payload (order_side: BUY or SELL)"
// @Success      200            {object}  apihelpers.ApiRes{data=models.PlaceOrderRes}
// @Failure      400            {object}  apihelpers.ApiRes
// @Failure      401            {object}  map[string]string
// @Failure      404            {object}  apihelpers.ApiRes
// @Failure      500            {object}  apihelpers.ApiRes
// @Router       /user/order [post]
func (c *Controller) PlaceOrder(ctx *gin.Context) {
	var params models.PlaceOrderRequest
	if err := ctx.ShouldBindBodyWithJSON(&params); err != nil {
		logrus.WithError(err).Warn("PlaceOrder: invalid request payload")
		ctx.JSON(http.StatusBadRequest, apihelpers.ApiRes{
			Status:  false,
			Message: err.Error(),
			Data:    nil,
		})
		return
	}

	userID := ctx.GetString("user_id")
	logrus.WithFields(logrus.Fields{
		"user_id":    userID,
		"stock_id":   params.StockID,
		"quantity":   params.Quantity,
		"order_side": params.OrderSide,
	}).Info("PlaceOrder: request received")

	code, resp := c.services.PlaceOrder(ctx.Request.Context(), userID, params.OrderSide, &params)
	logrus.WithFields(logrus.Fields{
		"user_id":    userID,
		"order_side": params.OrderSide,
		"status":     code,
	}).Info("PlaceOrder: response sent")
	ctx.JSON(code, resp)
}
