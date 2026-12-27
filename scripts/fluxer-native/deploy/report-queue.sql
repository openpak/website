-- Run as the table owner. Grant SELECT separately to a dedicated reviewer.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL search_path = pg_catalog;
SET LOCAL lock_timeout = '2s';
CREATE OR REPLACE VIEW public.openpak_pending_message_reports
WITH (security_barrier = true) AS
WITH pending AS (
  SELECT row_data AS r,
         row_data #>> '{report_id,value}' AS receipt,
         row_data #>> '{reported_message_id,value}' AS message,
         row_data #>> '{reported_channel_id,value}' AS channel,
         row_data #>> '{reported_user_id,value}' AS author
  FROM public.fluxer_kv
  WHERE table_name = 'iar_submissions'
    AND row_data->>'report_type' = '0'
    AND row_data->>'status' = '0'
    AND row_data->>'resolved_at' IS NULL
), classified AS (
  SELECT row_number() OVER () AS row_number_id,
         CASE WHEN receipt ~ '^[1-9][0-9]{0,19}$' THEN receipt::numeric END AS report_id,
         CASE WHEN message ~ '^[1-9][0-9]{0,19}$'
               AND channel ~ '^[1-9][0-9]{0,19}$'
               AND author ~ '^[1-9][0-9]{0,19}$'
              THEN ARRAY[channel,message,author] END AS target,
         CASE WHEN r->>'category' IN ('child_safety','self_harm','underage_user','violent_content','doxxing')
                OR r->>'reason' = 'wellbeing_concern' THEN 2
              WHEN r->>'category' = 'spam' AND r->>'reason' IS NULL
                AND jsonb_typeof(r->'message_context') = 'array'
                AND r #>> '{message_context,0,message_id,value}' = message
                AND r #>> '{message_context,0,author_id,value}' = author
                AND r #> '{message_context,1}' IS NULL THEN 0
              ELSE 1 END AS severity
  FROM pending
), incidents AS (
  -- Incomplete targets must never merge unrelated reports.
  SELECT min(report_id) AS first_report_id, count(*) AS pending_reports,
         max(CASE WHEN target IS NULL OR report_id IS NULL
                  THEN greatest(severity,1) ELSE severity END) AS priority
  FROM classified
  GROUP BY target, CASE WHEN target IS NULL THEN row_number_id END
)
SELECT first_report_id, pending_reports,
       CASE priority WHEN 2 THEN 'urgent' WHEN 1 THEN 'review' ELSE 'standard' END AS queue
FROM incidents;
REVOKE ALL ON public.openpak_pending_message_reports FROM PUBLIC;
COMMIT;
