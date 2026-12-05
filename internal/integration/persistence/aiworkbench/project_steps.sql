CREATE TABLE IF NOT EXISTS ai_workbench.project_step_conversations (
    conversation_id uuid PRIMARY KEY,
    organization_id text NOT NULL,
    owner_user_id text NOT NULL,
    project_id uuid NOT NULL,
    round_id uuid NOT NULL,
    step_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    member_id text NOT NULL CHECK (member_id <> ''),
    UNIQUE (conversation_id, organization_id, owner_user_id),
    UNIQUE (organization_id, owner_user_id, project_id, round_id, step_id, version),
    FOREIGN KEY (conversation_id, organization_id, owner_user_id)
        REFERENCES ai_workbench.conversations (id, organization_id, owner_user_id)
);

CREATE TABLE IF NOT EXISTS ai_workbench.project_step_proposal_seals (
    proposal_id uuid PRIMARY KEY,
    conversation_id uuid NOT NULL,
    organization_id text NOT NULL,
    owner_user_id text NOT NULL,
    confirmation_key text NOT NULL CHECK (confirmation_key <> ''),
    FOREIGN KEY (conversation_id, organization_id, owner_user_id)
        REFERENCES ai_workbench.project_step_conversations (conversation_id, organization_id, owner_user_id),
    FOREIGN KEY (proposal_id, organization_id, owner_user_id, conversation_id)
        REFERENCES ai_workbench.execution_proposals (id, organization_id, owner_user_id, conversation_id)
);
REVOKE ALL ON ai_workbench.project_step_conversations, ai_workbench.project_step_proposal_seals FROM PUBLIC;
