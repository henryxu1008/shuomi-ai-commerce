-- Only the user's explicit item/store choices, never inferred names, plan state or a listing.
CREATE TABLE IF NOT EXISTS ai_workbench.message_listing_goal_selections (
    message_id uuid PRIMARY KEY,
    organization_id text NOT NULL,
    owner_user_id text NOT NULL,
    conversation_id uuid NOT NULL,
    member_id text NOT NULL CHECK (octet_length(member_id) BETWEEN 1 AND 128),
    item_id uuid NOT NULL,
    store_id uuid NOT NULL,
    request_key uuid NOT NULL,
    UNIQUE (organization_id, owner_user_id, request_key),
    FOREIGN KEY (organization_id, owner_user_id, conversation_id, message_id)
        REFERENCES ai_workbench.messages (organization_id, owner_user_id, conversation_id, id)
);
