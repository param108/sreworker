-- Create messages table
CREATE TABLE IF NOT EXISTS messages (
    id BIGSERIAL PRIMARY KEY,
    zulip_message_id BIGINT NOT NULL UNIQUE,
    channel_name VARCHAR(255),
    user_id BIGINT NOT NULL,
    details JSONB,
    processed BOOLEAN DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_messages_processed ON messages(processed);
CREATE INDEX IF NOT EXISTS idx_messages_created_at ON messages(created_at);

-- Create patterns table
CREATE TABLE IF NOT EXISTS patterns (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    regex VARCHAR(1024) NOT NULL,
    system_prompt TEXT,
    mcp_servers JSONB,
    enabled BOOLEAN DEFAULT TRUE,
    priority INTEGER DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_patterns_enabled ON patterns(enabled);
CREATE INDEX IF NOT EXISTS idx_patterns_priority ON patterns(priority);

-- Create responses table
CREATE TABLE IF NOT EXISTS responses (
    id BIGSERIAL PRIMARY KEY,
    message_id BIGINT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    pattern_id BIGINT NOT NULL REFERENCES patterns(id),
    prompt TEXT,
    response TEXT,
    zulip_response_id BIGINT DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_responses_message_id ON responses(message_id);

-- Create cursors table
CREATE TABLE IF NOT EXISTS cursors (
    source VARCHAR(512) PRIMARY KEY,
    last_message_id BIGINT NOT NULL,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
