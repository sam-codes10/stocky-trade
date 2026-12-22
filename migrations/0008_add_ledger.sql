DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'order_side') THEN
        CREATE TYPE order_side AS ENUM ('BUY', 'SELL');
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'order_status') THEN
        CREATE TYPE order_status AS ENUM ('PENDING', 'ACCEPTED', 'COMPLETED', 'CANCELLED');
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'ledger_entry_type') THEN
        CREATE TYPE ledger_entry_type AS ENUM ('DEBIT', 'CREDIT');
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'ledger_account_type') THEN
        CREATE TYPE ledger_account_type AS ENUM ('STOCK', 'CASH', 'BROKERAGE', 'STT', 'GST', 'OTHER_FEE');
    END IF;
END
$$;

CREATE TABLE IF NOT EXISTS ledger (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    stock_id UUID NOT NULL REFERENCES stocks_price(id),
    qty NUMERIC(18,6) NOT NULL DEFAULT 0,
    price NUMERIC(18,4) NOT NULL DEFAULT 0,
    amount_inr NUMERIC(18,4) NOT NULL DEFAULT 0,
    order_id UUID NOT NULL,
    order_side order_side NOT NULL,
    order_status order_status NOT NULL,
    entry_type ledger_entry_type NOT NULL,
    account_type ledger_account_type NOT NULL,
    brokerage NUMERIC(18,4) NOT NULL DEFAULT 0,
    stt NUMERIC(18,4) NOT NULL DEFAULT 0,
    gst NUMERIC(18,4) NOT NULL DEFAULT 0,
    other_charges NUMERIC(18,4) NOT NULL DEFAULT 0,
    total_charges NUMERIC(18,4) NOT NULL DEFAULT 0,
    user_reward_id UUID REFERENCES user_rewards(id),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_ledger_order_id ON ledger(order_id);
CREATE INDEX IF NOT EXISTS idx_ledger_user_id ON ledger(user_id);
CREATE INDEX IF NOT EXISTS idx_ledger_account_type ON ledger(account_type);
