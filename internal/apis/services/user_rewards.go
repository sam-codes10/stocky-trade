package services

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

func (s *Service) AdmitUserReward(userId, rewardType string) {
	if s == nil || s.DB == nil {
		logrus.Error("AdmitUserReward: database connection is not initialized")
		return
	}
	if userId == "" {
		logrus.Warn("AdmitUserReward: empty userId")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		logrus.WithError(err).WithField("user_id", userId).Error("AdmitUserReward: failed to begin transaction")
		return
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Serialize concurrent reward checks for the same user to avoid duplicate inserts.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", userId); err != nil {
		logrus.WithError(err).WithField("user_id", userId).Error("AdmitUserReward: failed to acquire user lock")
		return
	}

	// Step 1: verify userId exists in users with role 'client'.
	var isClient bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM users
			WHERE id = $1 AND role = 'client'
		)
	`, userId).Scan(&isClient)
	if err != nil {
		logrus.WithError(err).WithField("user_id", userId).Error("AdmitUserReward: failed to verify client user")
		return
	}
	if !isClient {
		logrus.WithFields(logrus.Fields{
			"user_id":     userId,
			"reward_type": rewardType,
		}).Warn("AdmitUserReward: user not found or not a client")
		return
	}

	switch rewardType {
	case "welcome":
		if err := admitWelcomeReward(ctx, tx, userId); err != nil {
			logrus.WithError(err).WithField("user_id", userId).Error("AdmitUserReward: failed to admit welcome reward")
			return
		}
	default:
		if err := admitOrderMilestoneRewards(ctx, tx, userId); err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{
				"user_id":     userId,
				"reward_type": rewardType,
			}).Error("AdmitUserReward: failed to admit milestone rewards")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"user_id":     userId,
			"reward_type": rewardType,
		}).Error("AdmitUserReward: failed to commit transaction")
	}
}

func admitWelcomeReward(ctx context.Context, tx *sql.Tx, userId string) error {
	var alreadyAwarded bool
	err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM user_rewards ur
			JOIN reward_rules rr ON rr.id = ur.reward_rule_id
			WHERE ur.user_id = $1 AND rr.reward_name = 'welcome'
		)
	`, userId).Scan(&alreadyAwarded)
	if err != nil {
		return err
	}
	if alreadyAwarded {
		logrus.WithField("user_id", userId).Info("AdmitUserReward: welcome reward already exists for user")
		return nil
	}

	var ruleID string
	err = tx.QueryRowContext(ctx, `
		SELECT id
		FROM reward_rules
		WHERE reward_name = 'welcome' AND is_active = TRUE
		LIMIT 1
	`).Scan(&ruleID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			logrus.Warn("AdmitUserReward: no active welcome reward rule found")
			return nil
		}
		return err
	}

	if err := insertPendingUserReward(ctx, tx, userId, ruleID); err != nil {
		return err
	}

	logrus.WithFields(logrus.Fields{
		"user_id":        userId,
		"reward_rule_id": ruleID,
		"reward_name":    "welcome",
		"status":         "PENDING",
	}).Info("AdmitUserReward: admitted welcome reward")
	return nil
}

func admitOrderMilestoneRewards(ctx context.Context, tx *sql.Tx, userId string) error {
	var orderCount int
	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM order_details
		WHERE user_id = $1 AND order_status = 'EXECUTED'
	`, userId).Scan(&orderCount)
	if err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT rr.id, rr.reward_name
		FROM reward_rules rr
		WHERE rr.is_active = TRUE
		  AND rr.reward_name <> 'welcome'
		  AND NOT EXISTS (
			  SELECT 1
			  FROM user_rewards ur
			  WHERE ur.user_id = $1 AND ur.reward_rule_id = rr.id
		  )
		ORDER BY rr.created_at ASC
	`, userId)
	if err != nil {
		return err
	}
	defer rows.Close()

	type candidateRule struct {
		id   string
		name string
	}

	var candidates []candidateRule
	for rows.Next() {
		var r candidateRule
		if err := rows.Scan(&r.id, &r.name); err != nil {
			return err
		}
		candidates = append(candidates, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Close rows before executing inserts on the same transaction.
	if err := rows.Close(); err != nil {
		return err
	}

	for _, rule := range candidates {
		threshold, ok := parseOrderThreshold(rule.name)
		if !ok {
			logrus.WithField("reward_name", rule.name).Debug("AdmitUserReward: skipping non-order milestone rule")
			continue
		}
		if orderCount < threshold {
			continue
		}

		if err := insertPendingUserReward(ctx, tx, userId, rule.id); err != nil {
			return err
		}

		logrus.WithFields(logrus.Fields{
			"user_id":        userId,
			"reward_rule_id": rule.id,
			"reward_name":    rule.name,
			"order_count":    orderCount,
			"threshold":      threshold,
			"status":         "PENDING",
		}).Info("AdmitUserReward: admitted order milestone reward")
	}

	return nil
}

func insertPendingUserReward(ctx context.Context, tx *sql.Tx, userId, ruleID string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO user_rewards (user_id, reward_rule_id, status, created_at, updated_at)
		VALUES ($1, $2, 'PENDING', NOW(), NOW())
		ON CONFLICT DO NOTHING
	`, userId, ruleID)
	return err
}

// parseOrderThreshold extracts N from rule names like "5 orders" or "1 order".
func parseOrderThreshold(rewardName string) (int, bool) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(rewardName)))
	if len(fields) != 2 {
		return 0, false
	}
	if fields[1] != "order" && fields[1] != "orders" {
		return 0, false
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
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
