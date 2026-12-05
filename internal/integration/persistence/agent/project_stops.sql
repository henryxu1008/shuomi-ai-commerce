CREATE TABLE IF NOT EXISTS product_agent_project_stops (
    org varchar(128) NOT NULL,
    actor varchar(128) NOT NULL,
    context_kind varchar(128) NOT NULL,
    context_id varchar(128) NOT NULL,
    request_key varchar(128) NOT NULL,
    request_digest varchar(64) NOT NULL,
    stopped_at timestamp with time zone NOT NULL,
    PRIMARY KEY (org, actor, context_kind, context_id, request_key)
);
