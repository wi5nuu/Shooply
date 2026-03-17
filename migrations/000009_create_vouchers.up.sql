-- Vouchers and Discounts
CREATE TABLE IF NOT EXISTS vouchers (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code            VARCHAR(50) NOT NULL UNIQUE,
    type            VARCHAR(20) NOT NULL CHECK (type IN ('percentage', 'fixed_amount')),
    value           NUMERIC(15,2) NOT NULL,
    min_spend       NUMERIC(15,2) NOT NULL DEFAULT 0,
    max_discount    NUMERIC(15,2), -- For percentage vouchers
    quota           INT NOT NULL,
    used_count      INT NOT NULL DEFAULT 0,
    start_date      TIMESTAMPTZ NOT NULL,
    end_date        TIMESTAMPTZ NOT NULL,
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_vouchers_code ON vouchers (code) WHERE is_active = TRUE;
CREATE INDEX idx_vouchers_validity ON vouchers (start_date, end_date) WHERE is_active = TRUE;

-- User Voucher usage (to prevent multiple uses if restricted)
CREATE TABLE IF NOT EXISTS user_vouchers (
    user_id     UUID NOT NULL REFERENCES users(id),
    voucher_id  UUID NOT NULL REFERENCES vouchers(id),
    used_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    order_id    UUID NOT NULL REFERENCES orders(id),
    PRIMARY KEY (user_id, voucher_id, order_id)
);
