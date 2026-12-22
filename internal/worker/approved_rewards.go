package worker

import (
	"context"
	"database/sql"
	"errors"
	externalapis "stocky-trade/external/apis"
	"stocky-trade/internal/apis/models"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

const (
	defaultWorkerCount = 8
	defaultQueueSize   = 100
)

var ErrQueueFull = errors.New("reward job queue is full")

type RewardJob struct {
	UserRewardID string
	UserID       string
	RewardRuleID string
}

type RewardWorkerPool struct {
	db         *sql.DB
	rewardJobs chan RewardJob
	numWorkers int
	wg         sync.WaitGroup
	startOnce  sync.Once
	closeOnce  sync.Once
	stopMu     sync.RWMutex
	closed     bool
}

func NewRewardWorkerPool(db *sql.DB, numWorkers, bufferSize int) *RewardWorkerPool {
	if numWorkers <= 0 {
		numWorkers = defaultWorkerCount
	}
	if bufferSize <= 0 {
		bufferSize = defaultQueueSize
	}

	return &RewardWorkerPool{
		db:         db,
		rewardJobs: make(chan RewardJob, bufferSize),
		numWorkers: numWorkers,
	}
}

func (p *RewardWorkerPool) Start(ctx context.Context) {
	p.startOnce.Do(func() {
		for i := 1; i <= p.numWorkers; i++ {
			workerID := i
			p.wg.Add(1)
			go func() {
				defer p.wg.Done()
				logrus.WithField("worker_id", workerID).Info("Reward worker started")

				for {
					select {
					case <-ctx.Done():
						logrus.WithField("worker_id", workerID).Info("Reward worker stopping (context cancelled)")
						return
					case rewardJob, ok := <-p.rewardJobs:
						if !ok {
							logrus.WithField("worker_id", workerID).Info("Reward worker stopping (queue closed)")
							return
						}
						logrus.WithFields(logrus.Fields{
							"worker_id":      workerID,
							"reward_id":      rewardJob.UserRewardID,
							"user_id":        rewardJob.UserID,
							"reward_rule_id": rewardJob.RewardRuleID,
						}).Info("Reward worker picked up rewardJob")
						ProcessApprovedRequests(ctx, p.db, rewardJob)
					}
				}
			}()
		}
	})
}

func (p *RewardWorkerPool) Enqueue(job RewardJob) error {
	p.stopMu.RLock()
	defer p.stopMu.RUnlock()

	if p.closed {
		return errors.New("reward job queue is closed")
	}

	select {
	case p.rewardJobs <- job:
		return nil
	default:
		return ErrQueueFull
	}
}

func (p *RewardWorkerPool) Stop() {
	p.closeOnce.Do(func() {
		p.stopMu.Lock()
		p.closed = true
		close(p.rewardJobs)
		p.stopMu.Unlock()
	})
	p.wg.Wait()
}

func ProcessApprovedRequests(ctx context.Context, db *sql.DB, rewardJob RewardJob) {
	if db == nil {
		logrus.WithField("user_reward_id", rewardJob.UserRewardID).Error("ProcessApprovedRequests: database connection is not initialized")
		return
	}

	// Step 1 & 2 run in a single transaction so we lock the APPROVED row,
	// create the PENDING order_details record, and move user_rewards to PROCESSING atomically.
	txCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	tx, err := db.BeginTx(txCtx, nil)
	if err != nil {
		logrus.WithError(err).WithField("user_reward_id", rewardJob.UserRewardID).Error("ProcessApprovedRequests: failed to begin transaction")
		return
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Step 1: get reward data from user_rewards, reward_rules, and stocks_price.
	var (
		userID   string
		stockID  string
		quantity float64
		price    float64
	)
	err = tx.QueryRowContext(txCtx, `
		SELECT ur.user_id, rr.reward_stock_id, rr.reward_quantity, sp.price
		FROM user_rewards ur
		JOIN reward_rules rr ON rr.id = ur.reward_rule_id
		JOIN stocks_price sp ON sp.id = rr.reward_stock_id
		WHERE ur.id = $1 AND ur.status = 'APPROVED'
		FOR UPDATE OF ur
	`, rewardJob.UserRewardID).Scan(&userID, &stockID, &quantity, &price)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			logrus.WithField("user_reward_id", rewardJob.UserRewardID).Warn("ProcessApprovedRequests: reward not found or not APPROVED")
			return
		}
		logrus.WithError(err).WithField("user_reward_id", rewardJob.UserRewardID).Error("ProcessApprovedRequests: failed to fetch reward data")
		return
	}

	// Step 2: insert order_details with status PENDING and NULL execution_id,
	// and update user_rewards status to PROCESSING.
	var orderID string
	err = tx.QueryRowContext(txCtx, `
		INSERT INTO order_details (user_id, stock_id, qty, price, execution_id, order_side, order_status, user_reward_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NULL, 'BUY', 'PENDING', $5, NOW(), NOW())
		RETURNING id
	`, userID, stockID, quantity, price, rewardJob.UserRewardID).Scan(&orderID)
	if err != nil {
		logrus.WithError(err).WithField("user_reward_id", rewardJob.UserRewardID).Error("ProcessApprovedRequests: failed to insert order_details")
		return
	}

	if _, err := tx.ExecContext(txCtx, `
		UPDATE user_rewards
		SET status = 'PROCESSING', updated_at = NOW()
		WHERE id = $1
	`, rewardJob.UserRewardID); err != nil {
		logrus.WithError(err).WithField("user_reward_id", rewardJob.UserRewardID).Error("ProcessApprovedRequests: failed to update user_rewards status to PROCESSING")
		return
	}

	if err := tx.Commit(); err != nil {
		logrus.WithError(err).WithField("user_reward_id", rewardJob.UserRewardID).Error("ProcessApprovedRequests: failed to commit transaction")
		return
	}

	// Step 3: call exchange API and update order_details to ACCEPTED with execution_id.
	orderReq := models.OrderDetails{
		OmsId:     orderID,
		UserId:    userID,
		StockId:   stockID,
		Quantity:  quantity,
		OrderSide: "BUY",
	}

	executionID := externalapis.AcceptOrderRequest(orderReq)
	updateCtx, updateCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer updateCancel()

	if executionID == "" {
		logrus.WithFields(logrus.Fields{
			"user_reward_id": rewardJob.UserRewardID,
			"order_id":       orderID,
		}).Error("ProcessApprovedRequests: exchange returned empty execution_id")
		if _, err := db.ExecContext(updateCtx, `
			UPDATE user_rewards
			SET status = 'FAILED', updated_at = NOW()
			WHERE id = $1
		`, rewardJob.UserRewardID); err != nil {
			logrus.WithError(err).WithField("user_reward_id", rewardJob.UserRewardID).Error("ProcessApprovedRequests: failed to mark user_rewards as FAILED")
		}
		return
	}

	if _, err := db.ExecContext(updateCtx, `
		UPDATE order_details
		SET order_status = 'ACCEPTED', execution_id = $1, updated_at = NOW()
		WHERE id = $2 AND order_status = 'PENDING'
	`, executionID, orderID); err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"user_reward_id": rewardJob.UserRewardID,
			"order_id":       orderID,
			"execution_id":   executionID,
		}).Error("ProcessApprovedRequests: failed to update order_details to ACCEPTED")
		return
	}

	logrus.WithFields(logrus.Fields{
		"user_reward_id": rewardJob.UserRewardID,
		"order_id":       orderID,
		"execution_id":   executionID,
		"user_id":        userID,
		"stock_id":       stockID,
		"qty":            quantity,
		"price":          price,
	}).Info("ProcessApprovedRequests: order accepted by exchange")
}
