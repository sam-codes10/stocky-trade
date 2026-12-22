package models

import "time"

type RewardDecisionItem struct {
	ID     string `json:"id" binding:"required,uuid"`
	Action string `json:"action" binding:"required,oneof=approve reject"`
}

type RewardDecisionRequest struct {
	Decisions []RewardDecisionItem `json:"decisions" binding:"required,min=1,dive"`
}

type RewardDecisionResult struct {
	Approved    []string `json:"approved"`
	Rejected    []string `json:"rejected"`
	Skipped     []string `json:"skipped"`
	QueueFailed []string `json:"queue_failed,omitempty"`
}

type AdminRewardRequestItem struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	UserEmail      string    `json:"user_email"`
	RewardRuleID   string    `json:"reward_rule_id"`
	RewardName     string    `json:"reward_name"`
	Symbol         string    `json:"symbol"`
	RewardQuantity float64   `json:"reward_quantity"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type TodayStockReward struct {
	UserRewardID string    `json:"user_reward_id"`
	RewardName   string    `json:"reward_name"`
	StockID      string    `json:"stock_id"`
	Symbol       string    `json:"symbol"`
	Quantity     float64   `json:"quantity"`
	CurrentPrice float64   `json:"current_price"`
	INRValue     float64   `json:"inr_value"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

type HistoricalINRValue struct {
	Date     string  `json:"date"`
	INRValue float64 `json:"inr_value"`
}

type TodaySymbolRewardSummary struct {
	Symbol      string  `json:"symbol"`
	TotalShares float64 `json:"total_shares"`
}

type UserStatsRes struct {
	TodayRewardsBySymbol []TodaySymbolRewardSummary `json:"today_rewards_by_symbol"`
	PortfolioValueINR    float64                    `json:"portfolio_value_inr"`
}

type LedgerEntry struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	UserEmail    string    `json:"user_email"`
	StockID      string    `json:"stock_id"`
	Symbol       string    `json:"symbol"`
	OrderID      string    `json:"order_id"`
	OrderSide    string    `json:"order_side"`
	OrderStatus  string    `json:"order_status"`
	EntryType    string    `json:"entry_type"`
	AccountType  string    `json:"account_type"`
	Quantity     float64   `json:"qty"`
	Price        float64   `json:"price"`
	AmountINR    float64   `json:"amount_inr"`
	Brokerage    float64   `json:"brokerage"`
	STT          float64   `json:"stt"`
	GST          float64   `json:"gst"`
	OtherCharges float64   `json:"other_charges"`
	TotalCharges float64   `json:"total_charges"`
	UserRewardID *string   `json:"user_reward_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type LedgerSummary struct {
	TotalDebitINR        float64 `json:"total_debit_inr"`
	TotalCreditINR       float64 `json:"total_credit_inr"`
	TotalBrokerageINR    float64 `json:"total_brokerage_inr"`
	TotalSTTINR          float64 `json:"total_stt_inr"`
	TotalGSTINR          float64 `json:"total_gst_inr"`
	TotalOtherChargesINR float64 `json:"total_other_charges_inr"`
	TotalChargesINR      float64 `json:"total_charges_inr"`
	IsBalanced           bool    `json:"is_balanced"`
}

type LedgerRes struct {
	Entries []LedgerEntry `json:"entries"`
	Summary LedgerSummary `json:"summary"`
}
