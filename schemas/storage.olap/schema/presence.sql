CREATE TABLE IF NOT EXISTS maindb.device_state (
    mac               LowCardinality(String),
    observed_at       DateTime64(3, 'UTC') CODEC(DoubleDelta, ZSTD(1)),
    online            Bool,
    presence_detected Bool,
    motion_rooms      Array(LowCardinality(String)), 
    score             Float32 CODEC(Gorilla, ZSTD(1))
) ENGINE = ReplacingMergeTree     
PARTITION BY toYYYYMM(observed_at)
ORDER BY (mac, observed_at)
TTL toDateTime(observed_at) + INTERVAL 7 DAY;

CREATE TABLE IF NOT EXISTS maindb.person_state (
    person_id   UInt32,
    name        LowCardinality(String),
    observed_at DateTime64(3, 'UTC') CODEC(DoubleDelta, ZSTD(1)),
    home        Bool,
    changed_at  DateTime64(3, 'UTC'),
    mac         LowCardinality(String)
) ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(observed_at)
ORDER BY (person_id, observed_at)
TTL toDateTime(observed_at) + INTERVAL 90 DAY;
