CREATE TABLE IF NOT EXISTS logs (
    id bigserial PRIMARY KEY,
    file_path text NOT NULL,
    status text NOT NULL CHECK (status IN ('parsed', 'failed')),
    error_message text,
    nodes_count integer NOT NULL DEFAULT 0,
    ports_count integer NOT NULL DEFAULT 0,
    upload_time timestamptz NOT NULL DEFAULT now(),
    parsed_at timestamptz,
    parse_duration_ms bigint NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS nodes (
    id bigserial PRIMARY KEY,
    log_id bigint NOT NULL REFERENCES logs(id) ON DELETE CASCADE,
    external_id text NOT NULL,
    name text NOT NULL DEFAULT '',
    type text NOT NULL DEFAULT 'unknown',
    num_ports integer NOT NULL DEFAULT 0,
    system_image_guid text NOT NULL DEFAULT '',
    node_guid text NOT NULL,
    port_guid text NOT NULL DEFAULT '',
    raw jsonb NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (log_id, external_id)
);

CREATE TABLE IF NOT EXISTS ports (
    id bigserial PRIMARY KEY,
    log_id bigint NOT NULL REFERENCES logs(id) ON DELETE CASCADE,
    node_id bigint NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    external_id text NOT NULL,
    node_guid text NOT NULL,
    port_guid text NOT NULL DEFAULT '',
    port_num integer NOT NULL,
    name text NOT NULL DEFAULT '',
    lid text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT '',
    physical_state text NOT NULL DEFAULT '',
    speed_active text NOT NULL DEFAULT '',
    width_active text NOT NULL DEFAULT '',
    raw jsonb NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (log_id, node_id, port_num)
);

CREATE TABLE IF NOT EXISTS nodes_info (
    id bigserial PRIMARY KEY,
    node_id bigint NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    serial_number text NOT NULL DEFAULT '',
    part_number text NOT NULL DEFAULT '',
    revision text NOT NULL DEFAULT '',
    product_name text NOT NULL DEFAULT '',
    sharp_info jsonb NOT NULL DEFAULT '{}'::jsonb,
    switch_info jsonb NOT NULL DEFAULT '{}'::jsonb,
    raw jsonb NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (node_id)
);

CREATE INDEX IF NOT EXISTS idx_nodes_log_id ON nodes(log_id);
CREATE INDEX IF NOT EXISTS idx_ports_log_id ON ports(log_id);
CREATE INDEX IF NOT EXISTS idx_ports_node_id ON ports(node_id);
