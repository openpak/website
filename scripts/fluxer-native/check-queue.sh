#!/usr/bin/env bash
# Requires a disposable empty database with permission to create roles.
set -euo pipefail
cd "$(dirname "$0")"
actual=$(psql -XAtq -v ON_ERROR_STOP=1 "$@" <<'SQL'
CREATE TABLE public.fluxer_kv(table_name text, row_data jsonb);
CREATE ROLE queue_test_reader NOLOGIN;
\ir deploy/report-queue.sql
GRANT USAGE ON SCHEMA public TO queue_test_reader;
GRANT SELECT ON public.openpak_pending_message_reports TO queue_test_reader;
INSERT INTO public.fluxer_kv
SELECT 'iar_submissions', jsonb_build_object(
  'report_type',kind,'status',status,'category',category,
  'report_id',jsonb_build_object('value',id::text),
  'reported_channel_id',jsonb_build_object('value',channel::text),
  'reported_user_id',jsonb_build_object('value',author::text),
  'reported_message_id',jsonb_build_object('value','123'),
  'reporter_email','private','message_context',jsonb_build_array(jsonb_build_object(
     'content','private','author_id',jsonb_build_object('value',author::text),
     'message_id',jsonb_build_object('value','123'))))
FROM (VALUES
 (9,0,0,'spam',1,1),(10,0,0,'self_harm',1,1),
 (11,0,0,'spam',2,1),(12,0,0,'unknown',1,2),
 (13,0,1,'child_safety',2,1),(14,1,0,'child_safety',2,1),
 (15,0,0,'spam',NULL,1),(16,0,0,'spam',NULL,1),
 (17,0,0,'spam',3,1),(18,0,0,'spam',3,1)
) v(id,kind,status,category,channel,author);
UPDATE public.fluxer_kv SET row_data=jsonb_set(row_data,'{message_context}','[]')
WHERE row_data #>> '{report_id,value}'='18';
SET ROLE queue_test_reader;
SELECT has_table_privilege('public.fluxer_kv','SELECT'),
       has_table_privilege('public.openpak_pending_message_reports','UPDATE');
SELECT * FROM public.openpak_pending_message_reports ORDER BY first_report_id;
RESET ROLE;
UPDATE public.fluxer_kv SET row_data=jsonb_set(row_data,'{status}','1')
WHERE row_data #>> '{report_id,value}'='10';
SET ROLE queue_test_reader;
SELECT * FROM public.openpak_pending_message_reports WHERE first_report_id=9;
SQL
)
diff -u - <(echo "$actual") <<'EXPECTED'
f|f
9|2|urgent
11|1|standard
12|1|review
15|1|review
16|1|review
17|2|review
9|1|standard
EXPECTED
