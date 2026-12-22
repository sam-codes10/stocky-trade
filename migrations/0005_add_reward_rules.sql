CREATE TABLE IF NOT EXISTS reward_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reward_name VARCHAR(255) NOT NULL,
    description TEXT,
    reward_stock_id UUID NOT NULL REFERENCES stocks_price(id),
    reward_quantity NUMERIC(18, 6) NOT NULL,
    is_active BOOLEAN DEFAULT TRUE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_reward_rules_reward_name ON reward_rules(reward_name);