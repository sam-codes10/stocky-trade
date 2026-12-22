package migrations

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"os"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"
)

func SeedData(db *sql.DB) error {
	ctx := context.Background()

	if err := seedUsers(ctx, db); err != nil {
		return err
	}
	if err := seedStocksPrice(ctx, db); err != nil {
		return err
	}
	if err := seedPositions(ctx, db); err != nil {
		return err
	}
	if err := seedHoldings(ctx, db); err != nil {
		return err
	}
	if err := seedRewardRules(ctx, db); err != nil {
		return err
	}

	return nil
}

func hashPassword(password, key string) (string, error) {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(password))
	peppered := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	hashed, err := bcrypt.GenerateFromPassword([]byte(peppered), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return string(hashed), nil
}

func seedUsers(ctx context.Context, db *sql.DB) error {
	_ = godotenv.Load()

	hashKey := os.Getenv("PASSWORD_HASH_KEY")
	if hashKey == "" {
		return fmt.Errorf("missing required environment variable: PASSWORD_HASH_KEY")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Only one admin user is allowed.
	var adminExists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE role = 'admin')").Scan(&adminExists); err != nil {
		return fmt.Errorf("error checking admin user: %w", err)
	}

	if !adminExists {
		adminHash, err := hashPassword("admin123", hashKey)
		if err != nil {
			return fmt.Errorf("error hashing admin password: %w", err)
		}

		adminID := uuid.New().String()
		_, err = tx.ExecContext(ctx, `
			INSERT INTO users(id, email, password, role, created_at, updated_at)
			VALUES($1, $2, $3, 'admin', NOW(), NOW())
		`, adminID, "admin@stocky.local", adminHash)
		if err != nil {
			return fmt.Errorf("error inserting admin user: %w", err)
		}
		logrus.Info("Seeded admin user")
	}

	clients := []struct {
		email    string
		password string
	}{
		{email: "client1@stocky.local", password: "client1"},
		{email: "client2@stocky.local", password: "client2"},
		{email: "client3@stocky.local", password: "client3"},
		{email: "client4@stocky.local", password: "client4"},
	}

	for _, client := range clients {
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)", client.email).Scan(&exists); err != nil {
			return fmt.Errorf("error checking client user %s: %w", client.email, err)
		}
		if exists {
			continue
		}

		clientHash, err := hashPassword(client.password, hashKey)
		if err != nil {
			return fmt.Errorf("error hashing password for %s: %w", client.email, err)
		}

		clientID := uuid.New().String()
		_, err = tx.ExecContext(ctx, `
			INSERT INTO users(id, email, password, role, created_at, updated_at)
			VALUES($1, $2, $3, 'client', NOW(), NOW())
			ON CONFLICT (email) DO NOTHING
		`, clientID, client.email, clientHash)
		if err != nil {
			return fmt.Errorf("error inserting client user %s: %w", client.email, err)
		}
		logrus.Infof("Seeded client user %s", client.email)
	}

	return tx.Commit()
}

func seedStocksPrice(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	stocks := []struct {
		symbol         string
		price          float64
		yesterdayPrice float64
	}{
		{symbol: "INFY", price: 250.00, yesterdayPrice: 245.00},
		{symbol: "TCS", price: 350.00, yesterdayPrice: 342.00},
		{symbol: "RELIANCE", price: 420.00, yesterdayPrice: 415.00},
		{symbol: "SBIN", price: 180.00, yesterdayPrice: 176.00},
	}

	for _, stock := range stocks {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO stocks_price (id, symbol, price, yesterday_price, created_at, updated_at)
			VALUES ($1, $2, $3, $4, NOW(), NOW())
			ON CONFLICT (symbol) DO NOTHING
		`, uuid.New().String(), stock.symbol, stock.price, stock.yesterdayPrice)
		if err != nil {
			return fmt.Errorf("error seeding stock %s: %w", stock.symbol, err)
		}
		if rows, _ := res.RowsAffected(); rows > 0 {
			logrus.Infof("Seeded stock price %s", stock.symbol)
		}
	}

	return tx.Commit()
}

func seedPositions(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	positions := []struct {
		email        string
		symbol       string
		buyQty       float64
		sellQty      float64
		buyAvgPrice  float64
		sellAvgPrice float64
	}{
		{email: "client1@stocky.local", symbol: "INFY", buyQty: 10, sellQty: 2, buyAvgPrice: 245.50, sellAvgPrice: 255.00},
		{email: "client1@stocky.local", symbol: "TCS", buyQty: 5, sellQty: 0, buyAvgPrice: 340.00, sellAvgPrice: 0},
		{email: "client2@stocky.local", symbol: "RELIANCE", buyQty: 8, sellQty: 3, buyAvgPrice: 410.00, sellAvgPrice: 425.00},
		{email: "client3@stocky.local", symbol: "SBIN", buyQty: 15, sellQty: 0, buyAvgPrice: 175.00, sellAvgPrice: 0},
		{email: "client4@stocky.local", symbol: "INFY", buyQty: 6, sellQty: 1, buyAvgPrice: 248.00, sellAvgPrice: 252.00},
	}

	for _, pos := range positions {
		userID, err := lookupUserID(ctx, tx, pos.email)
		if err != nil {
			return fmt.Errorf("error looking up user %s for position: %w", pos.email, err)
		}
		stockID, err := lookupStockID(ctx, tx, pos.symbol)
		if err != nil {
			return fmt.Errorf("error looking up stock %s for position: %w", pos.symbol, err)
		}

		res, err := tx.ExecContext(ctx, `
			INSERT INTO positions (id, user_id, stock_id, trade_date, buy_qty, sell_qty, buy_avg_price, sell_avg_price, created_at, updated_at)
			VALUES ($1, $2, $3, CURRENT_DATE, $4, $5, $6, $7, NOW(), NOW())
			ON CONFLICT (user_id, stock_id) DO NOTHING
		`, uuid.New().String(), userID, stockID, pos.buyQty, pos.sellQty, pos.buyAvgPrice, pos.sellAvgPrice)
		if err != nil {
			return fmt.Errorf("error seeding position for %s (%s): %w", pos.email, pos.symbol, err)
		}
		if rows, _ := res.RowsAffected(); rows > 0 {
			logrus.Infof("Seeded position %s - %s", pos.email, pos.symbol)
		}
	}

	return tx.Commit()
}

func seedHoldings(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	holdings := []struct {
		email    string
		symbol   string
		qty      float64
		avgPrice float64
	}{
		{email: "client1@stocky.local", symbol: "INFY", qty: 8, avgPrice: 245.50},
		{email: "client1@stocky.local", symbol: "TCS", qty: 5, avgPrice: 340.00},
		{email: "client2@stocky.local", symbol: "RELIANCE", qty: 5, avgPrice: 410.00},
		{email: "client3@stocky.local", symbol: "SBIN", qty: 15, avgPrice: 175.00},
		{email: "client4@stocky.local", symbol: "INFY", qty: 5, avgPrice: 248.00},
	}

	for _, h := range holdings {
		userID, err := lookupUserID(ctx, tx, h.email)
		if err != nil {
			return fmt.Errorf("error looking up user %s for holding: %w", h.email, err)
		}
		stockID, err := lookupStockID(ctx, tx, h.symbol)
		if err != nil {
			return fmt.Errorf("error looking up stock %s for holding: %w", h.symbol, err)
		}

		res, err := tx.ExecContext(ctx, `
			INSERT INTO holdings (id, user_id, stock_id, qty, avg_price, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
			ON CONFLICT (user_id, stock_id) DO NOTHING
		`, uuid.New().String(), userID, stockID, h.qty, h.avgPrice)
		if err != nil {
			return fmt.Errorf("error seeding holding for %s (%s): %w", h.email, h.symbol, err)
		}
		if rows, _ := res.RowsAffected(); rows > 0 {
			logrus.Infof("Seeded holding %s - %s", h.email, h.symbol)
		}
	}

	return tx.Commit()
}

func seedRewardRules(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	rules := []struct {
		name        string
		description string
		symbol      string
		quantity    float64
	}{
		{name: "welcome", description: "onboarding event", symbol: "INFY", quantity: 2},
		{name: "5 orders", description: "trading milestone of 5", symbol: "TCS", quantity: 3},
		{name: "10 orders", description: "trading milestone of 10", symbol: "RELIANCE", quantity: 5},
	}

	for _, rule := range rules {
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM reward_rules WHERE reward_name = $1)", rule.name).Scan(&exists); err != nil {
			return fmt.Errorf("error checking reward rule %s: %w", rule.name, err)
		}
		if exists {
			continue
		}

		stockID, err := lookupStockID(ctx, tx, rule.symbol)
		if err != nil {
			return fmt.Errorf("error looking up stock %s for reward rule %s: %w", rule.symbol, rule.name, err)
		}

		_, err = tx.ExecContext(ctx, `
			INSERT INTO reward_rules (id, reward_name, description, reward_stock_id, reward_quantity, is_active, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, TRUE, NOW(), NOW())
		`, uuid.New().String(), rule.name, rule.description, stockID, rule.quantity)
		if err != nil {
			return fmt.Errorf("error seeding reward rule %s: %w", rule.name, err)
		}
		logrus.Infof("Seeded reward rule %s", rule.name)
	}

	return tx.Commit()
}

func lookupUserID(ctx context.Context, tx *sql.Tx, email string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE email = $1", email).Scan(&id)
	return id, err
}

func lookupStockID(ctx context.Context, tx *sql.Tx, symbol string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM stocks_price WHERE symbol = $1", symbol).Scan(&id)
	return id, err
}
