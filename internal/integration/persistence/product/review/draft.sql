CREATE TABLE product_review_drafts (
 org text NOT NULL,
 actor text NOT NULL,
 member_id text NOT NULL,
 proposal_id text NOT NULL,
 draft_version bigint NOT NULL CHECK (draft_version > 0),
 mutation_id uuid NOT NULL,
 payload bytea NOT NULL CHECK (octet_length(payload) BETWEEN 1 AND 262144),
 PRIMARY KEY (org, actor, member_id, proposal_id)
);
