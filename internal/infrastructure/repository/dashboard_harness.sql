-- 仅在同一批会话内复用已解析的消息，避免为整个时间窗保留所有中间行。
WITH scoped AS MATERIALIZED (?),
batches AS (
    SELECT array_agg(id ORDER BY id) AS ids, array_agg(message_ids ORDER BY id) AS message_ids
    -- 每批至多 128 个会话。两个数组同序并保留空值，展开时位置一一对应。
    FROM (
        SELECT id, message_ids, (row_number() OVER (ORDER BY id) - 1) / 128 AS bucket
        FROM scoped
    ) s
    GROUP BY bucket
),
segments AS (
    SELECT summary.*
    FROM batches b
    CROSS JOIN LATERAL (
        WITH positions AS MATERIALIZED (
            SELECT s.id, e.pos, e.value::bigint AS mid
            FROM unnest(b.ids, b.message_ids) AS s(id, message_ids)
            CROSS JOIN LATERAL json_array_elements_text(NULLIF(s.message_ids, 'null')::json)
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
                   bool_and(x.role IS NOT NULL) OVER (PARTITION BY p.id) AS complete
            FROM positions p LEFT JOIN shapes x USING (mid)
        ),
        marked AS (
            SELECT *, question AND NOT lag(question, 1, false) OVER w AS first_input,
                   max(pos) FILTER (WHERE question OR assistant) OVER w AS batch
            FROM ordered WHERE complete
            WINDOW w AS (PARTITION BY id ORDER BY pos ROWS UNBOUNDED PRECEDING)
        ),
        steps AS MATERIALIZED (
            SELECT *, count(*) FILTER (WHERE first_input) OVER w AS seg
            FROM marked
            WINDOW w AS (PARTITION BY id ORDER BY pos ROWS UNBOUNDED PRECEDING)
        ),
        -- 回传归到最近的助手消息，遇到下一次提问或助手消息就截止。
        receipts AS (
            SELECT id, batch, array_agg(result_id ORDER BY result_id) AS ids
            FROM steps WHERE receipt GROUP BY id, batch
        ),
        turns AS (
            SELECT s.id, s.seg, s.mid, s.assistant, s.calls, coalesce(r.ids, ARRAY[]::text[]) AS ids,
                   coalesce(cardinality(s.calls), 0) AS n,
                   lag(s.mid) OVER (PARTITION BY s.id ORDER BY s.pos) AS prev_mid
            FROM steps s LEFT JOIN receipts r ON r.id = s.id AND r.batch = s.pos
            WHERE s.seg > 0 AND (s.question OR s.assistant)
        )
        SELECT id, sum(n) AS calls,
               count(*) FILTER (WHERE n > 0) AS batches,
               count(*) FILTER (WHERE n > 1) AS multi,
               count(*) FILTER (WHERE n > 0 AND mid = prev_mid) AS repeats,
               count(*) FILTER (WHERE n > 0 AND n <> cardinality(ids)) AS count_diff,
               count(*) FILTER (WHERE n > 0 AND n = cardinality(ids)
                                AND (calls <> ids OR array_position(calls, NULL) IS NOT NULL)) AS id_diff
        FROM turns GROUP BY id, seg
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
FROM segments JOIN scoped USING (id) GROUP BY name ORDER BY sessions DESC, name
