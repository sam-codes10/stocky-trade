CREATE TABLE IF NOT EXISTS positions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    stock_id UUID NOT NULL REFERENCES stocks_price(id),
    trade_date DATE NOT NULL,
    buy_qty NUMERIC(18,6) NOT NULL DEFAULT 0,
    sell_qty NUMERIC(18,6) NOT NULL DEFAULT 0,
    buy_avg_price NUMERIC(18,4) NOT NULL DEFAULT 0,
    sell_avg_price NUMERIC(18,4) NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (user_id, stock_id)
);

CREATE INDEX idx_positions_user_id ON positions(user_id);