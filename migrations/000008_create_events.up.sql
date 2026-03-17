-- Analytics events (high volume)
CREATE TABLE IF NOT EXISTS analytics_events (
    id          UUID PRIMARY KEY,
    user_id     UUID, -- NULL for guests
    session_id  VARCHAR(100) NOT NULL,
    event_type  VARCHAR(50) NOT NULL,
    properties  JSONB,
    timestamp   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ip          VARCHAR(45),
    user_agent  TEXT
);

CREATE INDEX idx_analytics_events_user_id ON analytics_events (user_id);
CREATE INDEX idx_analytics_events_event_type ON analytics_events (event_type);
CREATE INDEX idx_analytics_events_timestamp ON analytics_events (timestamp);
CREATE INDEX idx_analytics_events_product_view ON analytics_events ((properties->>'product_id')) WHERE event_type = 'PRODUCT_VIEW';
