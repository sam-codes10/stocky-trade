package webhooks

import "time"

type OrderCharges struct {
	Brokerage    float64
	STT          float64
	GST          float64
	OtherCharges float64
	TotalCharges float64
}

type OrderUpdateJob struct {
	ExecutionID string
	OmsID       string
	OrderStatus string
	Charges     OrderCharges
}

var OrderUpdatesChan = make(chan OrderUpdateJob, 100)

func ProvideOrderStatus(execution_id, oms_id string) {
	order_status := "COMPLETED"
	time.Sleep(2 * time.Second)

	// Dummy internal exchange charges (tracked only in the ledger table).
	charges := OrderCharges{
		Brokerage:    20.00,
		STT:          5.50,
		GST:          3.60, // 18% GST on brokerage
		OtherCharges: 1.25,
	}
	charges.TotalCharges = charges.Brokerage + charges.STT + charges.GST + charges.OtherCharges

	OrderUpdatesChan <- OrderUpdateJob{
		ExecutionID: execution_id,
		OmsID:       oms_id,
		OrderStatus: order_status,
		Charges:     charges,
	}
}
