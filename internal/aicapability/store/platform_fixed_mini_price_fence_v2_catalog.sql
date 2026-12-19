SELECT (c.relkind='v' AND c.relowner=own.oid AND n.nspowner=ns.oid AND c.reloptions=ARRAY['security_barrier=true']
AND own.rolcanlogin AND NOT (own.rolsuper OR own.rolcreaterole OR own.rolcreatedb OR own.rolreplication OR own.rolbypassrls)
AND NOT (ns.rolcanlogin OR ns.rolinherit OR ns.rolsuper OR ns.rolcreaterole OR ns.rolcreatedb OR ns.rolreplication OR ns.rolbypassrls)
AND NOT (fo.rolcanlogin OR fo.rolinherit OR fo.rolsuper OR fo.rolcreaterole OR fo.rolcreatedb OR fo.rolreplication OR fo.rolbypassrls)
AND er.rolcanlogin AND NOT (er.rolsuper OR er.rolcreaterole OR er.rolcreatedb OR er.rolreplication OR er.rolbypassrls)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.member IN (fo.oid,er.oid,ns.oid) OR m.roleid IN (fo.oid,er.oid,ns.oid))
AND p.proowner=fo.oid AND p.prosecdef AND NOT p.proretset AND NOT p.proleakproof
AND lang.lanname='plpgsql' AND p.prokind='f' AND p.pronargs=0 AND p.prorettype='pg_catalog.text'::pg_catalog.regtype
AND p.proallargtypes IS NULL AND p.provariadic=0 AND p.pronargdefaults=0 AND p.provolatile='v' AND p.proparallel='u'
AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_proc legacy JOIN pg_catalog.pg_namespace oldns ON oldns.oid=legacy.pronamespace
  WHERE oldns.nspname='public' AND legacy.proname='lock_platform_verification_price_head_v1')
AND p.proconfig=ARRAY['search_path=pg_catalog, pg_temp']
AND p.proacl IS NOT NULL
AND EXISTS (SELECT 1 FROM pg_catalog.aclexplode(p.proacl) a WHERE a.grantor=fo.oid AND a.grantee=er.oid AND a.privilege_type='EXECUTE' AND NOT a.is_grantable)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.aclexplode(p.proacl) a WHERE a.grantor<>fo.oid OR a.grantee NOT IN (fo.oid,er.oid) OR a.privilege_type<>'EXECUTE' OR a.grantee=er.oid AND a.is_grantable)
AND pg_catalog.has_schema_privilege(fo.oid,n.oid,'USAGE') AND NOT pg_catalog.has_schema_privilege(er.oid,n.oid,'USAGE')
AND pg_catalog.has_schema_privilege(er.oid,bn.oid,'USAGE') AND NOT pg_catalog.has_schema_privilege(er.oid,bn.oid,'CREATE')
AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_proc other WHERE other.pronamespace=bn.oid AND other.proname=p.proname AND other.oid<>p.oid)
AND NOT pg_catalog.has_schema_privilege(fo.oid,n.oid,'CREATE') AND NOT pg_catalog.has_schema_privilege(er.oid,n.oid,'CREATE') AND NOT pg_catalog.has_schema_privilege(own.oid,n.oid,'CREATE')
AND NOT EXISTS (SELECT 1 FROM pg_catalog.aclexplode(n.nspacl) a WHERE a.grantor<>ns.oid OR a.grantee NOT IN (ns.oid,own.oid,fo.oid,er.oid) OR a.grantee<>ns.oid AND (a.privilege_type<>'USAGE' OR a.is_grantable))
AND c.relacl IS NOT NULL
AND EXISTS (SELECT 1 FROM pg_catalog.aclexplode(c.relacl) a WHERE a.grantor=own.oid AND a.grantee=fo.oid AND a.privilege_type='SELECT' AND NOT a.is_grantable)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.aclexplode(c.relacl) a WHERE a.grantor<>own.oid OR a.grantee NOT IN (own.oid,fo.oid) OR a.grantee=fo.oid AND (a.privilege_type<>'SELECT' OR a.is_grantable))
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_attribute at CROSS JOIN LATERAL pg_catalog.aclexplode(at.attacl) acl WHERE at.attrelid=c.oid AND
  (at.attname<>'revision_id' OR acl.grantor<>own.oid OR acl.grantee<>fo.oid OR acl.privilege_type<>'UPDATE' OR acl.is_grantable))
AND (SELECT pg_catalog.count(*) FROM pg_catalog.pg_attribute WHERE attrelid=c.oid AND attnum>0 AND NOT attisdropped)=1
AND pg_catalog.has_column_privilege(fo.oid,c.oid,'revision_id','UPDATE')
AND NOT pg_catalog.has_any_column_privilege(fo.oid,b.oid,'SELECT,INSERT,UPDATE,REFERENCES')
AND NOT pg_catalog.has_table_privilege(fo.oid,b.oid,'DELETE,TRUNCATE,TRIGGER')
AND NOT pg_catalog.has_any_column_privilege(fo.oid,h.oid,'SELECT,INSERT,UPDATE,REFERENCES')
AND NOT pg_catalog.has_table_privilege(fo.oid,h.oid,'DELETE,TRUNCATE,TRIGGER')
AND NOT pg_catalog.has_any_column_privilege(er.oid,b.oid,'INSERT,UPDATE,REFERENCES')
AND NOT pg_catalog.has_table_privilege(er.oid,b.oid,'DELETE,TRUNCATE,TRIGGER')
AND NOT pg_catalog.has_any_column_privilege(er.oid,h.oid,'INSERT,UPDATE,REFERENCES')
AND NOT pg_catalog.has_table_privilege(er.oid,h.oid,'DELETE,TRUNCATE,TRIGGER')
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles x WHERE x.oid <> own.oid AND NOT x.rolsuper
  AND (x.rolcanlogin OR EXISTS(SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.roleid=x.oid))
  AND (pg_catalog.has_any_column_privilege(x.oid,h.oid,'UPDATE') OR pg_catalog.has_table_privilege(x.oid,h.oid,'DELETE,TRUNCATE,TRIGGER')))
AND b.relkind='r' AND b.relpersistence='p' AND NOT b.relrowsecurity AND b.relowner=own.oid
AND h.relkind='r' AND h.relpersistence='p' AND NOT h.relrowsecurity AND h.relowner=own.oid
AND b.oid=__HEAD_OID__ AND h.oid=__REV_OID__ AND n.oid=__SCHEMA_OID__ AND c.oid=__VIEW_OID__
AND ns.oid=__SCHEMA_OWNER_OID__ AND fo.oid=__DEFINER_OID__ AND own.oid=__PRICE_OWNER_OID__ AND er.oid=__RUNTIME_OID__
AND EXISTS(SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conrelid=h.oid AND k.conname='ai_route_config_revision_scope'
  AND k.contype='p' AND k.convalidated AND NOT k.condeferrable
  AND pg_catalog.pg_get_constraintdef(k.oid)='PRIMARY KEY (organization_id, capability, revision_id)')
AND EXISTS(SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conrelid=b.oid AND k.confrelid=h.oid AND k.conname='ai_route_config_current_revision'
  AND k.contype='f' AND k.convalidated AND NOT k.condeferrable
  AND pg_catalog.replace(pg_catalog.pg_get_constraintdef(k.oid),'public.','')=
    'FOREIGN KEY (organization_id, capability, revision_id) REFERENCES ai_route_config_revisions(organization_id, capability, revision_id)')
AND (SELECT pg_catalog.count(*) FROM pg_catalog.pg_attribute a WHERE a.attrelid IN (b.oid,h.oid)
  AND a.attnum>0 AND NOT a.attisdropped AND a.attname IN ('organization_id','capability','revision_id')
  AND a.attnotnull AND pg_catalog.format_type(a.atttypid,a.atttypmod)='character varying(128)')=6
AND pg_catalog.has_table_privilege(er.oid,b.oid,'SELECT') AND pg_catalog.has_table_privilege(er.oid,h.oid,'SELECT')
AND EXISTS(SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conrelid=b.oid AND k.conname='ai_route_config_current_scope'
  AND k.contype='p' AND k.convalidated AND pg_catalog.pg_get_constraintdef(k.oid)='PRIMARY KEY (organization_id, capability)')
AND EXISTS(SELECT 1 FROM pg_catalog.pg_rewrite vw JOIN pg_catalog.pg_depend dep ON dep.objid=vw.oid
  AND dep.classid='pg_catalog.pg_rewrite'::pg_catalog.regclass AND dep.refclassid='pg_catalog.pg_class'::pg_catalog.regclass
  WHERE vw.ev_class=c.oid AND vw.rulename='_RETURN' AND dep.refobjid=b.oid)
AND pg_catalog.pg_relation_is_updatable(c.oid,true)=0
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_trigger t WHERE t.tgrelid=c.oid)
AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_rewrite z WHERE z.ev_class=c.oid AND z.rulename <> '_RETURN')
AND pg_catalog.replace(pg_catalog.btrim(pg_catalog.regexp_replace(pg_catalog.pg_get_viewdef(c.oid,false),'[[:space:]]+',' ','g')),' FROM public.ai_route_config_current ',' FROM ai_route_config_current ') =
  'SELECT revision_id FROM ai_route_config_current WHERE (((organization_id)::text = ''platform-ai-models''::text) AND ((capability)::text = ''ai.models.official-prices''::text)) OFFSET 0;'
) AS valid, p.oid AS function_oid, p.prosrc AS body
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
JOIN pg_catalog.pg_roles own ON own.rolname='product_agent_owner'
JOIN pg_catalog.pg_roles ns ON ns.rolname='fixed_mini_fence_schema_owner'
JOIN pg_catalog.pg_roles fo ON fo.rolname='fixed_mini_fence_definer'
JOIN pg_catalog.pg_roles er ON er.rolname='product_agent_runtime'
JOIN pg_catalog.pg_namespace bn ON bn.nspname='public'
JOIN pg_catalog.pg_proc p ON p.pronamespace=bn.oid AND p.proname='lock_platform_fixed_mini_price_head_v2' AND p.pronargs=0
JOIN pg_catalog.pg_language lang ON lang.oid=p.prolang
JOIN pg_catalog.pg_class b ON b.relnamespace=bn.oid AND b.relname='ai_route_config_current'
JOIN pg_catalog.pg_class h ON h.relnamespace=bn.oid AND h.relname='ai_route_config_revisions'
WHERE n.nspname='mini_price_fence_v2' AND c.relname='price_head_lock_cell'
