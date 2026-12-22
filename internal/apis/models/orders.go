package models

import "time"

type OrderDetails struct {
	OmsId     string  `json:"oms_id"`
	UserId    string  `json:"user_id"`
	StockId   string  `json:"stock_id"`
	Quantity  float64 `json:"quantity"`
	OrderSide string  `json:"order_side"`
}

type PlaceOrderRequest struct {
	StockID   string  `json:"stock_id" binding:"required,uuid"`
	Quantity  float64 `json:"quantity" binding:"required,gt=0"`
	OrderSide string  `json:"order_side" binding:"required,oneof=BUY SELL"`
}

type PlaceOrderRes struct {
	OrderID     string  `json:"order_id"`
	ExecutionID string  `json:"execution_id"`
	UserID      string  `json:"user_id"`
	StockID     string  `json:"stock_id"`
	Symbol      string  `json:"symbol"`
	Quantity    float64 `json:"quantity"`
	Price       float64 `json:"price"`
	OrderSide   string  `json:"order_side"`
	OrderStatus string  `json:"order_status"`
}

type PortfolioHolding struct {
	StockID         string  `json:"stock_id"`
	Symbol          string  `json:"symbol"`
	Quantity        float64 `json:"quantity"`
	AvgPrice        float64 `json:"avg_price"`
	CurrentPrice    float64 `json:"current_price"`
	CurrentValueINR float64 `json:"current_value_inr"`
}

type PortfolioRes struct {
	Holdings      []PortfolioHolding `json:"holdings"`
	TotalValueINR float64            `json:"total_value_inr"`
}

type StockDetails struct {
	ID             string    `json:"id"`
	Symbol         string    `json:"symbol"`
	Price          float64   `json:"price"`
	YesterdayPrice float64   `json:"yesterday_price"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
