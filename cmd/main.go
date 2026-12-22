package main

import (
	"stocky-trade/internal/apis"
	"stocky-trade/resources"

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

	server := apis.InitRouters(resources.Db, *resources.Rdb)
	logrus.Info("Server starting on :8080 (Swagger UI: http://localhost:8080/swagger/index.html)")
	if err := server.Run(":8080"); err != nil {
		logrus.Fatal(err)
	}
}