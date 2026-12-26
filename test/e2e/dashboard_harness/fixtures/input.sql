CREATE TEMP TABLE sessions(id bigint PRIMARY KEY, api_key_id bigint, client_ua text, message_ids text, created_at timestamptz, updated_at timestamptz, deleted_at bigint DEFAULT 0) ON COMMIT DROP;
CREATE TEMP TABLE messages(id bigint PRIMARY KEY, message text, deleted_at bigint DEFAULT 0) ON COMMIT DROP;
CREATE TEMP TABLE agent_harness_rules(pattern text, name text) ON COMMIT DROP;
INSERT INTO agent_harness_rules VALUES ('p','short'),('pi/','Pi');
INSERT INTO messages(id,message) VALUES
 (1,'{"role":"user"}'),
 (2,'{"role":"assistant","tool_calls":[{"id":"a"},{"id":"b"}]}'),
 (3,'{"role":"tool","tool_call_id":"b"}'),
 (4,'{"role":"user","tool_call_id":"a"}'),
 (5,'{"role":"assistant"}'),
 (6,'{"role":"assistant","tool_calls":[{"id":"b"}]}'),
 (7,'{"role":"system"}'),
 (8,'{"role":"tool"}'),
 (9,'{"role":"assistant","tool_calls":[{}]}');
INSERT INTO sessions(id,api_key_id,client_ua,message_ids,created_at,updated_at) VALUES
 (1,11,'PI/1','[7,1,1,2,3,4,2,3,3,1,5]','2026-12-01','2026-12-02'),
 (1002,11,'pi/2','[1,6,1,6,3,5]','2026-12-02','2026-12-03'),
 (3,12,'unknown','[1,5]','2026-12-02','2026-12-02'),
 (4,11,'pi/1','[1,6,3,5]','2026-11-30','2026-12-02'),
 (5,11,'pi/1','[1,6,3,5]','2026-12-04','2026-12-04'),
 (6,11,'pi/1','[1,6,3,5]','2026-12-02','2026-12-04'),
 (7,11,'pi/1','[1,999,5]','2026-12-02','2026-12-02'),
 (9,13,'pi/3','[1,6,8,9,8,5]','2026-12-02','2026-12-02'),
 (10,14,'pi/3','[7,1,1]','2026-12-02','2026-12-02'),
 (11,14,'pi/3','[1,5,1]','2026-12-02','2026-12-02');
INSERT INTO sessions VALUES (8,11,'pi/1','[1,6,3,5]','2026-12-02','2026-12-02',1);
-- 把两段有效会话隔到不同批次。中间会话共用消息，但均为空、无回答或缺失消息。
-- 分位数必须跨批次汇总，单条不完整会话也不能让同批的其他会话失效。
INSERT INTO sessions(id,api_key_id,client_ua,message_ids,created_at,updated_at)
SELECT i,11,'pi/1',CASE i%5 WHEN 0 THEN NULL WHEN 1 THEN 'null' WHEN 2 THEN '[]'
                         WHEN 3 THEN '[1,1]' ELSE '[1,6,999,3]' END,
       '2026-12-02','2026-12-02'
FROM generate_series(20,276) AS i;
