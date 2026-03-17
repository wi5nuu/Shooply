-- Inventory management
CREATE TABLE IF NOT EXISTS stocks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id  UUID NOT NULL UNIQUE REFERENCES product_variants(id) ON DELETE CASCADE,
    quantity    INT NOT NULL DEFAULT 0,
    reserved    INT NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Stock reservations (add-to-cart or pending checkout)
CREATE TABLE IF NOT EXISTS stock_reservations (
    id          UUID PRIMARY KEY,
    variant_id  UUID NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
    order_id    UUID NOT NULL, -- Logical reference to a potential order
    quantity    INT NOT NULL,
    status      VARCHAR(20) NOT NULL DEFAULT 'RESERVED' CHECK (status IN ('RESERVED', 'COMMITTED', 'RELEASED', 'EXPIRED')),
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_stock_reservations_variant_id ON stock_reservations (variant_id);
CREATE INDEX idx_stock_reservations_status ON stock_reservations (status);
CREATE INDEX idx_stock_reservations_expires_at ON stock_reservations (expires_at);

-- Stock history audit log
CREATE TABLE IF NOT EXISTS stock_history (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id  UUID NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
    delta       INT NOT NULL,
    reason      VARCHAR(50) NOT NULL,
    reference   VARCHAR(100), -- order_id, adjustment reason etc.
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by  VARCHAR(100) NOT NULL -- user_id or 'system'
);

CREATE INDEX idx_stock_history_variant_id ON stock_history (variant_id);
