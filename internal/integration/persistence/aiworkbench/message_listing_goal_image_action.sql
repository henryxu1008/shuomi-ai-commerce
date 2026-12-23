-- Org, actor, conversation, member and item/store are already immutable on
-- the referenced goal. Do not duplicate that mutable-looking authority here.
CREATE TABLE ai_workbench.message_listing_goal_image_actions (
    message_id uuid NOT NULL REFERENCES ai_workbench.message_listing_goal_selections(message_id),
    item_version bigint NOT NULL CHECK (item_version > 0),
    stage text NOT NULL CHECK (stage IN ('prepare','confirm','approve')),
    request_key uuid NOT NULL UNIQUE,
    input text NOT NULL CHECK (octet_length(input) BETWEEN 2 AND 16384 AND jsonb_typeof(input::jsonb) = 'object'),
    PRIMARY KEY (message_id,item_version,stage)
);
