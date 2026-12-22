package services

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"
	"stocky-trade/internal/worker"
	"strings"

	"github.com/sirupsen/logrus"
)

var validRewardStatuses = map[string]bool{
	"PENDING":    true,
	"APPROVED":   true,
	"REJECTED":   true,
	"PROCESSING": true,
	"COMPLETED":  true,
	"FAILED":     true,
}

func (s *Service) GetRewardRequests(ctx context.Context, status string) (int, apihelpers.ApiRes) {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status == "" {
		status = "PENDING"
	}
	if !validRewardStatuses[status] {
		return http.StatusBadRequest, apihelpers.ApiRes{
			Status:  false,
			Message: "invalid status filter (allowed: PENDING, APPROVED, REJECTED, PROCESSING, COMPLETED, FAILED)",
			Data:    nil,
		}
	}

	if s == nil || s.DB == nil {
		logrus.Error("GetRewardRequests: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	const query = `
		SELECT ur.id, ur.user_id, u.email, ur.reward_rule_id, rr.reward_name, sp.symbol, rr.reward_quantity, ur.status, ur.created_at, ur.updated_at
		FROM user_rewards ur
		JOIN users u ON u.id = ur.user_id
		JOIN reward_rules rr ON rr.id = ur.reward_rule_id
		JOIN stocks_price sp ON sp.id = rr.reward_stock_id
		WHERE ur.status = $1
		ORDER BY ur.created_at ASC
	`

	rows, err := s.DB.QueryContext(ctx, query, status)
	if err != nil {
		logrus.WithError(err).WithField("status_filter", status).Error("GetRewardRequests: failed to query user_rewards")
		return apihelpers.SendInternalServerError("failed to fetch reward requests")
	}
	defer rows.Close()

	items := []models.AdminRewardRequestItem{}
	for rows.Next() {
		var item models.AdminRewardRequestItem
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.UserEmail,
			&item.RewardRuleID,
			&item.RewardName,
			&item.Symbol,
			&item.RewardQuantity,
			&item.Status,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			logrus.WithError(err).WithField("status_filter", status).Error("GetRewardRequests: failed to scan row")
			return apihelpers.SendInternalServerError("failed to fetch reward requests")
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		logrus.WithError(err).WithField("status_filter", status).Error("GetRewardRequests: row iteration error")
		return apihelpers.SendInternalServerError("failed to fetch reward requests")
	}

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "success",
		Data:    items,
	}
}

func (s *Service) ApproveOrRejectRewardRequests(ctx context.Context, req *models.RewardDecisionRequest) (int, apihelpers.ApiRes) {
	if s == nil || s.DB == nil {
		logrus.Error("ApproveOrRejectRewardRequests: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}
	if s.RewardPool == nil {
		logrus.Error("ApproveOrRejectRewardRequests: reward worker pool is not initialized")
		return apihelpers.SendInternalServerError("reward worker pool is not initialized")
	}

	result := models.RewardDecisionResult{
		Approved: []string{},
		Rejected: []string{},
		Skipped:  []string{},
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		logrus.WithError(err).Error("ApproveOrRejectRewardRequests: failed to begin transaction")
		return apihelpers.SendInternalServerError("failed to process reward requests")
	}
	defer func() {
		_ = tx.Rollback()
	}()

	const updateQuery = `
		UPDATE user_rewards
		SET status = $1, updated_at = NOW()
		WHERE id = $2 AND status = 'PENDING'
		RETURNING id, user_id, reward_rule_id
	`

	var jobsToEnqueue []worker.RewardJob

	for _, decision := range req.Decisions {
		newStatus := "REJECTED"
		if decision.Action == "approve" {
			newStatus = "APPROVED"
		}

		var job worker.RewardJob
		err := tx.QueryRowContext(ctx, updateQuery, newStatus, decision.ID).Scan(
			&job.UserRewardID,
			&job.UserID,
			&job.RewardRuleID,
		)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				logrus.WithFields(logrus.Fields{
					"reward_id": decision.ID,
					"action":    decision.Action,
				}).Warn("ApproveOrRejectRewardRequests: reward not found or not PENDING")
				result.Skipped = append(result.Skipped, decision.ID)
				continue
			}
			logrus.WithError(err).WithFields(logrus.Fields{
				"reward_id": decision.ID,
				"action":    decision.Action,
			}).Error("ApproveOrRejectRewardRequests: failed to update reward status")
			return apihelpers.SendInternalServerError("failed to update reward request")
		}

		if newStatus == "APPROVED" {
			result.Approved = append(result.Approved, job.UserRewardID)
			jobsToEnqueue = append(jobsToEnqueue, job)
		} else {
			result.Rejected = append(result.Rejected, job.UserRewardID)
		}
	}

	if err := tx.Commit(); err != nil {
		logrus.WithError(err).Error("ApproveOrRejectRewardRequests: failed to commit transaction")
		return apihelpers.SendInternalServerError("failed to commit reward decisions")
	}

	// Enqueue only after commit so workers never process rolled-back approvals.
	for _, job := range jobsToEnqueue {
		if err := s.RewardPool.Enqueue(job); err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{
				"reward_id":      job.UserRewardID,
				"user_id":        job.UserID,
				"reward_rule_id": job.RewardRuleID,
			}).Error("ApproveOrRejectRewardRequests: failed to enqueue approved reward job")
			result.QueueFailed = append(result.QueueFailed, job.UserRewardID)
			continue
		}
		logrus.WithFields(logrus.Fields{
			"reward_id":      job.UserRewardID,
			"user_id":        job.UserID,
			"reward_rule_id": job.RewardRuleID,
		}).Info("ApproveOrRejectRewardRequests: enqueued approved reward job")
	}

	logrus.WithFields(logrus.Fields{
		"approved":     len(result.Approved),
		"rejected":     len(result.Rejected),
		"skipped":      len(result.Skipped),
		"queue_failed": len(result.QueueFailed),
	}).Info("ApproveOrRejectRewardRequests: completed")

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "reward requests processed",
		Data:    result,
	}
}
