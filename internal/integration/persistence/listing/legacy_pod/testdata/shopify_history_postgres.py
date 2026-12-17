"""Run with a newly created loopback PostgreSQL fixture cluster on port 46423."""
import ctypes as c
from hashlib import sha256
import json
from pathlib import Path
import struct
import uuid

lib = c.CDLL("libpq.so.5")
for name, restype, args in [
    ("PQconnectdb", c.c_void_p, [c.c_char_p]),
    ("PQstatus", c.c_int, [c.c_void_p]),
    ("PQerrorMessage", c.c_char_p, [c.c_void_p]),
    ("PQexec", c.c_void_p, [c.c_void_p, c.c_char_p]),
    ("PQexecParams", c.c_void_p, [c.c_void_p,c.c_char_p,c.c_int,c.c_void_p,c.POINTER(c.c_char_p),c.c_void_p,c.c_void_p,c.c_int]),
    ("PQresultStatus", c.c_int, [c.c_void_p]),
    ("PQgetvalue", c.c_char_p, [c.c_void_p,c.c_int,c.c_int]),
    ("PQclear", None, [c.c_void_p]),
    ("PQfinish", None, [c.c_void_p]),
]:
    fn = getattr(lib, name)
    fn.restype, fn.argtypes = restype, args

conn = lib.PQconnectdb(b"host=127.0.0.1 port=46423 user=issue398_owner dbname=postgres sslmode=disable connect_timeout=2")
assert lib.PQstatus(conn) == 0, lib.PQerrorMessage(conn).decode()
schema = "pod_gate_fixture_" + uuid.uuid4().hex

def run(sql, *args):
    sql = sql.replace("public.", schema + ".").encode()
    if args:
        data = (c.c_char_p * len(args))(*(str(x).encode() for x in args))
        result = lib.PQexecParams(conn, sql, len(args), None, data, None, None, 0)
    else:
        result = lib.PQexec(conn, sql)
    try:
        status = lib.PQresultStatus(result)
        assert status in (1, 2), lib.PQerrorMessage(conn).decode()
        return lib.PQgetvalue(result, 0, 0).decode() if status == 2 else None
    finally:
        lib.PQclear(result)

SQL = Path(__file__).resolve().parents[1].joinpath("shopify_history.sql").read_text()
org, merchant, finished = "org-a", "123", "70"
shop = "11111111-1111-4111-8111-111111111111"
another_shop = "22222222-2222-4222-8222-222222222222"
digest = "a"*64

def lookup(expected):
    got = run(SQL, org, merchant, finished, shop)
    assert got == expected, (got, expected)

def fixture_op(actor, imported, merchant_id=merchant):
    design = str(uuid.uuid4())
    op = {"Plan":{"Binding":{"MerchantID":merchant_id}},
          "Finished":{"MerchantID":merchant_id,"ID":finished,"OperationID":design,"EvidenceDigest":digest}}
    run("INSERT INTO public.product_pod_operations VALUES($1,$2,$3,$4,$5)", design, org, actor, actor+"-member", json.dumps(op))
    if imported is None:
        return design
    key = "sds_finished-"+imported
    run("INSERT INTO public.product_pod_commands VALUES($1,$2,$3,$4,'finished',$5)", org,actor,actor+"-member",design,json.dumps({"operationId":imported}))
    envelope = {"Identity":{"SourcePlatform":"sds"},
                "RawReference":{"ReferenceType":"sds_finished","ReferenceID":finished,"Metadata":{"operation_id":design,"design_digest":digest}},
                "Trace":{"SourceRunID":imported}}
    run("INSERT INTO public.product_source_publications VALUES($1,$2,$3,'sds_finished','v1',$4,1,$2,$5,$5,$5,convert_to($6,'UTF8'))", org, imported,key,actor,digest,json.dumps(envelope))
    run("INSERT INTO public.product_source_publication_receipts VALUES($1,$2,$3,'sds_finished','v1',$4,1,$2,$5,$5,$5)", org, imported,key,actor,digest)
    return design

def probe(name, expected, add):
    run("SAVEPOINT fixture")
    add()
    lookup(expected)
    run("ROLLBACK TO fixture")
    print("PASS",name)

try:
    run("BEGIN; CREATE SCHEMA " + schema + ";")
    run("""
      CREATE TABLE public.product_pod_operations(id uuid,organization_id text,actor_id text,member_id text,operation_json jsonb);
      CREATE TABLE public.product_pod_commands(organization_id text,actor_id text,member_id text,operation_id uuid,kind text,receipt_json jsonb);
      CREATE TABLE public.product_source_publications(organization_id text,publication_id text,product_key text,producer_kind text,producer_version text,actor_id text,catalog_version int,catalog_publication_id text,input_hash text,envelope_hash text,snapshot_hash text,envelope_json bytea);
      CREATE TABLE public.product_source_publication_receipts(organization_id text,publication_id text,product_key text,producer_kind text,producer_version text,actor_id text,catalog_version int,catalog_publication_id text,input_hash text,envelope_hash text,snapshot_hash text);
      CREATE TABLE public.listing_submission_execution_attempts(organization_id text,platform text,store_id text,subject_id text,status text);
      CREATE TABLE public.listing_submission_target_fences(organization_id text,platform text,store_id text,subject_id text);
      CREATE TABLE public.listing_submission_official_receipts(organization_id text,store_id uuid,subject_id text);
      CREATE TABLE public.listing_submission_official_intents(organization_id text,body_json jsonb);
    """)
    lookup("unresolved")
    print("PASS no matching authoritative operation")
    fixture_op("creator", str(uuid.uuid4()))
    imported = str(uuid.uuid4())
    design = fixture_op("another-actor",imported)
    key = "sds_finished-"+imported
    # Golden layout independent of PostgreSQL expression, matching
    # submission.ShopifyDraftTarget's big-endian byte-length contract.
    pieces = [org.encode(),shop.encode(),key.encode()]
    subject = "shopify-draft-"+sha256(b"".join(struct.pack(">Q",len(x))+x for x in pieces)).hexdigest()
    lookup("clear_in_current_schema")
    print("PASS two directly linked actors without an effect")
    probe("prepared intent without Acquire", "existing_effect", lambda: run(
        "INSERT INTO public.listing_submission_official_intents VALUES($1,$2)",org,
        json.dumps({"source":{"source":{"productKey":key}},"target":{"Platform":"shopify","StoreID":shop,"SubjectID":subject},"binding":{"platform":"shopify","shopify":{"shopKey":shop},"connection_revision":1}})))
    probe("older attempt unknown", "existing_effect", lambda: run(
        "INSERT INTO public.listing_submission_execution_attempts VALUES($1,'shopify',$2,$3,'outcome_unknown')",org,shop,subject))
    probe("older attempt success", "existing_effect", lambda: run(
        "INSERT INTO public.listing_submission_execution_attempts VALUES($1,'shopify',$2,$3,'succeeded')",org,shop,subject))
    probe("old target fence only", "existing_effect", lambda: run(
        "INSERT INTO public.listing_submission_target_fences VALUES($1,'shopify',$2,$3)",org,shop,subject))
    probe("old receipt only", "existing_effect", lambda: run(
        "INSERT INTO public.listing_submission_official_receipts VALUES($1,$2,$3)",org,shop,subject))
    probe("other store and other tenant", "clear_in_current_schema", lambda: (
        run("INSERT INTO public.listing_submission_execution_attempts VALUES($1,'shopify',$2,$3,'succeeded')",org,another_shop,subject),
        run("INSERT INTO public.listing_submission_execution_attempts VALUES($1,'shopify',$2,$3,'succeeded')","org-b",shop,subject)))
    probe("broken receipt link", "unresolved", lambda: run("DELETE FROM public.product_source_publication_receipts WHERE publication_id=$1",imported))
    probe("source without original import command", "unresolved", lambda: run("DELETE FROM public.product_pod_commands WHERE operation_id=$1",design))
    probe("changed frozen digest", "unresolved", lambda: run(
        "UPDATE public.product_pod_operations SET operation_json=jsonb_set(operation_json,'{Finished,EvidenceDigest}','\"bad\"') WHERE id=$1",design))
finally:
    run("ROLLBACK")
    lib.PQfinish(conn)
