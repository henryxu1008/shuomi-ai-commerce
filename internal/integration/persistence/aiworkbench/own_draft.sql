CREATE TABLE IF NOT EXISTS ai_workbench.own_product_intake_draft_revisions (
    message_id uuid NOT NULL,
    organization_id text NOT NULL,
    owner_user_id text NOT NULL,
    conversation_id uuid NOT NULL,
    member_id text NOT NULL CHECK (octet_length(member_id) BETWEEN 1 AND 128),
    revision bigint NOT NULL CHECK (revision > 0),
    expected bigint NOT NULL CHECK (expected = revision - 1),
    key uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('edit','claim','adopt','reference')),
    command_hash text NOT NULL CHECK (command_hash ~ '^[0-9a-f]{64}$'),
    model_hash text NOT NULL CHECK (model_hash ~ '^[0-9a-f]{64}$'),
    model_revision bigint NOT NULL CHECK (model_revision BETWEEN 1 AND revision),
    request text NOT NULL,
    save_hash text NOT NULL CHECK (save_hash='' OR save_hash ~ '^[0-9a-f]{64}$'),
    data text NOT NULL CHECK (octet_length(data) BETWEEN 2 AND 2359296 AND jsonb_typeof(data::jsonb)='object'),
    receipt text NOT NULL CHECK (octet_length(receipt) <= 16384),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(message_id,revision),
    UNIQUE(organization_id,owner_user_id,key),
    FOREIGN KEY(organization_id,owner_user_id,conversation_id,message_id)
        REFERENCES ai_workbench.messages(organization_id,owner_user_id,conversation_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS own_product_intake_one_claim
    ON ai_workbench.own_product_intake_draft_revisions(message_id,model_hash) WHERE kind='claim';
