CREATE TABLE IF NOT EXISTS ai_workbench.message_listing_bindings (
    message_id uuid PRIMARY KEY,
    organization_id text NOT NULL,
    owner_user_id text NOT NULL,
    conversation_id uuid NOT NULL,
    member_id text NOT NULL CHECK (octet_length(member_id) BETWEEN 1 AND 128),
    request_key uuid NOT NULL,
    selection jsonb NOT NULL CHECK (jsonb_typeof(selection) = 'object' AND octet_length(selection::text) <= 1024),
    UNIQUE (organization_id, owner_user_id, request_key),
    UNIQUE (organization_id, owner_user_id, message_id),
    FOREIGN KEY (organization_id, owner_user_id, conversation_id, message_id)
        REFERENCES ai_workbench.messages (organization_id, owner_user_id, conversation_id, id)
);

CREATE TABLE IF NOT EXISTS ai_workbench.message_listing_stages (
    message_id uuid NOT NULL,
    organization_id text NOT NULL,
    owner_user_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('transfer', 'target', 'plan', 'draft', 'publish')),
    request_key uuid NOT NULL,
    fingerprint text NOT NULL CHECK (fingerprint ~ '^[a-f0-9]{64}$'),
    input text NOT NULL CHECK (octet_length(input) BETWEEN 2 AND 4096 AND jsonb_typeof(input::jsonb) = 'object'),
    PRIMARY KEY (message_id, kind),
    UNIQUE (organization_id, owner_user_id, request_key),
    FOREIGN KEY (organization_id, owner_user_id, message_id)
        REFERENCES ai_workbench.message_listing_bindings (organization_id, owner_user_id, message_id)
);
