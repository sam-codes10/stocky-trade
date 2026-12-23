# Stocky Trade

Stocky Trade is a Golang (`gin` + `logrus` + PostgreSQL) backend that awards fractional shares of Indian stocks (`INFY`, `TCS`, `RELIANCE`, `SBIN`) as event-driven incentives for onboarding and trading milestones. Reward requests are raised automatically in the background when a client signs up (`welcome`) or completes qualifying orders (`5 orders`, `10 orders`). An admin reviews `PENDING` requests and chooses which to approve or reject; approved requests are pushed into a buffered channel and processed concurrently by a **reward worker pool** (`8` workers). The worker creates a `PENDING` order and calls a dummy exchange API that responds asynchronously via a **dummy webhook** with execution status and internal exchange charges. A second **order-update worker pool** (`8` workers) consumes webhook updates from a channel to finalize orders, update `positions`/`holdings` and `user_rewards`, post balanced **double-entry `ledger` entries** (including internal brokerage, STT, GST, and regulatory fees), and re-check order milestones. Buy/sell order APIs are also exposed so you can simulate full trading and square-off flows end to end.


## How to Run

### Prerequisites
- Go `1.26+`
- PostgreSQL `13+` (uses built-in `gen_random_uuid()`)

### 1. Create the Database
Create a PostgreSQL database named `assignment` (with a user that has privileges on it, e.g., `samrat`):
```sql
CREATE DATABASE assignment OWNER samrat;
```

### 2. Configure `.env`
Update the PostgreSQL and JWT settings in `.env` at the project root:
```dotenv
# PostgreSQL
DB_HOST=localhost
DB_PORT=5432
DB_USER=your_username
DB_PASSWORD=your_password
DB_NAME=assignment
DB_SSLMODE=disable

# Security
JWT_SECRET=your_random_hex_secret
```

### 3. Start the Server
From the project root:
```bash
go run cmd/main.go
```
On startup, the server automatically:
- Connects to PostgreSQL (`resources/postgres.go`).
- Applies all unapplied SQL migrations in `migrations/` (`0001`–`0008`), tracked in `schema_migrations`.
- Runs idempotent seeding (`migrations/seeds.go`).
- Starts both 8-worker pools (`RewardWorkerPool` and `OrderUpdateWorkerPool`).
- Listens on **http://localhost:8080**.

### 4. Explore Swagger UI
- **Swagger UI:** http://localhost:8080/swagger/index.html
- **OpenAPI JSON:** http://localhost:8080/swagger/doc.json

To regenerate Swagger docs after editing annotations:
```bash
swag init -g cmd/main.go -o docs --parseInternal
```

> **Note on Auth Header:** Pass the raw JWT returned by signup/login in the `Authorization` header (without a `Bearer ` prefix).

---

## Crisp Algorithm

1. **Event Raised** → Client signup triggers `AdmitUserReward(userId, "welcome")`; completing a non-reward order triggers `AdmitUserReward(userId, "order")` asynchronously.
2. **Duplicate-Safe Admission** → Inside a transaction with a per-user advisory lock, eligible rules are inserted into `user_rewards` with status `PENDING` (`UNIQUE(user_id, reward_rule_id)`).
3. **Admin Review** → Admin calls `GET /admin/reward?status=PENDING`, then `POST /admin/reward` to approve or reject selected IDs.
4. **Reward Worker Pool** → Approved rewards are pushed to `RewardWorkerPool.rewardJobs` (`8` workers, buffer `100`). Each worker locks the `APPROVED` row, inserts a `PENDING` `BUY` row in `order_details`, marks the reward `PROCESSING`, calls dummy `AcceptOrderRequest`, and updates the order to `ACCEPTED` with `execution_id`.
5. **Dummy Webhook** → `AcceptOrderRequest` fires `go webhooks.ProvideOrderStatus(execution_id, oms_id)`, which simulates latency, attaches internal charges (`brokerage`, `stt`, `gst`, `other_charges`), and pushes the update onto `webhooks.OrderUpdatesChan`.
6. **Order-Update Worker Pool** → `OrderUpdateWorkerPool` (`8` workers, buffer `100`) locks the order, marks it `COMPLETED`, marks any linked `user_rewards` row `COMPLETED`, updates `positions` (and `holdings` on `SELL` square-off), posts **6 balanced double-entry rows** to `ledger`, and triggers the order milestone check again for non-reward orders.

---

### Seeded Accounts & Data
| Email | Password | Role |
| :--- | :--- | :--- |
| `admin@stocky.local` | `admin123` | `admin` |
| `client1@stocky.local` | `client1` | `client` |
| `client2@stocky.local` | `client2` | `client` |
| `client3@stocky.local` | `client3` | `client` |
| `client4@stocky.local` | `client4` | `client` |

- **Stocks (`stocks_price`):** `INFY` (`₹250` / yesterday `₹245`), `TCS` (`₹350` / `₹342`), `RELIANCE` (`₹420` / `₹415`), `SBIN` (`₹180` / `₹176`).
- **Reward Rules (`reward_rules`):** `welcome` (`2 INFY`), `5 orders` (`3 TCS`), `10 orders` (`5 RELIANCE`).
- **Sample Positions & Holdings:** Seeded consistently for `client1`–`client4`.

---

## Data Flow Diagram

```mermaid
flowchart TD
    A["Client Signup / Order Completed"] -->|"async goroutine"| B["AdmitUserReward(db, userId, type)"]
    B -->|"advisory lock + duplicate check"| C["user_rewards (status = PENDING)"]

    D["Admin: GET /admin/reward"] --> C
    E["Admin: POST /admin/reward"] -->|"atomic UPDATE WHERE status=PENDING"| F{"Decision"}
    F -->|"reject"| G["user_rewards (status = REJECTED)"]
    F -->|"approve"| H["user_rewards (status = APPROVED)"]

    H -->|"enqueue after tx commit"| Q1[/"RewardWorkerPool.rewardJobs (cap: 100)"/]
    Q1 -->|"8 workers"| W1["ProcessApprovedRequests"]
    W1 -->|"1. tx: insert PENDING order + set reward PROCESSING"| OD["order_details"]
    W1 -->|"2. call exchange API"| EX["external/apis.AcceptOrderRequest"]
    EX -->|"returns execution_id"| W1
    W1 -->|"3. UPDATE ACCEPTED WHERE status=PENDING"| OD

    EX -->|"go ProvideOrderStatus(execId, omsId)"| WH["Dummy Webhook (adds charges)"]
    WH -->|"push OrderUpdateJob"| Q2[/"webhooks.OrderUpdatesChan (cap: 100)"/]
    Q2 -->|"8 workers"| W2["ProcessOrderUpdates"]

    W2 -->|"lock order + idempotency check"| OD
    W2 -->|"if COMPLETED & reward order"| UR["user_rewards (status = COMPLETED)"]
    W2 -->|"BUY / SELL square-off"| PH["positions & holdings"]
    W2 -->|"6 balanced DEBIT/CREDIT rows"| LG["ledger (incl. brokerage, STT, GST, other_fee)"]
    W2 -->|"if COMPLETED & non-reward order"| B

    U["Client: POST /user/order (BUY/SELL simulation)"] -->|"same steps minus rewards"| OD
    U --> EX
```

---

## Approach, Architecture & Assumptions

### 1. Event-Driven Reward Admission (`internal/worker/admit_rewards.go`)
- Runs inside a DB transaction protected by `pg_advisory_xact_lock(hashtext(userId))` to serialize concurrent checks for the same user.
- Verifies the target user exists with `role = 'client'`.
- **`welcome`:** Ensures no existing `welcome` reward (joined via `reward_rules`) before inserting `PENDING`.
- **`order` (milestones):** Counts `COMPLETED` rows in `order_details`, fetches all active non-`welcome` rules not yet granted to the user, parses `<N> order(s)` from `reward_name` (e.g., `5 orders`, `10 orders`), and admits every newly unlocked milestone as `PENDING`.
- Backed by `UNIQUE(user_id, reward_rule_id)` + `ON CONFLICT DO NOTHING`.

### 2. Worker Pool Architecture
Two independent 8-worker pools decouple HTTP requests from slow exchange/settlement work:
- **`RewardWorkerPool`** (`internal/worker/approved_rewards.go`):
  - Channel buffer size `100`, `8` workers.
  - Enqueues **only after** the admin approval DB transaction commits, so workers never pick up rolled-back approvals.
  - `Enqueue` is non-blocking and returns `ErrQueueFull` if at capacity (the row stays `APPROVED` in DB for retry/requeue).
  - Step 3 guards its update with `WHERE id = $2 AND order_status = 'PENDING'` so a fast webhook completion is never reverted back to `ACCEPTED`.
- **`OrderUpdateWorkerPool`** (`internal/worker/completed_orders.go`):
  - Consumes `webhooks.OrderUpdatesChan` (buffer size `100`, `8` workers).
  - Uses `SELECT ... FOR UPDATE` on `order_details` and ignores already-finalized orders (`COMPLETED` / `CANCELLED`) so duplicate webhooks cannot double-update positions or duplicate ledger rows.
- Graceful shutdown in `cmd/main.go`: `cancel()` → `rewardPool.Stop()` → `orderUpdatePool.Stop()`.

### 3. `positions` vs `holdings` & SELL Square-Off Assumptions
- **`positions`** represents intraday / active net trading state per `(user_id, stock_id)` with cumulative `buy_qty`, `sell_qty`, weighted `buy_avg_price`, and weighted `sell_avg_price`. Net position is `buy_qty - sell_qty`.
- **`holdings`** represents carried-over / settled delivery shares per `(user_id, stock_id)` with `qty` and `avg_price`.
- **`BUY` order completion:** Upserts `positions`, incrementing `buy_qty` and recalculating weighted `buy_avg_price`:
  $$\text{newAvg} = \frac{(\text{oldQty} \times \text{oldAvg}) + (\text{qty} \times \text{price})}{\text{oldQty} + \text{qty}}$$
- **`SELL` order completion (`processSellSquareOff`):**
  1. **Square off from `positions` first:** If `buy_qty - sell_qty > 0`, reduce open long quantity by `min(netLongPos, remaining)`.
  2. **Then square off from `holdings`:** If quantity still remains and `holdings.qty > 0`, deduct `min(holdingQty, remaining)` from `holdings.qty` (row is kept with `avg_price` intact).
  3. **Remaining becomes a negative (short) position:** Any remaining quantity (plus the amount squared off from `positions`) is added to `positions.sell_qty` with weighted `sell_avg_price`, allowing `buy_qty - sell_qty < 0`.
- **Valuation note:**
  - `GET /user/stats/:userId` values the full portfolio as `holdings + net positions` at current `stocks_price.price`.
  - `GET /user/portfolio/:userId` lists settled `holdings` (`qty > 0`) per stock symbol with current INR value.
  - `GET /user/historical-inr/:userId` aggregates completed rewards strictly before today (`created_at::date < CURRENT_DATE`, i.e., up to yesterday) valued using `stocks_price.yesterday_price`.

### 4. Double-Entry Ledger & Internal Fees (`migrations/0008_add_ledger.sql`)
- Internal exchange charges (`brokerage: ₹20.00`, `stt: ₹5.50`, `gst: ₹3.60`, `other_charges: ₹1.25`, `total_charges: ₹30.35`) are emitted by the dummy webhook and persisted **only in `ledger`** (never exposed in `order_details` or user APIs).
- Every `COMPLETED` order posts **6 balanced rows** in a single transaction:
  - **`BUY`:** `DEBIT STOCK (gross)` + `DEBIT BROKERAGE` + `DEBIT STT` + `DEBIT GST` + `DEBIT OTHER_FEE` = `CREDIT CASH (gross + total_charges)`
  - **`SELL`:** `DEBIT CASH (gross - total_charges)` + `DEBIT BROKERAGE` + `DEBIT STT` + `DEBIT GST` + `DEBIT OTHER_FEE` = `CREDIT STOCK (gross)`
- Each fee column is stored **only on its own account row** (and `total_charges` only on the `CASH` row), so `SUM(brokerage)`, `SUM(stt)`, `SUM(gst)`, `SUM(other_charges)`, and `SUM(total_charges)` never double-count.
- `GET /admin/ledger` returns an `is_balanced` flag confirming `SUM(DEBIT) == SUM(CREDIT)`.

### 5. Stock Price Job (`internal/jobs/stock-price-job.go`)
- `StockPriceJob()` reads stock symbols from `internal/jobs/stocks.json`, generates random prices between `₹100.00` and `₹500.00` via `fetchStockPrice`, and upserts them into `stocks_price` (`ON CONFLICT (symbol) DO UPDATE SET price = EXCLUDED.price, updated_at = CURRENT_TIMESTAMP`).
- *Note:* `StockPriceJob()` is implemented as a standalone job function ready to be triggered by a cron / hourly `time.NewTicker(time.Hour)` in `cmd/main.go`. It is **not** currently wired into `cmd/main.go` so seeded prices remain deterministic during testing.

### 6. Buy / Sell Simulation API (`POST /user/order`)
- Allows clients (or testers) to simulate real `BUY` and `SELL` orders using the exact same order placement flow as `ProcessApprovedRequests` (minus reward updates): lookup price in `stocks_price` → insert `PENDING` row in `order_details` → call `AcceptOrderRequest` → update `ACCEPTED` with `execution_id` → async webhook completes the order, updates `positions`/`holdings`, writes double-entry `ledger`, and checks order milestones.

### 7. Authentication & Authorization
- Passwords are hashed with `bcrypt` (`bcrypt.DefaultCost`).
- Signup/login issues a 1-hour `HS256` JWT signed with `JWT_SECRET` containing `UserId`, `Email`, and `Role`.
- `UserAuthMiddleware` protects `/user/*`; `AdminAuthMiddleware` protects `/admin/*`.
- On user-scoped routes (`:userId`), clients may only access their own `userId` (`403` otherwise); `admin` tokens bypass this check.

---

## Database Entities & Relationships

```mermaid
erDiagram
    users ||--o{ positions : "has"
    users ||--o{ holdings : "owns"
    users ||--o{ user_rewards : "earns"
    users ||--o{ order_details : "places"
    users ||--o{ ledger : "recorded for"

    stocks_price ||--o{ positions : "tracked in"
    stocks_price ||--o{ holdings : "held in"
    stocks_price ||--o{ reward_rules : "rewarded as"
    stocks_price ||--o{ order_details : "traded in"
    stocks_price ||--o{ ledger : "accounted in"

    reward_rules ||--o{ user_rewards : "grants"
    user_rewards ||--o{ order_details : "fulfilled by"
    user_rewards ||--o{ ledger : "linked to"
```

### Enums
- `user_role`: `'client'`, `'admin'`
- `user_reward_status`: `'PENDING'`, `'APPROVED'`, `'REJECTED'`, `'PROCESSING'`, `'COMPLETED'`, `'FAILED'`
- `order_side`: `'BUY'`, `'SELL'`
- `order_status`: `'PENDING'`, `'ACCEPTED'`, `'COMPLETED'`, `'CANCELLED'`
- `ledger_entry_type`: `'DEBIT'`, `'CREDIT'`
- `ledger_account_type`: `'STOCK'`, `'CASH'`, `'BROKERAGE'`, `'STT'`, `'GST'`, `'OTHER_FEE'`

### Tables

| Migration | Table | Key Columns & Constraints |
| :--- | :--- | :--- |
| `0001_add_user.sql` | `users` | `id UUID PK`, `email VARCHAR(255) UNIQUE NOT NULL`, `password VARCHAR(255) NOT NULL`, `role user_role NOT NULL`, `created_at`, `updated_at` |
| `0002_add_stocks_price.sql` | `stocks_price` | `id UUID PK`, `symbol TEXT UNIQUE NOT NULL`, `price NUMERIC(18,6) NOT NULL`, `yesterday_price NUMERIC(18,6) DEFAULT 0`, `created_at`, `updated_at` |
| `0003_add_positions.sql` | `positions` | `id UUID PK`, `user_id FK -> users.id`, `stock_id FK -> stocks_price.id`, `trade_date DATE`, `buy_qty`, `sell_qty` (`NUMERIC(18,6)`), `buy_avg_price`, `sell_avg_price` (`NUMERIC(18,4)`), `UNIQUE(user_id, stock_id)` |
| `0004_add_holdings.sql` | `holdings` | `id UUID PK`, `user_id FK -> users.id`, `stock_id FK -> stocks_price.id`, `qty NUMERIC(18,6)`, `avg_price NUMERIC(18,4)`, `UNIQUE(user_id, stock_id)` |
| `0005_add_reward_rules.sql` | `reward_rules` | `id UUID PK`, `reward_name VARCHAR(255)`, `description TEXT`, `reward_stock_id FK -> stocks_price.id`, `reward_quantity NUMERIC(18,6)`, `is_active BOOLEAN DEFAULT TRUE` |
| `0006_add_user_rewards.sql` | `user_rewards` | `id UUID PK`, `user_id FK -> users.id`, `reward_rule_id FK -> reward_rules.id`, `status user_reward_status DEFAULT 'PENDING'`, `UNIQUE(user_id, reward_rule_id)` |
| `0007_add_order_details.sql` | `order_details` | `id UUID PK`, `user_id FK -> users.id`, `stock_id FK -> stocks_price.id`, `qty NUMERIC(18,6)`, `price NUMERIC(18,4)`, `execution_id UUID NULL`, `order_side`, `order_status`, `user_reward_id FK -> user_rewards.id NULL` |
| `0008_add_ledger.sql` | `ledger` | `id UUID PK`, `user_id FK -> users.id`, `stock_id FK -> stocks_price.id`, `qty NUMERIC(18,6)`, `price NUMERIC(18,4)`, `amount_inr NUMERIC(18,4)`, `order_id UUID`, `order_side`, `order_status`, `entry_type`, `account_type`, `brokerage`, `stt`, `gst`, `other_charges`, `total_charges` (`NUMERIC(18,4)`), `user_reward_id FK -> user_rewards.id NULL` |

*(Plus `schema_migrations(version PK, applied_at)` created automatically by `resources/postgres.go`.)*

---

## API Endpoints

### Auth (Public)
| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `POST` | `/auth/client-signup` | Register a `client`, return 1h JWT, and asynchronously admit `welcome` reward |
| `POST` | `/auth/admin-signup` | Register an `admin` and return 1h JWT |
| `POST` | `/auth/user-login` | Authenticate by `email`, `password`, and `role` (`client` or `admin`) |

### User (JWT required; `:userId` routes enforce ownership unless `admin`)
| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/user/stock-details` | List stocks from `stocks_price` (optional `?symbol=INFY` filter) |
| `GET` | `/user/today-stocks/:userId` | Today's `COMPLETED` stock rewards with current INR value |
| `GET` | `/user/historical-inr/:userId` | Daily INR value of past `COMPLETED` rewards up to yesterday (`yesterday_price`) |
| `GET` | `/user/stats/:userId` | Today's rewarded shares grouped by symbol + current portfolio INR value |
| `GET` | `/user/portfolio/:userId` | User's `holdings` per symbol with current INR value |
| `POST` | `/user/order` | Place a simulated `BUY` or `SELL` order (`stock_id`, `quantity`, `order_side`) |

### Admin (Admin JWT required)
| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/admin/reward` | List reward requests (optional `?status=`, defaults to `PENDING`) |
| `POST` | `/admin/reward` | Approve or reject `PENDING` reward requests; approved jobs enter `RewardWorkerPool` |
| `GET` | `/admin/ledger` | View double-entry `ledger` rows and balanced fee summary (filters: `user_id`, `order_id`, `entry_type`, `account_type`) |

---

## Edge Cases & Scaling Notes

- **Duplicate rewards / replay attacks:** Guarded by `pg_advisory_xact_lock`, `UNIQUE(user_id, reward_rule_id)` in `user_rewards`, atomic `UPDATE ... WHERE status = 'PENDING'` on admin approval, and `SELECT ... FOR UPDATE` + terminal-status check in `ProcessOrderUpdates`.
- **Rounding & precision:** Quantities use `NUMERIC(18,6)` and INR amounts/fees use `NUMERIC(18,4)` in PostgreSQL; Go rounds amounts consistently (`round4` in ledger, `roundTo2` in API responses).
- **Future extensions:**
  - Wire `jobs.StockPriceJob()` onto an hourly `time.NewTicker(time.Hour)` in `cmd/main.go` and add a `stock_price_history` table for multi-day closing prices.
  - Add corporate actions (`SPLIT`, `MERGER`, `DELIST`) and reversal/refund entries in `ledger` for reward adjustments.
  - Replace in-memory Go channels with Kafka / RabbitMQ / Redis Streams to scale worker pools horizontally across multiple instances.
  - Add `last_fetched_at` and retry/backoff around the external price API to flag stale valuations during downtime.
