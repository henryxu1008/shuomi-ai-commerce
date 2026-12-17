-- Read-only assessment against the current POD/Source/Listing schemas only.
-- $1 enterprise, $2 stable merchant, $3 finished ID, $4 stable Shopify ShopKey.
WITH matching AS MATERIALIZED (
    SELECT id, actor_id, member_id, operation_json #>> '{Finished,EvidenceDigest}' AS digest,
        operation_json #>> '{Finished,OperationID}' AS evidence_operation,
        operation_json #>> '{Plan,Binding,MerchantID}' AS binding_merchant
    FROM public.product_pod_operations
    WHERE organization_id = $1
      AND operation_json #>> '{Finished,MerchantID}' = $2
      AND operation_json #>> '{Finished,ID}' = $3
    LIMIT 257
), commands AS MATERIALIZED (
    SELECT m.id, m.digest, c.actor_id, c.member_id,
        c.receipt_json ->> 'operationId' AS publication_id,
        c.actor_id = m.actor_id AND c.member_id = m.member_id AS same_owner
    FROM matching m
    JOIN public.product_pod_commands c ON c.organization_id = $1
      AND c.operation_id = m.id AND c.kind = 'finished'
    LIMIT 257
), aliases AS MATERIALIZED (
    SELECT c.*,
           p.product_key,
           p.producer_kind, p.producer_version,
           p.actor_id AS publication_actor,
           r.actor_id AS receipt_actor,
           CASE WHEN octet_length(p.envelope_json) BETWEEN 1 AND 2097152
                THEN convert_from(p.envelope_json,'UTF8')::jsonb END AS envelope,
           r.publication_id AS receipt_id,
           p.product_key = r.product_key AND p.catalog_version = r.catalog_version
           AND p.catalog_publication_id = r.catalog_publication_id
           AND p.input_hash = r.input_hash AND p.envelope_hash = r.envelope_hash
           AND p.snapshot_hash = r.snapshot_hash
           AND p.producer_kind = r.producer_kind AND p.producer_version = r.producer_version AS same_publication
    FROM commands c
    LEFT JOIN public.product_source_publications p ON p.organization_id = $1
      AND p.publication_id = c.publication_id
    LEFT JOIN public.product_source_publication_receipts r ON r.organization_id = $1
      AND r.publication_id = c.publication_id
), targets AS MATERIALIZED (
    SELECT product_key,
      'shopify-draft-' || encode(sha256(
        int8send(octet_length($1::text)::bigint) || convert_to($1,'UTF8') ||
        int8send(octet_length($4::text)::bigint) || convert_to($4,'UTF8') ||
        int8send(octet_length(product_key)::bigint) || convert_to(product_key,'UTF8')
      ),'hex') AS subject
    FROM aliases
    WHERE product_key IS NOT NULL
), seen_effect AS (
    SELECT EXISTS (
       SELECT 1 FROM public.listing_submission_execution_attempts e
       JOIN targets t ON e.subject_id = t.subject
       WHERE e.organization_id = $1 AND e.platform = 'shopify' AND e.store_id = $4
    ) OR EXISTS (
       SELECT 1 FROM public.listing_submission_target_fences f
       JOIN targets t ON f.subject_id = t.subject
       WHERE f.organization_id = $1 AND f.platform = 'shopify' AND f.store_id = $4
    ) OR EXISTS (
       SELECT 1 FROM public.listing_submission_official_receipts r
       JOIN targets t ON r.subject_id = t.subject
       WHERE r.organization_id = $1 AND r.store_id::text = $4
    ) OR EXISTS (
       SELECT 1 FROM public.listing_submission_official_intents i
       JOIN targets t ON i.body_json #>> '{source,source,productKey}' = t.product_key OR
                          i.body_json #>> '{target,SubjectID}' = t.subject
       WHERE i.organization_id = $1
         AND (i.body_json #>> '{target,Platform}' = 'shopify' OR i.body_json #>> '{binding,platform}' = 'shopify')
         AND (i.body_json #>> '{target,StoreID}' = $4 OR i.body_json #>> '{binding,shopify,shopKey}' = $4
              OR COALESCE(i.body_json #>> '{target,StoreID}', '') = ''
              OR COALESCE(i.body_json #>> '{binding,shopify,shopKey}', '') = ''
              OR i.body_json #>> '{target,StoreID}' <> i.body_json #>> '{binding,shopify,shopKey}')
    ) AS present
), orphan AS (
    SELECT EXISTS (
      SELECT 1 FROM public.product_source_publications p
      WHERE p.organization_id = $1 AND p.producer_kind = 'sds_finished'
        AND CASE WHEN octet_length(p.envelope_json) BETWEEN 1 AND 2097152
            THEN convert_from(p.envelope_json,'UTF8')::jsonb #>> '{RawReference,ReferenceID}' END = $3
        AND NOT EXISTS (SELECT 1 FROM commands c WHERE c.publication_id = p.publication_id)
    ) AS present
)
SELECT CASE
  WHEN (SELECT present FROM seen_effect) THEN 'existing_effect'
  WHEN (SELECT count(*) FROM matching) NOT BETWEEN 1 AND 256 THEN 'unresolved'
  WHEN (SELECT count(*) FROM commands) > 256 THEN 'unresolved'
  WHEN (SELECT present FROM orphan) THEN 'unresolved'
  WHEN EXISTS (SELECT 1 FROM matching m WHERE
    (m.digest ~ '^[0-9a-f]{64}$' AND m.evidence_operation = m.id::text
      AND m.binding_merchant = $2) IS NOT TRUE) THEN 'unresolved'
  WHEN EXISTS (SELECT 1 FROM aliases a WHERE
     (a.same_owner AND a.publication_id ~ '^[0-9a-f-]{36}$' AND
      a.product_key = 'sds_finished-' || a.publication_id AND a.same_publication AND
      a.producer_kind = 'sds_finished' AND a.producer_version = 'v1' AND
      a.publication_actor = a.actor_id AND a.receipt_actor = a.actor_id AND a.receipt_id = a.publication_id AND
      a.envelope #>> '{Identity,SourcePlatform}' = 'sds' AND
      a.envelope #>> '{RawReference,ReferenceType}' = 'sds_finished' AND
      a.envelope #>> '{RawReference,ReferenceID}' = $3 AND
      a.envelope #>> '{RawReference,Metadata,operation_id}' = a.id::text AND
      a.envelope #>> '{RawReference,Metadata,design_digest}' = a.digest AND
      a.envelope #>> '{Trace,SourceRunID}' = a.publication_id) IS NOT TRUE) THEN 'unresolved'
  ELSE 'clear_in_current_schema'
END;
