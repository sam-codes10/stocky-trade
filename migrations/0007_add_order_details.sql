CREATE TABLE IF NOT EXISTS order_details (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    stock_id UUID NOT NULL REFERENCES stocks_price(id),
    qty NUMERIC(18,6) NOT NULL,
    price NUMERIC(18,4) NOT NULL,
    execution_id UUID NOT NULL,
    order_side ENUM('BUY','SELL') NOT NULL,
    order_status ENUM('PENDING','EXECUTED','CANCELLED') NOT NULL,
    user_reward_id UUID REFERENCES user_rewards(id),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_order_details_user_id ON order_details(user_id);