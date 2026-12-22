package apis

import (
	"stocky-trade/external/webhooks"
	"stocky-trade/internal/apis/models"
	"time"

	"github.com/google/uuid"
)

// dummy api from exchange which accepts order and returns execution_id
func AcceptOrderRequest(order_details models.OrderDetails) string {
	execution_id := uuid.New().String()
	time.Sleep(2 * time.Second)
	go webhooks.ProvideOrderStatus(execution_id, order_details.OmsId)
	return execution_id
}
