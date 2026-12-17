package assetpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"gorm.io/gorm"
)

// The trigger takes the pre-existing Begin lock even for old clients that do
// not know this table. VOLATILE gives the check a fresh READ COMMITTED
// snapshot after acquiring the lock. Other snapshot levels fail closed.
const galleryRetireGuardBody = `
BEGIN
 IF current_setting('transaction_isolation') <> 'read committed' THEN
  RAISE EXCEPTION USING ERRCODE='0A000',MESSAGE='gallery write requires read committed';
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended(concat_ws(chr(31),'product-chat-gallery-v1',NEW.tenant_id,NEW.actor_id,NEW.member_id,NEW.conversation_id,NEW.message_id),0));
 IF EXISTS(SELECT 1 FROM public.product_chat_gallery_retirements
  WHERE tenant_id=NEW.tenant_id AND actor_id=NEW.actor_id AND member_id=NEW.member_id AND
        conversation_id=NEW.conversation_id AND message_id=NEW.message_id AND action_id=NEW.action_id) THEN
  RETURN NULL;
 END IF;
 RETURN NEW;
END;
`

// No direct table rights are granted to the application runtime. The checked
// application validates the user, current original and the old preview hashes
// before calling this Asset-owned operation. The database arbitrates only
// same-scope action existence and the unchanged predecessor/revision.
const galleryRetireWriteBody = `
DECLARE
 row_head public.product_chat_gallery_deliveries%ROWTYPE;
 marker public.product_chat_gallery_retirements%ROWTYPE;
 actual_parent text;
BEGIN
 IF session_user <> 'supply_asset_runtime' OR current_setting('transaction_isolation') <> 'read committed' THEN
  RETURN false;
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended(concat_ws(chr(31),'product-chat-gallery-v1',t,a,m,c,msg),0));
 LOCK TABLE public.product_chat_gallery_deliveries IN ROW EXCLUSIVE MODE;
 IF NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid='public.product_chat_gallery_deliveries'::regclass
  AND tgfoid='public.enforce_chat_gallery_retirement()'::regprocedure AND
  tgname='guard_chat_gallery_retirements' AND tgtype=7 AND tgenabled='A' AND tgqual IS NULL) THEN
  RETURN false;
 END IF;
 IF EXISTS(SELECT 1 FROM public.product_chat_gallery_deliveries
  WHERE tenant_id=t AND actor_id=a AND member_id=m AND conversation_id=c AND message_id=msg AND action_id=k) THEN
  RETURN false;
 END IF;
 SELECT * INTO marker FROM public.product_chat_gallery_retirements
  WHERE tenant_id=t AND actor_id=a AND member_id=m AND conversation_id=c AND message_id=msg AND action_id=k;
 IF FOUND THEN
  RETURN marker.basis_digest=b AND marker.request_hash=h;
 END IF;
 SELECT * INTO row_head FROM public.product_chat_gallery_deliveries
  WHERE tenant_id=t AND actor_id=a AND member_id=m AND conversation_id=c AND message_id=msg
  ORDER BY revision DESC LIMIT 1;
 IF FOUND THEN
  IF row_head.revision<>rev OR row_head.state='pending' THEN RETURN false; END IF;
  IF row_head.state IN ('closed','quota_rejected','source_changed') THEN
   actual_parent:=COALESCE(row_head.payload_json::jsonb->>'parentActionId','');
  ELSE
   actual_parent:=row_head.action_id;
  END IF;
 ELSE
  IF rev<>0 THEN RETURN false; END IF;
  actual_parent:='';
 END IF;
 IF actual_parent<>parent THEN RETURN false; END IF;
 INSERT INTO public.product_chat_gallery_retirements
  (tenant_id,actor_id,member_id,conversation_id,message_id,action_id,basis_digest,request_hash)
  VALUES (t,a,m,c,msg,k,b,h);
 RETURN true;
END;
`

const galleryRetireWriteSignature = "public.record_chat_gallery_retirement(text,text,text,text,text,text,text,text,text,bigint)"
const galleryRetireGuardSignature = "public.enforce_chat_gallery_retirement()"

// InstallChatGalleryRetirement is invoked only by the explicit Asset owner
// installer. Do not replace unknown existing objects and never remove an
// installed fence on app rollback: an older writer may still be retrying.
func InstallChatGalleryRetirement(ctx context.Context, db *gorm.DB) error {
	if VerifyChatGallerySchema(ctx, db) != nil {
		return asset.ErrRepositoryUnavailable
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var safe, anyObject bool
		if tx.Raw(`SELECT current_schema()='public' AND current_user=session_user AND current_user<>'supply_asset_runtime'
AND (SELECT relowner FROM pg_class WHERE oid='public.product_chat_gallery_deliveries'::regclass)=(SELECT oid FROM pg_roles WHERE rolname=current_user)
AND EXISTS(SELECT 1 FROM pg_roles r WHERE rolname='supply_asset_runtime' AND rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=r.oid))`).Scan(&safe).Error != nil || !safe {
			return asset.ErrRepositoryUnavailable
		}
		if tx.Raw(`SELECT to_regclass('public.product_chat_gallery_retirements') IS NOT NULL
 OR to_regprocedure(?) IS NOT NULL OR to_regprocedure(?) IS NOT NULL
 OR EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid='public.product_chat_gallery_deliveries'::regclass AND tgname='guard_chat_gallery_retirements')`,
			galleryRetireGuardSignature, galleryRetireWriteSignature).Scan(&anyObject).Error != nil {
			return asset.ErrRepositoryUnavailable
		}
		if anyObject {
			return verifyChatGalleryRetirement(tx)
		}
		statements := []string{
			`CREATE TABLE public.product_chat_gallery_retirements (
tenant_id varchar(128) NOT NULL, actor_id varchar(128) NOT NULL, member_id varchar(128) NOT NULL,
conversation_id varchar(36) NOT NULL, message_id varchar(36) NOT NULL, action_id varchar(36) NOT NULL,
basis_digest text NOT NULL CHECK(basis_digest ~ '^[0-9a-f]{64}$'), request_hash text NOT NULL CHECK(request_hash ~ '^[0-9a-f]{64}$'),
recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
PRIMARY KEY(tenant_id,actor_id,member_id,conversation_id,message_id,action_id))`,
			"CREATE FUNCTION " + galleryRetireGuardSignature + " RETURNS trigger LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path=pg_catalog, pg_temp AS $guard$" + galleryRetireGuardBody + "$guard$",
			"CREATE FUNCTION public.record_chat_gallery_retirement(t text,a text,m text,c text,msg text,k text,b text,h text,parent text,rev bigint) RETURNS boolean LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path=pg_catalog, pg_temp AS $mark$" + galleryRetireWriteBody + "$mark$",
			"REVOKE ALL ON TABLE public.product_chat_gallery_retirements FROM PUBLIC,supply_asset_runtime",
			"REVOKE ALL ON FUNCTION " + galleryRetireGuardSignature + " FROM PUBLIC,supply_asset_runtime",
			"REVOKE ALL ON FUNCTION " + galleryRetireWriteSignature + " FROM PUBLIC,supply_asset_runtime",
			"GRANT EXECUTE ON FUNCTION " + galleryRetireWriteSignature + " TO supply_asset_runtime",
			"CREATE TRIGGER guard_chat_gallery_retirements BEFORE INSERT ON public.product_chat_gallery_deliveries FOR EACH ROW EXECUTE FUNCTION " + galleryRetireGuardSignature,
			"ALTER TABLE public.product_chat_gallery_deliveries ENABLE ALWAYS TRIGGER guard_chat_gallery_retirements",
		}
		for _, q := range statements {
			if tx.Exec(q).Error != nil {
				return asset.ErrRepositoryUnavailable
			}
		}
		return verifyChatGalleryRetirement(tx)
	})
}

func verifyChatGalleryRetirement(db *gorm.DB) error {
	var ok bool
	query := `WITH marker AS (SELECT * FROM pg_class WHERE oid=to_regclass('public.product_chat_gallery_retirements') AND relkind='r'),
 original AS (SELECT * FROM pg_class WHERE oid=to_regclass('public.product_chat_gallery_deliveries')),
 guard AS (SELECT * FROM pg_proc WHERE oid=to_regprocedure(?)),
 writer AS (SELECT * FROM pg_proc WHERE oid=to_regprocedure(?))
 SELECT EXISTS(SELECT 1 FROM marker m,original o,guard g,writer w
 WHERE m.relowner=o.relowner AND g.proowner=o.relowner AND w.proowner=o.relowner
 AND pg_get_userbyid(o.relowner)<>'supply_asset_runtime'
 AND g.prosrc=? AND w.prosrc=? AND g.prosecdef AND w.prosecdef AND g.provolatile='v' AND w.provolatile='v'
 AND g.proconfig=ARRAY['search_path=pg_catalog, pg_temp'] AND w.proconfig=ARRAY['search_path=pg_catalog, pg_temp']
 AND has_function_privilege('supply_asset_runtime',w.oid,'EXECUTE')
 AND NOT has_function_privilege('supply_asset_runtime',g.oid,'EXECUTE')
 AND NOT has_table_privilege('supply_asset_runtime',m.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
 AND NOT has_any_column_privilege('supply_asset_runtime',m.oid,'SELECT,INSERT,UPDATE,REFERENCES')
 AND NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid=m.oid AND NOT tgisinternal)
 AND (SELECT array_agg(attname::text ORDER BY attnum) FROM pg_attribute WHERE attrelid=m.oid AND attnum>0 AND NOT attisdropped)
   =ARRAY['tenant_id','actor_id','member_id','conversation_id','message_id','action_id','basis_digest','request_hash','recorded_at']
 AND NOT EXISTS(SELECT 1 FROM aclexplode(COALESCE(w.proacl,acldefault('f',w.proowner))) x WHERE x.grantee=0)
 AND EXISTS(SELECT 1 FROM pg_trigger tr WHERE tr.tgrelid=o.oid AND tr.tgfoid=g.oid
  AND tr.tgname='guard_chat_gallery_retirements' AND tr.tgtype=7 AND tr.tgenabled='A' AND tr.tgqual IS NULL)
 AND EXISTS(SELECT 1 FROM pg_constraint c WHERE c.conrelid=m.oid AND c.contype='p' AND c.convalidated AND NOT c.condeferrable
  AND pg_get_constraintdef(c.oid)='PRIMARY KEY (tenant_id, actor_id, member_id, conversation_id, message_id, action_id)'))`
	if db.Raw(query, galleryRetireGuardSignature, galleryRetireWriteSignature, galleryRetireGuardBody, galleryRetireWriteBody).Scan(&ok).Error != nil || !ok {
		return asset.ErrGalleryRetirementUnavailable
	}
	return nil
}

func (r *ChatGalleryRepository) RetireGallery(ctx context.Context, scope asset.GalleryScope, in asset.GalleryRetirementRecord) error {
	if !scope.Valid() || !in.Valid() {
		return asset.ErrGalleryInput
	}
	db := r.db.WithContext(ctx)
	if err := verifyChatGalleryRetirement(db); err != nil {
		return err
	}
	var resolved bool
	if err := db.Raw("SELECT public.record_chat_gallery_retirement(?,?,?,?,?,?,?,?,?,?)",
		scope.TenantID, scope.ActorID, scope.MemberID, scope.ConversationID, scope.MessageID, in.ActionID,
		in.BasisDigest, in.RequestHash, in.ParentActionID, in.ExpectedRevision).Scan(&resolved).Error; err != nil {
		return asset.ErrGalleryRetirementUnavailable
	}
	if !resolved {
		return asset.ErrGalleryChanged
	}
	return nil
}
