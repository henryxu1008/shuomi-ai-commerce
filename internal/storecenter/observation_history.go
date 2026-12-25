package storecenter

import (
	"context"
	"errors"
)

// RetainedShopifyObservationHistoryCapabilities admits the installed
// read-only observation boundary, without restoring worker authority.
func RetainedShopifyObservationHistoryCapabilities() RuntimeCapabilities {
	return RuntimeCapabilities{Shopify: true, ShopifyStartedInstallation: true, OperationsCockpit: true, ObservationHistory: true}
}

func inspectObservationHistory(ctx context.Context, q coreSchemaQueryer) (bool, error) {
	const schema = "store_observations"
	if err := verifyRetainedCapabilityStructure(ctx, q, schema, retainedObservationsContract); err != nil {
		return false, err
	}
	if err := verifyClosedMaintenanceACL(ctx, q, schema); err != nil {
		return false, err
	}
	var safe, usage bool
	var reads int
	err := q.QueryRowContext(ctx, `WITH objects AS (
 SELECT oid,relacl,relkind FROM pg_class WHERE relnamespace='store_observations'::regnamespace
 ), grants AS (
 SELECT a.* FROM objects c CROSS JOIN LATERAL aclexplode(c.relacl) a WHERE a.grantee='store_center_runtime'::regrole
 )
 SELECT current_schemas(false)=ARRAY['public']::name[] AND
 (SELECT nspowner='store_center_owner'::regrole FROM pg_namespace WHERE nspname='store_observations')
 AND NOT EXISTS (SELECT 1 FROM pg_namespace n CROSS JOIN LATERAL aclexplode(n.nspacl) a
 WHERE n.nspname='store_observations' AND a.grantee='store_center_runtime'::regrole AND (a.is_grantable OR a.privilege_type<>'USAGE'))
 AND NOT EXISTS (SELECT 1 FROM grants WHERE is_grantable OR privilege_type<>'SELECT')
 AND NOT EXISTS (SELECT 1 FROM pg_rewrite WHERE ev_class IN (SELECT oid FROM objects))
 AND NOT EXISTS (SELECT 1 FROM pg_policy WHERE polrelid IN (SELECT oid FROM objects))
 AND NOT EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid IN (SELECT oid FROM objects) OR inhparent IN (SELECT oid FROM objects)),
 has_schema_privilege('store_center_runtime','store_observations','USAGE'),
 (SELECT count(*) FROM objects WHERE relkind='r' AND has_table_privilege('store_center_runtime',oid,'SELECT'))`).Scan(&safe, &usage, &reads)
	if err != nil {
		return false, err
	}
	if !safe || !(usage && reads == 4 || !usage && reads == 0) {
		return false, errors.New("observation history schema or grants differ")
	}
	if err = q.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM ONLY store_observations.syncs WHERE status IN ('pending','running'))`).Scan(&safe); err != nil {
		return false, err
	}
	if !safe {
		return false, errors.New("observation history cannot take over unfinished work")
	}
	return usage, nil
}
