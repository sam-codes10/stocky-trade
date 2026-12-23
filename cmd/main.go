package main

import (
	"context"
	"stocky-trade/internal/apis"
	"stocky-trade/internal/jobs"
	"stocky-trade/internal/worker"
	"stocky-trade/resources"
	"time"

	"github.com/sirupsen/logrus"
)

// @title           Stocky Trade API
// @version         1.0
// @description     Authentication and trading API for Stocky Trade.
// @host            localhost:8080
// @BasePath        /
// @schemes         http
func main() {
	err := resources.InitConnection()
	if err != nil {
		logrus.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	go jobs.StartStockPriceJob(ctx, time.Hour)

	orderUpdatePool := worker.NewOrderUpdateWorkerPool(resources.Db, 8)
	orderUpdatePool.Start(ctx)

	rewardPool := worker.NewRewardWorkerPool(resources.Db, 8, 100)
	rewardPool.Start(ctx)

	defer func() {
		cancel()
		rewardPool.Stop()
		orderUpdatePool.Stop()
	}()

	server := apis.InitRouters(resources.Db, rewardPool)
	logrus.Info("Server starting on :8080 (Swagger UI: http://localhost:8080/swagger/index.html)")
	if err := server.Run(":8080"); err != nil {
		logrus.Fatal(err)
	}
}
