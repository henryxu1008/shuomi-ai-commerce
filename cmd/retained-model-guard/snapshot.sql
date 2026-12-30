-- One statement, executed in the operator's REPEATABLE READ READ ONLY transaction.
-- Only public model facts and the official tariff book cross the SQL boundary.
-- Other scopes (including grants) are compared as complete ordered row digests.
WITH entries AS (
 SELECT 'head' AS kind, organization_id, capability, to_jsonb(t)::text AS body
 FROM public.ai_route_config_current t
 UNION ALL
 SELECT 'version',organization_id,capability,to_jsonb(t)::text FROM public.ai_route_config_revisions t
 UNION ALL
 SELECT 'option',organization_id,capability,to_jsonb(t)::text FROM public.ai_route_config_options t
), facts AS (
 SELECT *, capability LIKE 'ai.models.public-capabilities.%' AS describes,
  organization_id='platform-ai-models' AND capability='ai.models.official-prices' AS prices,
  encode(sha256(convert_to(body,'UTF8')),'hex') AS hash FROM entries
), sets AS (
 SELECT slot,count(hash)::text||'|'||encode(sha256(convert_to(
    coalesce(string_agg(hash,'' ORDER BY body),''),'UTF8')),'hex') AS receipt
 FROM (VALUES(1,'head'),(2,'version'),(3,'option'),(4,'head'),(5,'version')) AS slots(slot,kind)
 LEFT JOIN facts ON facts.kind=slots.kind AND (slot=3 OR (NOT describes AND (slot<=2 OR NOT prices)))
 GROUP BY slot
), changes AS (
 SELECT json_build_object(
   'Head',c.revision_id IS NOT NULL,
   'SHA',encode(sha256(convert_to(to_jsonb(r)::text,'UTF8')),'hex'),
   'Fingerprint',r.request_fingerprint,
   'Data',json_build_object(
    'id',r.revision_id,'scope',json_build_object('organizationId',r.organization_id,'capability',r.capability),
    'parent',r.parent_revision,'schemaVersion',r.schema_version,'payload',r.payload,'digest',r.payload_digest,
    'actorId',r.actor_id,'publishedAt',r.published_at,'key',r.idempotency_key,'rollbackFrom',r.rollback_from)
 ) AS item
 FROM public.ai_route_config_revisions r
 LEFT JOIN public.ai_route_config_current c USING(organization_id,capability,revision_id)
 WHERE (r.organization_id='platform-ai-models' AND r.capability='ai.models.official-prices')
   OR r.capability LIKE 'ai.models.public-capabilities.%'
)
SELECT json_build_object(
 'Legacy',(SELECT json_agg(receipt ORDER BY slot) FROM sets WHERE slot<=3),
 'Fixed',(SELECT json_agg(receipt ORDER BY slot) FROM sets WHERE slot>3),
 'Rows',coalesce((SELECT json_agg(item) FROM changes),'[]'::json)
)
