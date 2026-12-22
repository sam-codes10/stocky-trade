package webhooks

// import "time"

// dummy api from exchange which accepts order and returns execution_id
func AcceptOrderUpdates() string {
	execution_id := ""
	go provideOrderStatus(execution_id)
	return execution_id
}

func provideOrderStatus(execution_id string)  {
	// order_status := "PENDING"
	// // dummy check for status
	// order_status = "COMPLETED"
	
}
