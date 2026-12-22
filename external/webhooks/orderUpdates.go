package webhooks

import "time"

type OrderUpdateJob struct {
	ExecutionID string
	OmsID       string
	OrderStatus string
}

var OrderUpdatesChan = make(chan OrderUpdateJob, 100)

func ProvideOrderStatus(execution_id, oms_id string) {
	order_status := "COMPLETED"
	time.Sleep(2 * time.Second)

	OrderUpdatesChan <- OrderUpdateJob{
		ExecutionID: execution_id,
		OmsID:       oms_id,
		OrderStatus: order_status,
	}
}
