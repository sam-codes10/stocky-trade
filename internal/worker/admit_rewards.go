package worker

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

func AdmitUserReward(db *sql.DB, userId, rewardType string) {
	if db == nil {
		logrus.Error("AdmitUserReward: database connection is not initialized")
		return
	}
	if userId == "" {
		logrus.Warn("AdmitUserReward: empty userId")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tx, err := db.BeginTx(ctx, nil)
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
		WHERE user_id = $1 AND order_status = 'COMPLETED'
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
