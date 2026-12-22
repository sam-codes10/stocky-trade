DO $$ BEGIN IF NOT EXISTS (
    SELECT 1
    FROM pg_type
    WHERE typname = 'order_side'
) THEN CREATE TYPE order_side AS ENUM ('BUY', 'SELL');
END IF;
IF NOT EXISTS (
    SELECT 1
    FROM pg_type
    WHERE typname = 'order_status'
) THEN CREATE TYPE order_status AS ENUM ('PENDING', 'ACCEPTED', 'COMPLETED', 'CANCELLED');
END IF;
END $$;

CREATE TABLE IF NOT EXISTS order_details (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    stock_id UUID NOT NULL REFERENCES stocks_price(id),
    qty NUMERIC(18, 6) NOT NULL,
    price NUMERIC(18, 4) NOT NULL,
    execution_id UUID,
    order_side order_side NOT NULL,
    order_status order_status NOT NULL,
    user_reward_id UUID REFERENCES user_rewards(id),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_order_details_user_id ON order_details(user_id);