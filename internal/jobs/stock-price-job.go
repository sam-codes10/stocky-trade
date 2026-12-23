package jobs

import (
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"stocky-trade/resources"
	"time"

	"github.com/sirupsen/logrus"
)

const stocksFilePath = "internal/jobs/stocks.json"

type stockEntry struct {
	Symbol string `json:"symbol"`
}

// StartStockPriceJob runs StockPriceJob periodically until ctx is cancelled.
func StartStockPriceJob(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	logrus.WithField("interval", interval.String()).Info("StockPriceJob scheduler started")
	for {
		select {
		case <-ctx.Done():
			logrus.Info("StockPriceJob scheduler stopping (context cancelled)")
			return
		case <-ticker.C:
			StockPriceJob()
		}
	}
}

func StockPriceJob() {
	if resources.Db == nil {
		logrus.Error("StockPriceJob: database connection is not initialized")
		return
	}

	raw, err := os.ReadFile(stocksFilePath)
	if err != nil {
		logrus.WithError(err).WithField("path", stocksFilePath).Error("StockPriceJob: failed to read stocks file")
		return
	}

	var stocks []stockEntry
	if err := json.Unmarshal(raw, &stocks); err != nil {
		logrus.WithError(err).Error("StockPriceJob: failed to parse stocks JSON")
		return
	}

	const upsertQuery = `
		INSERT INTO stocks_price (symbol, price)
		VALUES ($1, $2)
		ON CONFLICT (symbol)
		DO UPDATE SET
			price = EXCLUDED.price,
			updated_at = CURRENT_TIMESTAMP
	`

	for _, stock := range stocks {
		if stock.Symbol == "" {
			logrus.Warn("StockPriceJob: skipping entry with empty symbol")
			continue
		}

		price, err := fetchStockPrice(stock.Symbol)
		if err != nil {
			logrus.WithError(err).WithField("symbol", stock.Symbol).Error("StockPriceJob: failed to fetch stock price")
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err = resources.Db.ExecContext(ctx, upsertQuery, stock.Symbol, price)
		cancel()
		if err != nil {
			logrus.WithError(err).WithField("symbol", stock.Symbol).Error("StockPriceJob: failed to upsert stock price")
			continue
		}

		logrus.WithFields(logrus.Fields{
			"symbol": stock.Symbol,
			"price":  price,
		}).Info("StockPriceJob: upserted stock price")
	}
}

func fetchStockPrice(symbol string) (float64, error) {
	price := 100.00 + rand.Float64()*(500.00-100.00)
	logrus.Info("stock: ", symbol, " price: ", price)
	return math.Round(price*100) / 100, nil
}
