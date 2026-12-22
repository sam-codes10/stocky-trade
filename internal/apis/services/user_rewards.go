package services

import (
	"context"
	"math"
	"net/http"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"
	"stocky-trade/internal/worker"

	"github.com/sirupsen/logrus"
)

func (s *Service) AdmitUserReward(userId, rewardType string) {
	if s == nil {
		return
	}
	worker.AdmitUserReward(s.DB, userId, rewardType)
}

func (s *Service) GetTodayStocks(ctx context.Context, userID string) (int, apihelpers.ApiRes) {
	if s == nil || s.DB == nil {
		logrus.Error("GetTodayStocks: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	const query = `
		SELECT ur.id, rr.reward_name, sp.id, sp.symbol, rr.reward_quantity, sp.price, ur.status, ur.created_at
		FROM user_rewards ur
		JOIN reward_rules rr ON rr.id = ur.reward_rule_id
		JOIN stocks_price sp ON sp.id = rr.reward_stock_id
		WHERE ur.user_id = $1
		  AND ur.status = 'COMPLETED'
		  AND ur.created_at::date = CURRENT_DATE
		ORDER BY ur.created_at DESC
	`

	rows, err := s.DB.QueryContext(ctx, query, userID)
	if err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetTodayStocks: failed to query rewards")
		return apihelpers.SendInternalServerError("failed to fetch today's stock rewards")
	}
	defer rows.Close()

	rewards := []models.TodayStockReward{}
	for rows.Next() {
		var item models.TodayStockReward
		if err := rows.Scan(
			&item.UserRewardID,
			&item.RewardName,
			&item.StockID,
			&item.Symbol,
			&item.Quantity,
			&item.CurrentPrice,
			&item.Status,
			&item.CreatedAt,
		); err != nil {
			logrus.WithError(err).WithField("user_id", userID).Error("GetTodayStocks: failed to scan row")
			return apihelpers.SendInternalServerError("failed to fetch today's stock rewards")
		}
		item.INRValue = roundTo2(item.Quantity * item.CurrentPrice)
		rewards = append(rewards, item)
	}
	if err := rows.Err(); err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetTodayStocks: row iteration error")
		return apihelpers.SendInternalServerError("failed to fetch today's stock rewards")
	}

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "success",
		Data:    rewards,
	}
}

func (s *Service) GetHistoricalINR(ctx context.Context, userID string) (int, apihelpers.ApiRes) {
	if s == nil || s.DB == nil {
		logrus.Error("GetHistoricalINR: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	const query = `
		SELECT TO_CHAR(ur.created_at::date, 'YYYY-MM-DD') AS reward_date,
		       COALESCE(SUM(rr.reward_quantity * sp.yesterday_price), 0) AS inr_value
		FROM user_rewards ur
		JOIN reward_rules rr ON rr.id = ur.reward_rule_id
		JOIN stocks_price sp ON sp.id = rr.reward_stock_id
		WHERE ur.user_id = $1
		  AND ur.status = 'COMPLETED'
		  AND ur.created_at::date < CURRENT_DATE
		GROUP BY ur.created_at::date
		ORDER BY ur.created_at::date ASC
	`

	rows, err := s.DB.QueryContext(ctx, query, userID)
	if err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetHistoricalINR: failed to query historical values")
		return apihelpers.SendInternalServerError("failed to fetch historical INR values")
	}
	defer rows.Close()

	history := []models.HistoricalINRValue{}
	for rows.Next() {
		var item models.HistoricalINRValue
		if err := rows.Scan(&item.Date, &item.INRValue); err != nil {
			logrus.WithError(err).WithField("user_id", userID).Error("GetHistoricalINR: failed to scan row")
			return apihelpers.SendInternalServerError("failed to fetch historical INR values")
		}
		item.INRValue = roundTo2(item.INRValue)
		history = append(history, item)
	}
	if err := rows.Err(); err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetHistoricalINR: row iteration error")
		return apihelpers.SendInternalServerError("failed to fetch historical INR values")
	}

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "success",
		Data:    history,
	}
}

func (s *Service) GetUserStats(ctx context.Context, userID string) (int, apihelpers.ApiRes) {
	if s == nil || s.DB == nil {
		logrus.Error("GetUserStats: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	const todayRewardsQuery = `
		SELECT sp.symbol, COALESCE(SUM(rr.reward_quantity), 0) AS total_shares
		FROM user_rewards ur
		JOIN reward_rules rr ON rr.id = ur.reward_rule_id
		JOIN stocks_price sp ON sp.id = rr.reward_stock_id
		WHERE ur.user_id = $1
		  AND ur.status = 'COMPLETED'
		  AND ur.created_at::date = CURRENT_DATE
		GROUP BY sp.symbol
		ORDER BY sp.symbol ASC
	`

	rows, err := s.DB.QueryContext(ctx, todayRewardsQuery, userID)
	if err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetUserStats: failed to query today's rewards")
		return apihelpers.SendInternalServerError("failed to fetch user stats")
	}
	defer rows.Close()

	summaries := []models.TodaySymbolRewardSummary{}
	for rows.Next() {
		var item models.TodaySymbolRewardSummary
		if err := rows.Scan(&item.Symbol, &item.TotalShares); err != nil {
			logrus.WithError(err).WithField("user_id", userID).Error("GetUserStats: failed to scan reward summary")
			return apihelpers.SendInternalServerError("failed to fetch user stats")
		}
		summaries = append(summaries, item)
	}
	if err := rows.Err(); err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetUserStats: row iteration error")
		return apihelpers.SendInternalServerError("failed to fetch user stats")
	}

	const portfolioQuery = `
		SELECT
			COALESCE((
				SELECT SUM(h.qty * sp.price)
				FROM holdings h
				JOIN stocks_price sp ON sp.id = h.stock_id
				WHERE h.user_id = $1
			), 0)
			+
			COALESCE((
				SELECT SUM((p.buy_qty - p.sell_qty) * sp.price)
				FROM positions p
				JOIN stocks_price sp ON sp.id = p.stock_id
				WHERE p.user_id = $1
			), 0) AS portfolio_value_inr
	`

	var portfolioValue float64
	if err := s.DB.QueryRowContext(ctx, portfolioQuery, userID).Scan(&portfolioValue); err != nil {
		logrus.WithError(err).WithField("user_id", userID).Error("GetUserStats: failed to query portfolio value")
		return apihelpers.SendInternalServerError("failed to fetch user stats")
	}

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "success",
		Data: models.UserStatsRes{
			TodayRewardsBySymbol: summaries,
			PortfolioValueINR:    roundTo2(portfolioValue),
		},
	}
}

func roundTo2(val float64) float64 {
	return math.Round(val*100) / 100
}
