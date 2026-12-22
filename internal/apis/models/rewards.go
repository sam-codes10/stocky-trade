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
