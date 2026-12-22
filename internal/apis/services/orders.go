package services

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	externalapis "stocky-trade/external/apis"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

func (s *Service) GetStockDetails(ctx context.Context, symbol string) (int, apihelpers.ApiRes) {
	if s == nil || s.DB == nil {
		logrus.Error("GetStockDetails: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	symbol = strings.TrimSpace(symbol)

	var (
		rows *sql.Rows
		err  error
	)
	if symbol != "" {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT id, symbol, price, yesterday_price, created_at, updated_at
			FROM stocks_price
			WHERE UPPER(symbol) = UPPER($1)
			ORDER BY symbol ASC
		`, symbol)
	} else {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT id, symbol, price, yesterday_price, created_at, updated_at
			FROM stocks_price
			ORDER BY symbol ASC
		`)
	}
	if err != nil {
		logrus.WithError(err).WithField("symbol", symbol).Error("GetStockDetails: failed to query stocks_price")
		return apihelpers.SendInternalServerError("failed to fetch stock details")
	}
	defer rows.Close()

	stocks := []models.StockDetails{}
	for rows.Next() {
		var item models.StockDetails
		if err := rows.Scan(
			&item.ID,
			&item.Symbol,
			&item.Price,
			&item.YesterdayPrice,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			logrus.WithError(err).WithField("symbol", symbol).Error("GetStockDetails: failed to scan stock row")
			return apihelpers.SendInternalServerError("failed to fetch stock details")
		}
		stocks = append(stocks, item)
	}
	if err := rows.Err(); err != nil {
		logrus.WithError(err).WithField("symbol", symbol).Error("GetStockDetails: row iteration error")
		return apihelpers.SendInternalServerError("failed to fetch stock details")
	}

	if symbol != "" && len(stocks) == 0 {
		logrus.WithField("symbol", symbol).Warn("GetStockDetails: stock symbol not found")
		return http.StatusNotFound, apihelpers.ApiRes{
			Status:  false,
			Message: "stock not found",
			Data:    nil,
		}
	}

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "success",
		Data:    stocks,
	}
}

func (s *Service) GetPortfolio(ctx context.Context, userID string) (int, apihelpers.ApiRes) {
	if s == nil || s.DB == nil {
		logrus.Error("GetPortfolio: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	const query = `
		SELECT h.stock_id, sp.symbol, h.qty, h.avg_price, sp.price
		FROM holdings h
		JOIN stocks_price sp ON sp.id = h.stock_id
		WHERE h.user_id = $1 AND h.qty > 0
		ORDER BY sp.symbol ASC
	`

	rows, err := s.DB.QueryContext(ctx, query, userID)
	if err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetPortfolio: failed to query holdings")
		return apihelpers.SendInternalServerError("failed to fetch portfolio")
	}
	defer rows.Close()

	holdings := []models.PortfolioHolding{}
	var totalValue float64

	for rows.Next() {
		var h models.PortfolioHolding
		if err := rows.Scan(&h.StockID, &h.Symbol, &h.Quantity, &h.AvgPrice, &h.CurrentPrice); err != nil {
			logrus.WithError(err).WithField("user_id", userID).Error("GetPortfolio: failed to scan holding")
			return apihelpers.SendInternalServerError("failed to fetch portfolio")
		}
		h.CurrentValueINR = roundTo2(h.Quantity * h.CurrentPrice)
		totalValue += h.CurrentValueINR
		holdings = append(holdings, h)
	}
	if err := rows.Err(); err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetPortfolio: row iteration error")
		return apihelpers.SendInternalServerError("failed to fetch portfolio")
	}

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "success",
		Data: models.PortfolioRes{
			Holdings:      holdings,
			TotalValueINR: roundTo2(totalValue),
		},
	}
}

func (s *Service) PlaceOrder(ctx context.Context, userID, orderSide string, req *models.PlaceOrderRequest) (int, apihelpers.ApiRes) {
	if s == nil || s.DB == nil {
		logrus.Error("PlaceOrder: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	// Step 1: look up stock symbol and current price from stocks_price.
	var (
		symbol string
		price  float64
	)
	err := s.DB.QueryRowContext(ctx, `
		SELECT symbol, price
		FROM stocks_price
		WHERE id = $1
	`, req.StockID).Scan(&symbol, &price)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			logrus.WithFields(logrus.Fields{
				"user_id":  userID,
				"stock_id": req.StockID,
			}).Warn("PlaceOrder: stock not found")
			return http.StatusNotFound, apihelpers.ApiRes{
				Status:  false,
				Message: "stock not found",
				Data:    nil,
			}
		}
		logrus.WithError(err).WithFields(logrus.Fields{
			"user_id":  userID,
			"stock_id": req.StockID,
		}).Error("PlaceOrder: failed to fetch stock price")
		return apihelpers.SendInternalServerError("failed to fetch stock price")
	}

	// Step 2: insert order_details with status PENDING and NULL execution_id.
	var orderID string
	err = s.DB.QueryRowContext(ctx, `
		INSERT INTO order_details (user_id, stock_id, qty, price, execution_id, order_side, order_status, user_reward_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NULL, $5, 'PENDING', NULL, NOW(), NOW())
		RETURNING id
	`, userID, req.StockID, req.Quantity, price, orderSide).Scan(&orderID)
	if err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"user_id":    userID,
			"stock_id":   req.StockID,
			"order_side": orderSide,
		}).Error("PlaceOrder: failed to insert order_details")
		return apihelpers.SendInternalServerError("failed to place order")
	}

	// Step 3: call exchange API and update order_details to ACCEPTED with execution_id.
	orderReq := models.OrderDetails{
		OmsId:     orderID,
		UserId:    userID,
		StockId:   req.StockID,
		Quantity:  req.Quantity,
		OrderSide: orderSide,
	}

	executionID := externalapis.AcceptOrderRequest(orderReq)
	updateCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if executionID == "" {
		logrus.WithFields(logrus.Fields{
			"order_id":   orderID,
			"user_id":    userID,
			"order_side": orderSide,
		}).Error("PlaceOrder: exchange returned empty execution_id")
		if _, err := s.DB.ExecContext(updateCtx, `
			UPDATE order_details
			SET order_status = 'CANCELLED', updated_at = NOW()
			WHERE id = $1 AND order_status = 'PENDING'
		`, orderID); err != nil {
			logrus.WithError(err).WithField("order_id", orderID).Error("PlaceOrder: failed to mark order CANCELLED")
		}
		return apihelpers.SendInternalServerError("exchange failed to accept order")
	}

	if _, err := s.DB.ExecContext(updateCtx, `
		UPDATE order_details
		SET order_status = 'ACCEPTED', execution_id = $1, updated_at = NOW()
		WHERE id = $2 AND order_status = 'PENDING'
	`, executionID, orderID); err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"order_id":     orderID,
			"execution_id": executionID,
		}).Error("PlaceOrder: failed to update order_details to ACCEPTED")
		return apihelpers.SendInternalServerError("failed to update order status")
	}

	logrus.WithFields(logrus.Fields{
		"order_id":     orderID,
		"execution_id": executionID,
		"user_id":      userID,
		"stock_id":     req.StockID,
		"symbol":       symbol,
		"qty":          req.Quantity,
		"price":        price,
		"order_side":   orderSide,
	}).Info("PlaceOrder: order accepted by exchange")

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "order accepted",
		Data: models.PlaceOrderRes{
			OrderID:     orderID,
			ExecutionID: executionID,
			UserID:      userID,
			StockID:     req.StockID,
			Symbol:      symbol,
			Quantity:    req.Quantity,
			Price:       price,
			OrderSide:   orderSide,
			OrderStatus: "ACCEPTED",
		},
	}
}
