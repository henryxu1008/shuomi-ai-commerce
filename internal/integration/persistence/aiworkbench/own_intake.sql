CREATE TABLE IF NOT EXISTS ai_workbench.message_own_product_intakes (
    message_id uuid PRIMARY KEY,
    organization_id text NOT NULL,
    owner_user_id text NOT NULL,
    conversation_id uuid NOT NULL,
    member_id text NOT NULL CHECK (octet_length(member_id) BETWEEN 1 AND 128),
    request_key uuid NOT NULL,
    input_hash text NOT NULL CHECK (input_hash ~ '^[0-9a-f]{64}$'),
    input text NOT NULL CHECK (octet_length(input) BETWEEN 2 AND 2359296 AND jsonb_typeof(input::jsonb) = 'object'),
    created_at timestamptz NOT NULL,
    UNIQUE (organization_id, owner_user_id, request_key),
    FOREIGN KEY (organization_id, owner_user_id, conversation_id, message_id)
        REFERENCES ai_workbench.messages (organization_id, owner_user_id, conversation_id, id)
);
