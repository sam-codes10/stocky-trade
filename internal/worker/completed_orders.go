package worker

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"stocky-trade/external/webhooks"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

type OrderUpdateWorkerPool struct {
	db         *sql.DB
	numWorkers int
	wg         sync.WaitGroup
	startOnce  sync.Once
}

func NewOrderUpdateWorkerPool(db *sql.DB, numWorkers int) *OrderUpdateWorkerPool {
	if numWorkers <= 0 {
		numWorkers = defaultWorkerCount
	}

	return &OrderUpdateWorkerPool{
		db:         db,
		numWorkers: numWorkers,
	}
}

func (p *OrderUpdateWorkerPool) Start(ctx context.Context) {
	p.startOnce.Do(func() {
		for i := 1; i <= p.numWorkers; i++ {
			workerID := i
			p.wg.Add(1)
			go func() {
				defer p.wg.Done()
				logrus.WithField("worker_id", workerID).Info("Order update worker started")

				for {
					select {
					case <-ctx.Done():
						logrus.WithField("worker_id", workerID).Info("Order update worker stopping (context cancelled)")
						return
					case job := <-webhooks.OrderUpdatesChan:
						logrus.WithFields(logrus.Fields{
							"worker_id":     workerID,
							"execution_id":  job.ExecutionID,
							"oms_id":        job.OmsID,
							"order_status":  job.OrderStatus,
							"total_charges": job.Charges.TotalCharges,
						}).Info("Order update worker picked up job")
						ProcessOrderUpdates(ctx, p.db, job.ExecutionID, job.OmsID, job.OrderStatus, job.Charges)
					}
				}
			}()
		}
	})
}

func (p *OrderUpdateWorkerPool) Stop() {
	p.wg.Wait()
}

func ProcessOrderUpdates(ctx context.Context, db *sql.DB, execution_id, oms_id, order_status string, charges webhooks.OrderCharges) {
	if db == nil {
		logrus.WithField("oms_id", oms_id).Error("ProcessOrderUpdates: database connection is not initialized")
		return
	}
	if oms_id == "" || order_status == "" {
		logrus.WithFields(logrus.Fields{
			"oms_id":       oms_id,
			"execution_id": execution_id,
			"order_status": order_status,
		}).Warn("ProcessOrderUpdates: missing oms_id or order_status")
		return
	}

	txCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	tx, err := db.BeginTx(txCtx, nil)
	if err != nil {
		logrus.WithError(err).WithField("oms_id", oms_id).Error("ProcessOrderUpdates: failed to begin transaction")
		return
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Step 1: fetch and lock order_details by id.
	var (
		userID        string
		stockID       string
		qty           float64
		price         float64
		orderSide     string
		currentStatus string
		userRewardID  sql.NullString
	)
	err = tx.QueryRowContext(txCtx, `
		SELECT user_id, stock_id, qty, price, order_side, order_status, user_reward_id
		FROM order_details
		WHERE id = $1
		FOR UPDATE
	`, oms_id).Scan(&userID, &stockID, &qty, &price, &orderSide, &currentStatus, &userRewardID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			logrus.WithField("oms_id", oms_id).Warn("ProcessOrderUpdates: order not found")
			return
		}
		logrus.WithError(err).WithField("oms_id", oms_id).Error("ProcessOrderUpdates: failed to fetch order_details")
		return
	}

	// Skip already-finalized orders to prevent double-counting positions or duplicate ledger rows.
	if currentStatus == "COMPLETED" || currentStatus == "CANCELLED" {
		logrus.WithFields(logrus.Fields{
			"oms_id":         oms_id,
			"current_status": currentStatus,
			"new_status":     order_status,
		}).Info("ProcessOrderUpdates: order already finalized, skipping")
		return
	}

	if _, err := tx.ExecContext(txCtx, `
		UPDATE order_details
		SET order_status = $1,
		    execution_id = COALESCE(NULLIF($2, '')::uuid, execution_id),
		    updated_at = NOW()
		WHERE id = $3
	`, order_status, execution_id, oms_id); err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"oms_id":       oms_id,
			"execution_id": execution_id,
			"order_status": order_status,
		}).Error("ProcessOrderUpdates: failed to update order_details")
		return
	}

	if order_status == "COMPLETED" {
		if userRewardID.Valid {
			if _, err := tx.ExecContext(txCtx, `
				UPDATE user_rewards
				SET status = 'COMPLETED', updated_at = NOW()
				WHERE id = $1
			`, userRewardID.String); err != nil {
				logrus.WithError(err).WithFields(logrus.Fields{
					"oms_id":         oms_id,
					"user_reward_id": userRewardID.String,
				}).Error("ProcessOrderUpdates: failed to update user_rewards status to COMPLETED")
				return
			}
		}

		if err := upsertPosition(txCtx, tx, userID, stockID, orderSide, qty, price); err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{
				"oms_id":     oms_id,
				"user_id":    userID,
				"stock_id":   stockID,
				"order_side": orderSide,
			}).Error("ProcessOrderUpdates: failed to upsert positions")
			return
		}
	}

	// Step 2: insert balanced double-entry ledger rows for completed orders.
	if order_status == "COMPLETED" {
		if err := insertDoubleEntryLedger(txCtx, tx, userID, stockID, oms_id, orderSide, order_status, qty, price, charges, userRewardID); err != nil {
			logrus.WithError(err).WithField("oms_id", oms_id).Error("ProcessOrderUpdates: failed to insert ledger entries")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		logrus.WithError(err).WithField("oms_id", oms_id).Error("ProcessOrderUpdates: failed to commit transaction")
		return
	}

	logrus.WithFields(logrus.Fields{
		"oms_id":         oms_id,
		"execution_id":   execution_id,
		"user_id":        userID,
		"stock_id":       stockID,
		"order_side":     orderSide,
		"order_status":   order_status,
		"qty":            qty,
		"price":          price,
		"total_charges":  charges.TotalCharges,
		"user_reward_id": userRewardID.String,
	}).Info("ProcessOrderUpdates: order update processed successfully")

	if order_status == "COMPLETED" && !userRewardID.Valid {
		go AdmitUserReward(db, userID, "order")
	}
}

func insertDoubleEntryLedger(ctx context.Context, tx *sql.Tx, userID, stockID, orderID, orderSide, orderStatus string, qty, price float64, charges webhooks.OrderCharges, userRewardID sql.NullString) error {
	round4 := func(v float64) float64 {
		return math.Round(v*10000) / 10000
	}

	gross := round4(qty * price)
	brokerage := round4(charges.Brokerage)
	stt := round4(charges.STT)
	gst := round4(charges.GST)
	otherCharges := round4(charges.OtherCharges)
	totalCharges := round4(brokerage + stt + gst + otherCharges)

	type ledgerRow struct {
		entryType    string
		accountType  string
		qty          float64
		amountINR    float64
		brokerage    float64
		stt          float64
		gst          float64
		otherCharges float64
		totalCharges float64
	}

	var rows []ledgerRow
	if orderSide == "BUY" {
		// BUY: DEBIT STOCK (gross) + DEBIT fee expenses = CREDIT CASH (gross + total_charges)
		rows = []ledgerRow{
			{entryType: "DEBIT", accountType: "STOCK", qty: qty, amountINR: gross},
			{entryType: "DEBIT", accountType: "BROKERAGE", amountINR: brokerage, brokerage: brokerage},
			{entryType: "DEBIT", accountType: "STT", amountINR: stt, stt: stt},
			{entryType: "DEBIT", accountType: "GST", amountINR: gst, gst: gst},
			{entryType: "DEBIT", accountType: "OTHER_FEE", amountINR: otherCharges, otherCharges: otherCharges},
			{entryType: "CREDIT", accountType: "CASH", amountINR: round4(gross + totalCharges), totalCharges: totalCharges},
		}
	} else {
		// SELL: DEBIT CASH (gross - total_charges) + DEBIT fee expenses = CREDIT STOCK (gross)
		rows = []ledgerRow{
			{entryType: "CREDIT", accountType: "STOCK", qty: qty, amountINR: gross},
			{entryType: "DEBIT", accountType: "BROKERAGE", amountINR: brokerage, brokerage: brokerage},
			{entryType: "DEBIT", accountType: "STT", amountINR: stt, stt: stt},
			{entryType: "DEBIT", accountType: "GST", amountINR: gst, gst: gst},
			{entryType: "DEBIT", accountType: "OTHER_FEE", amountINR: otherCharges, otherCharges: otherCharges},
			{entryType: "DEBIT", accountType: "CASH", amountINR: round4(gross - totalCharges), totalCharges: totalCharges},
		}
	}

	const insertQuery = `
		INSERT INTO ledger (
			user_id, stock_id, qty, price, amount_inr,
			order_id, order_side, order_status,
			entry_type, account_type,
			brokerage, stt, gst, other_charges, total_charges,
			user_reward_id, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, NOW(), NOW())
	`

	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, insertQuery,
			userID, stockID, r.qty, price, r.amountINR,
			orderID, orderSide, orderStatus,
			r.entryType, r.accountType,
			r.brokerage, r.stt, r.gst, r.otherCharges, r.totalCharges,
			userRewardID,
		); err != nil {
			return err
		}
	}

	return nil
}

func upsertPosition(ctx context.Context, tx *sql.Tx, userID, stockID, orderSide string, qty, price float64) error {
	if orderSide == "BUY" {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO positions (user_id, stock_id, trade_date, buy_qty, sell_qty, buy_avg_price, sell_avg_price, created_at, updated_at)
			VALUES ($1, $2, CURRENT_DATE, $3, 0, $4, 0, NOW(), NOW())
			ON CONFLICT (user_id, stock_id)
			DO UPDATE SET
				buy_avg_price = CASE
					WHEN positions.buy_qty + EXCLUDED.buy_qty > 0
					THEN ((positions.buy_qty * positions.buy_avg_price) + (EXCLUDED.buy_qty * EXCLUDED.buy_avg_price)) / (positions.buy_qty + EXCLUDED.buy_qty)
					ELSE 0
				END,
				buy_qty = positions.buy_qty + EXCLUDED.buy_qty,
				trade_date = CURRENT_DATE,
				updated_at = NOW()
		`, userID, stockID, qty, price)
		return err
	}

	return processSellSquareOff(ctx, tx, userID, stockID, qty, price)
}

func processSellSquareOff(ctx context.Context, tx *sql.Tx, userID, stockID string, qty, price float64) error {
	remaining := qty

	// Step A: fetch & lock existing position and square off any open long position first.
	var (
		hasPos     bool
		posBuyQty  float64
		posSellQty float64
		posSellAvg float64
	)
	err := tx.QueryRowContext(ctx, `
		SELECT buy_qty, sell_qty, sell_avg_price
		FROM positions
		WHERE user_id = $1 AND stock_id = $2
		FOR UPDATE
	`, userID, stockID).Scan(&posBuyQty, &posSellQty, &posSellAvg)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	hasPos = err == nil

	var squaredFromPos float64
	if hasPos {
		netLongPos := posBuyQty - posSellQty
		if netLongPos > 0 {
			squaredFromPos = math.Min(netLongPos, remaining)
			remaining -= squaredFromPos
		}
	}

	// Step B: if quantity still remains, square off from holdings.
	var squaredFromHolding float64
	if remaining > 0 {
		var holdingQty float64
		err := tx.QueryRowContext(ctx, `
			SELECT qty
			FROM holdings
			WHERE user_id = $1 AND stock_id = $2
			FOR UPDATE
		`, userID, stockID).Scan(&holdingQty)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if err == nil && holdingQty > 0 {
			squaredFromHolding = math.Min(holdingQty, remaining)
			newHoldingQty := holdingQty - squaredFromHolding
			if _, err := tx.ExecContext(ctx, `
				UPDATE holdings
				SET qty = $1, updated_at = NOW()
				WHERE user_id = $2 AND stock_id = $3
			`, newHoldingQty, userID, stockID); err != nil {
				return err
			}
			remaining -= squaredFromHolding
		}
	}

	// Step C: any quantity squared off from positions plus any still-remaining short qty
	// is recorded against positions (creating a negative net position when sell_qty > buy_qty).
	totalPosSellDelta := squaredFromPos + remaining
	if totalPosSellDelta <= 0 {
		logrus.WithFields(logrus.Fields{
			"user_id":              userID,
			"stock_id":             stockID,
			"squared_from_pos":     squaredFromPos,
			"squared_from_holding": squaredFromHolding,
			"short_qty":            remaining,
		}).Info("processSellSquareOff: sell squared off from holdings")
		return nil
	}

	if hasPos {
		newSellQty := posSellQty + totalPosSellDelta
		newSellAvg := ((posSellQty * posSellAvg) + (totalPosSellDelta * price)) / newSellQty
		if _, err := tx.ExecContext(ctx, `
			UPDATE positions
			SET sell_qty = $1,
			    sell_avg_price = $2,
			    trade_date = CURRENT_DATE,
			    updated_at = NOW()
			WHERE user_id = $3 AND stock_id = $4
		`, newSellQty, newSellAvg, userID, stockID); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO positions (user_id, stock_id, trade_date, buy_qty, sell_qty, buy_avg_price, sell_avg_price, created_at, updated_at)
			VALUES ($1, $2, CURRENT_DATE, 0, $3, 0, $4, NOW(), NOW())
		`, userID, stockID, totalPosSellDelta, price); err != nil {
			return err
		}
	}

	logrus.WithFields(logrus.Fields{
		"user_id":              userID,
		"stock_id":             stockID,
		"squared_from_pos":     squaredFromPos,
		"squared_from_holding": squaredFromHolding,
		"short_qty":            remaining,
	}).Info("processSellSquareOff: sell order applied")
	return nil
}
