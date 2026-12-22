package apis

import (
	"database/sql"
	_ "stocky-trade/docs"
	"stocky-trade/internal/apis/controllers"
	"stocky-trade/internal/apis/middleware"
	"stocky-trade/internal/worker"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

func requestLogger() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		start := time.Now()
		ctx.Next()

		logrus.WithFields(logrus.Fields{
			"method":     ctx.Request.Method,
			"path":       ctx.Request.URL.Path,
			"status":     ctx.Writer.Status(),
			"latency_ms": time.Since(start).Milliseconds(),
			"client_ip":  ctx.ClientIP(),
		}).Info("HTTP request")
	}
}

func InitRouters(db *sql.DB, redisClient redis.Client, rewardPool *worker.RewardWorkerPool) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), requestLogger())

	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	dependecies := controllers.Dependecies{
		DB:          db,
		RedisClient: &redisClient,
		RewardPool:  rewardPool,
	}

	controllers := controllers.NewController(&dependecies)

	authRoutes := r.Group("/auth")
	{
		authRoutes.POST("/client-signup", controllers.ClientSignup)
		authRoutes.POST("/admin-signup", controllers.AdminSignup)
		authRoutes.POST("/user-login", controllers.UserLogin)
	}

	userRoutes := r.Group("/user")
	userRoutes.Use(middleware.UserAuthMiddleware())
	{
		userRoutes.GET("/stock-details", controllers.GetStockDetails)
		userRoutes.GET("/today-stocks/:userId", controllers.GetTodayStocks)
		userRoutes.GET("/historical-inr/:userId", controllers.GetHistoricalINR)
		userRoutes.GET("/stats/:userId", controllers.GetUserStats)
		userRoutes.GET("/portfolio/:userId", controllers.GetPortfolio)
		userRoutes.POST("/order", controllers.PlaceOrder)
	}

	adminRoutes := r.Group("/admin")
	adminRoutes.Use(middleware.AdminAuthMiddleware())
	{
		adminRoutes.GET("/reward", controllers.GetRewardRequests)
		adminRoutes.POST("/reward", controllers.ApproveOrRejectRewardRequests)
		adminRoutes.GET("/ledger", controllers.GetLedger)
	}

	return r
}
