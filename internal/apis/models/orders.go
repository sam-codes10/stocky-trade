package models

type OrderDetails struct {
	OmsId    string `json:"oms_id"`
	UserId   string `json:"user_id"`
	StockId  string `json:"stock_id"`
	Quantity float64 `json:"quantity"`
	OrderSide string `json:"order_side"`
}
