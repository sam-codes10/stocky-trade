package services

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"stocky-trade/internal/apis/apihelpers"
	"stocky-trade/internal/apis/models"
	"strings"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

var validLedgerEntryTypes = map[string]bool{
	"DEBIT":  true,
	"CREDIT": true,
}

var validLedgerAccountTypes = map[string]bool{
	"STOCK":     true,
	"CASH":      true,
	"BROKERAGE": true,
	"STT":       true,
	"GST":       true,
	"OTHER_FEE": true,
}

type LedgerFilters struct {
	UserID      string
	OrderID     string
	EntryType   string
	AccountType string
}

func (s *Service) GetLedger(ctx context.Context, filters LedgerFilters) (int, apihelpers.ApiRes) {
	filters.UserID = strings.TrimSpace(filters.UserID)
	filters.OrderID = strings.TrimSpace(filters.OrderID)
	filters.EntryType = strings.ToUpper(strings.TrimSpace(filters.EntryType))
	filters.AccountType = strings.ToUpper(strings.TrimSpace(filters.AccountType))

	if filters.UserID != "" {
		if err := uuid.Validate(filters.UserID); err != nil {
			return http.StatusBadRequest, apihelpers.ApiRes{Status: false, Message: "invalid user_id filter", Data: nil}
		}
	}
	if filters.OrderID != "" {
		if err := uuid.Validate(filters.OrderID); err != nil {
			return http.StatusBadRequest, apihelpers.ApiRes{Status: false, Message: "invalid order_id filter", Data: nil}
		}
	}
	if filters.EntryType != "" && !validLedgerEntryTypes[filters.EntryType] {
		return http.StatusBadRequest, apihelpers.ApiRes{Status: false, Message: "invalid entry_type filter (allowed: DEBIT, CREDIT)", Data: nil}
	}
	if filters.AccountType != "" && !validLedgerAccountTypes[filters.AccountType] {
		return http.StatusBadRequest, apihelpers.ApiRes{Status: false, Message: "invalid account_type filter (allowed: STOCK, CASH, BROKERAGE, STT, GST, OTHER_FEE)", Data: nil}
	}

	if s == nil || s.DB == nil {
		logrus.Error("GetLedger: database connection is not initialized")
		return apihelpers.SendInternalServerError("database connection is not initialized")
	}

	conditions := []string{}
	args := []interface{}{}
	addCond := func(clause string, val interface{}) {
		args = append(args, val)
		conditions = append(conditions, fmt.Sprintf(clause, len(args)))
	}

	if filters.UserID != "" {
		addCond("l.user_id = $%d", filters.UserID)
	}
	if filters.OrderID != "" {
		addCond("l.order_id = $%d", filters.OrderID)
	}
	if filters.EntryType != "" {
		addCond("l.entry_type = $%d", filters.EntryType)
	}
	if filters.AccountType != "" {
		addCond("l.account_type = $%d", filters.AccountType)
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	query := `
		SELECT l.id, l.user_id, u.email, l.stock_id, sp.symbol, l.order_id,
		       l.order_side, l.order_status, l.entry_type, l.account_type,
		       l.qty, l.price, l.amount_inr,
		       l.brokerage, l.stt, l.gst, l.other_charges, l.total_charges,
		       l.user_reward_id, l.created_at
		FROM ledger l
		JOIN users u ON u.id = l.user_id
		JOIN stocks_price sp ON sp.id = l.stock_id
		` + whereClause + `
		ORDER BY l.created_at DESC, l.order_id, l.entry_type
	`

	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		logrus.WithError(err).Error("GetLedger: failed to query ledger")
		return apihelpers.SendInternalServerError("failed to fetch ledger entries")
	}
	defer rows.Close()

	entries := []models.LedgerEntry{}
	var summary models.LedgerSummary

	for rows.Next() {
		var e models.LedgerEntry
		var rewardID sql.NullString
		if err := rows.Scan(
			&e.ID, &e.UserID, &e.UserEmail, &e.StockID, &e.Symbol, &e.OrderID,
			&e.OrderSide, &e.OrderStatus, &e.EntryType, &e.AccountType,
			&e.Quantity, &e.Price, &e.AmountINR,
			&e.Brokerage, &e.STT, &e.GST, &e.OtherCharges, &e.TotalCharges,
			&rewardID, &e.CreatedAt,
		); err != nil {
			logrus.WithError(err).Error("GetLedger: failed to scan ledger row")
			return apihelpers.SendInternalServerError("failed to fetch ledger entries")
		}
		if rewardID.Valid {
			val := rewardID.String
			e.UserRewardID = &val
		}

		if e.EntryType == "DEBIT" {
			summary.TotalDebitINR += e.AmountINR
		} else if e.EntryType == "CREDIT" {
			summary.TotalCreditINR += e.AmountINR
		}
		summary.TotalBrokerageINR += e.Brokerage
		summary.TotalSTTINR += e.STT
		summary.TotalGSTINR += e.GST
		summary.TotalOtherChargesINR += e.OtherCharges
		summary.TotalChargesINR += e.TotalCharges

		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		logrus.WithError(err).Error("GetLedger: row iteration error")
		return apihelpers.SendInternalServerError("failed to fetch ledger entries")
	}

	round4 := func(v float64) float64 {
		return math.Round(v*10000) / 10000
	}
	summary.TotalDebitINR = round4(summary.TotalDebitINR)
	summary.TotalCreditINR = round4(summary.TotalCreditINR)
	summary.TotalBrokerageINR = round4(summary.TotalBrokerageINR)
	summary.TotalSTTINR = round4(summary.TotalSTTINR)
	summary.TotalGSTINR = round4(summary.TotalGSTINR)
	summary.TotalOtherChargesINR = round4(summary.TotalOtherChargesINR)
	summary.TotalChargesINR = round4(summary.TotalChargesINR)
	summary.IsBalanced = math.Abs(summary.TotalDebitINR-summary.TotalCreditINR) < 0.0001

	return http.StatusOK, apihelpers.ApiRes{
		Status:  true,
		Message: "success",
		Data: models.LedgerRes{
			Entries: entries,
			Summary: summary,
		},
	}
}
