-- Only for an isolated restore of the 2026.1215.203449 schema.
\set ON_ERROR_STOP on
\if :{?isolated_restore}
\else
  \set isolated_restore false
\endif
\if :isolated_restore
BEGIN;
DO $$
DECLARE changed integer;
BEGIN
UPDATE fluxer_kv SET row_data=jsonb_set(row_data,'{value}',to_jsonb(((row_data->>'value')::jsonb || jsonb_build_object('branding', ((row_data->>'value')::jsonb->'branding') || jsonb_build_object(
'product_name','OpenPak Community','theme_color','#505789',
'icon_url','https://openpak.org/static/clients/openpak-community.png',
'favicon_url','https://openpak.org/static/clients/openpak-community.png'
)))::text))
WHERE table_name='instance_configuration' AND row_data->>'key'='app_public_config'
AND jsonb_typeof((row_data->>'value')::jsonb->'branding')='object';
GET DIAGNOSTICS changed = ROW_COUNT;
IF changed <> 1 THEN RAISE EXCEPTION 'Missing or ambiguous Community settings'; END IF;
UPDATE fluxer_kv SET row_data=jsonb_set(row_data,'{value}','"true"'::jsonb)
WHERE table_name='instance_configuration' AND row_data->>'key'='sso_enforced'
AND row_data->>'value' IN ('false','true');
GET DIAGNOSTICS changed = ROW_COUNT;
IF changed <> 1 THEN RAISE EXCEPTION 'Unexpected sign-in settings'; END IF;
END $$;
COMMIT;
\else
  \echo 'Refusing to edit a database without isolated_restore=yes'
  \quit 1
\endif
