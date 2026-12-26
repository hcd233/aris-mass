-- 窗口和回执配对只在单个会话内计算，避免把整个时间窗的消息写入临时文件。
WITH scoped AS MATERIALIZED (?),
segments AS (
    SELECT s.id, s.name, summary.*
    FROM scoped s
    CROSS JOIN LATERAL (
        WITH positions AS MATERIALIZED (
            SELECT e.pos, e.value::bigint AS mid
            FROM json_array_elements_text(NULLIF(s.message_ids, 'null')::json)
                WITH ORDINALITY AS e(value, pos)
        ),
        shapes AS MATERIALIZED (
            SELECT m.id AS mid, j.role, NULLIF(j.tool_call_id, '') AS result_id,
                   CASE WHEN j.role = 'assistant' AND json_typeof(j.tool_calls) = 'array'
                        THEN ARRAY(SELECT NULLIF(c.id, '') FROM json_to_recordset(j.tool_calls) AS c(id text)
                                   ORDER BY NULLIF(c.id, ''))
                   END AS calls
            FROM (SELECT DISTINCT mid FROM positions) p
            JOIN messages m ON m.id = p.mid AND m.deleted_at = 0
            CROSS JOIN LATERAL json_to_record(m.message::json) AS j(role text, tool_call_id text, tool_calls json)
        ),
        -- 少一条消息就不能可靠地划分输入段或配对，不能把两个非相邻的动作拼起来。
        ordered AS (
            SELECT p.*, x.result_id, x.calls, x.role = 'user' AND x.result_id IS NULL AS question,
                   x.role = 'assistant' AS assistant,
                   x.role = 'tool' OR (x.role = 'user' AND x.result_id IS NOT NULL) AS receipt,
                   bool_and(x.role IS NOT NULL) OVER () AS complete
            FROM positions p LEFT JOIN shapes x USING (mid)
        ),
        marked AS (
            SELECT *, question AND NOT lag(question, 1, false) OVER w AS first_input,
                   max(pos) FILTER (WHERE question OR assistant) OVER w AS batch
            FROM ordered WHERE complete
            WINDOW w AS (ORDER BY pos ROWS UNBOUNDED PRECEDING)
        ),
        steps AS MATERIALIZED (
            SELECT *, count(*) FILTER (WHERE first_input) OVER (ORDER BY pos ROWS UNBOUNDED PRECEDING) AS seg
            FROM marked
        ),
        -- 回传归到最近的助手消息，遇到下一次提问或助手消息就截止。
        receipts AS (
            SELECT batch, array_agg(result_id ORDER BY result_id) AS ids
            FROM steps WHERE receipt GROUP BY batch
        ),
        turns AS (
            SELECT t.seg, t.mid, t.assistant, t.calls, coalesce(r.ids, ARRAY[]::text[]) AS ids,
                   coalesce(cardinality(t.calls), 0) AS n,
                   lag(t.mid) OVER (ORDER BY t.pos) AS prev_mid
            FROM steps t LEFT JOIN receipts r ON r.batch = t.pos
            WHERE t.seg > 0 AND (t.question OR t.assistant)
        )
        SELECT sum(n) AS calls,
               count(*) FILTER (WHERE n > 0) AS batches,
               count(*) FILTER (WHERE n > 1) AS multi,
               count(*) FILTER (WHERE n > 0 AND mid = prev_mid) AS repeats,
               count(*) FILTER (WHERE n > 0 AND n <> cardinality(ids)) AS count_diff,
               count(*) FILTER (WHERE n > 0 AND n = cardinality(ids)
                                AND (calls <> ids OR array_position(calls, NULL) IS NOT NULL)) AS id_diff
        FROM turns GROUP BY seg
        -- 仅捕获到用户输入的上下文没有回答，不能当成一次零工具回答。
        HAVING bool_or(assistant)
    ) summary
)
SELECT name, count(DISTINCT id) AS sessions, count(*) AS segments,
       count(DISTINCT id) FILTER (WHERE calls > 0) AS tool_sessions,
       count(*) FILTER (WHERE calls > 0) AS tool_segments,
       sum(calls) AS tool_calls, sum(batches) AS batches, sum(multi) AS multi_call_batches,
       percentile_disc(0.5) WITHIN GROUP (ORDER BY calls) AS p50,
       percentile_disc(0.9) WITHIN GROUP (ORDER BY calls) AS p90,
       sum(repeats) AS consecutive_repeats, sum(count_diff) AS count_mismatch_batches,
       sum(id_diff) AS id_mismatch_batches
FROM segments GROUP BY name ORDER BY sessions DESC, name
