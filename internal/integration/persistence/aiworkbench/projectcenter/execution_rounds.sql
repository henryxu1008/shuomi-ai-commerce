CREATE TABLE IF NOT EXISTS ai_workbench_projects.execution_rounds (
 id uuid PRIMARY KEY, project_id uuid NOT NULL, organization_id text NOT NULL, actor_id text NOT NULL,
 plan_revision bigint NOT NULL CHECK(plan_revision>0), member_id text NOT NULL CHECK(octet_length(member_id) BETWEEN 1 AND 128),
 state text NOT NULL CHECK(state IN ('active','paused','stopping','stopped')),
 stop_key uuid, started_at timestamptz NOT NULL,
 needs_confirmation boolean NOT NULL DEFAULT false,
 steps jsonb NOT NULL CHECK(jsonb_typeof(steps)='array' AND jsonb_array_length(steps) BETWEEN 1 AND 10 AND octet_length(steps::text)<=32768),
 CHECK((state IN ('stopping','stopped')) = (stop_key IS NOT NULL)),
 UNIQUE(project_id,plan_revision),
 FOREIGN KEY(project_id,organization_id,actor_id) REFERENCES ai_workbench_projects.projects(id,organization_id,actor_id)
);
REVOKE ALL ON ai_workbench_projects.execution_rounds FROM PUBLIC;
