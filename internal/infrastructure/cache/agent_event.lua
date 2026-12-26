local r = ARGV[5]
local t, stream = taskKey(r), prefix..'events:'..r
if boot == '' or redis.call('HGET',t,'machineId') ~= id then return {'missing'} end
if boot ~= ARGV[3] or redis.call('HGET',t,'boot') ~= boot then return {'conflict'} end
if get('key') ~= ARGV[4] or (op ~= 'prune' and revoked()) then return {'denied'} end
settle(false)
if not online then return {'conflict'} end

local v = redis.call('HMGET',t,'action','harness','workspaceId','sessionId','state','lastSeq','boundTitle','userMessageId')
local action,h,w,s,state,last = v[1],v[2],v[3],v[4],v[5],tonumber(v[6])
local retired = prefix..'archived:'..r

-- 索引已在归档时整体移走。每轮只摘除有限数量的流，内存由 Redis 异步回收。
local function reply()
    if action == 'archive' and state == 'succeeded' then
        for _,old in ipairs(redis.call('ZRANGE',retired,0,63)) do
            redis.call('ZREM',retired,old)
            if redis.call('HGET',taskKey(old),'machineId') == id and not readable(old) then
                redis.call('UNLINK',prefix..'events:'..old)
                release(old)
            end
        end
        if redis.call('ZCARD',retired) > 0 then return {'prune'} end
    end
    return {'ok',tostring(last),state}
end
if op == 'prune' then return reply() end
if not readable(r) then return {'missing'} end
if state == 'queued' then return {'conflict'} end
if redis.call('HGET',t,'limitBatch') == ARGV[8] then return reply() end

local maxBytes, maxRecords = tonumber(ARGV[6]), tonumber(ARGV[7])
local bytes = tonumber(redis.call('HGET',usage,r)) or 0
local pending, extra, nextSeq = {}, 0, last+1
local session, title = s, v[7] or ''
local userMessage = v[8]
local terminal, over = nil, false

-- 同一任务内按消息和块定位，摘要不保留原生标识。数值表示思考块当前的 UTF-8 字节数。
local parts = {}
local function checkPart(message,data)
    if protocol ~= '2' then return 'invalid' end
    -- 旧 delta 隐含同消息 ID 的首个 text 块，和结构化块共用身份校验。
    local event = data and cjson.decode(data)
    local part = event and event.part or {id=message,type='text'}
    local field = 'part:'..redis.sha1hex(message..'\0'..part.id)
    local prior = parts[field] or redis.call('HGET',t,field)
    local value = part.type
    if value == 'reasoning' then
        if prior and not tonumber(prior) then return 'conflict' end
        value = #part.text
        if event.op == 'append' then value = value + (tonumber(prior) or 0) end
        if value > 16*1024 then return 'invalid' end
    else
        if value == 'tool' then value = 'tool:'..redis.sha1hex(part.callId) end
        if prior and prior ~= value then return 'conflict' end
    end
    parts[field] = value
end

-- 先模拟整批，重复前缀只比较摘要，不重演状态迁移。任何冲突都不能留下部分写入。
for i=14,#ARGV,8 do
    local seq,kind,sid,reason,name,digest,data = tonumber(ARGV[i]),ARGV[i+1],ARGV[i+2],ARGV[i+3],ARGV[i+4],ARGV[i+5],ARGV[i+6]
    local message = ARGV[i+7]
    if seq <= last then
        if redis.call('HGET',t,'seq:'..seq) ~= digest then return {'conflict'} end
    else
        if seq ~= nextSeq or terminal or state ~= 'running' then return {'conflict'} end
        nextSeq = nextSeq+1
        local done = kind == 'done'
        if (done or kind == 'error') and cjson.decode(data).routedModel
            and (protocol ~= '2' or (action ~= 'create' and action ~= 'send')) then return {'conflict'} end
        if kind == 'error' then
            terminal = 'error'
        elseif done then
            if session == '' or sid ~= session then return {'conflict'} end
            if action == 'history' and seq ~= 2 or action == 'send' and seq < 3
                or action == 'create' and not userMessage then return {'conflict'} end
            if action == 'archive' then
                data = cjson.encode({taskId=r,seq=seq,type='done',sessionId=sid})
            end
            if name ~= '' then title = name end
            terminal = 'done'
        elseif kind == 'history' then
            if (action ~= 'history' and action ~= 'send') or seq ~= 1 then return {'conflict'} end
            if protocol ~= '2' then
                for _,item in ipairs(cjson.decode(data).messages) do
                    if item.parts then return {'invalid'} end
                end
            end
        elseif kind == 'user' then
            if (action ~= 'create' and action ~= 'send') or userMessage or (action == 'send' and seq ~= 2) then
                return {'conflict'}
            end
            userMessage = message
        elseif kind == 'bound' then
            if action ~= 'create' or session ~= '' then return {'conflict'} end
            session, title = sid, name
        elseif not userMessage or ((kind == 'delta' or kind == 'part') and userMessage == message) then
            return {'conflict'}
        elseif kind == 'part' or (kind == 'delta' and protocol == '2') then
            local err = checkPart(message,kind == 'part' and data)
            if err then return {err} end
        end
        if not terminal and (seq > maxRecords or bytes+extra+#data > maxBytes) then over = true end
        if not over then
            extra = extra+#data
            table.insert(pending,{seq=seq,kind=kind,sid=sid,reason=reason,title=name,digest=digest,data=data})
        end
    end
end

if #pending == 0 and not over then return reply() end
if (tonumber(redis.call('ZSCORE',active,r)) or 0) <= now then return {'conflict'} end
if s ~= '' and redis.call('GET',prefix..'lock:'..target(h,w,s)) ~= r then return {'conflict'} end
if redis.call('XLEN',stream) ~= last then return {'conflict'} end
if s == '' and session ~= '' then
    if redis.call('HEXISTS',t,'archived:'..session) == 1 then
        -- 迟到的绑定才暴露出归档前的正文属于哪个会话。只保留无正文的失败回执。
        redis.call('HSET',t,'revoked',1)
        redis.call('UNLINK',stream)
        release(r)
        finish(r,'failed','target_changed')
        return {'conflict'}
    end
    if redis.call('EXISTS',prefix..'lock:'..target(h,w,session)) == 1 then return {'conflict'} end
    local existing = redis.call('HGET',get(h..':catalog'),'session:'..session)
    if existing and cjson.decode(existing).workspaceId ~= w then return {'conflict'} end
end

-- 只把目标页交给 Go 生成覆盖项。重入时重查整批和版本，避免并发上报或另一会话更新丢失。
local change = terminal == 'done' and action ~= 'history' and not over
local catalog = get(h..':catalog')
local preference, catalogBytes = '', nil
if change then
    if catalog == '' then return {'conflict'} end
    local input = cjson.decode(redis.call('HGET',t,'input'))
    if input.modelKey or input.followNative then
        preference = cjson.encode({modelKey=input.modelKey,effort=input.effort,followNative=input.followNative})
    end
    if ARGV[9] ~= catalog then
        local summary = get(h..':summary')
        local part = redis.call('HGET',catalog,'part:'..session)
        if not part and action == 'create' then
            -- 只比较已有页的长度，最多 128 次；不把整份清单读到 Lua 或传回 Go。
            local smallest
            for i=0,cjson.decode(summary).parts-1 do
                local size = redis.call('HSTRLEN',catalog,'page:'..i)
                if not smallest or size < smallest then part,smallest = tostring(i),size end
            end
        end
        local page = redis.call('HGET',catalog,'page:'..(part or '0'))
        if not page then return {'conflict'} end
        if title == '' and (action == 'create' or action == 'rename') then
            title = input.title or ''
        end
        return {'patch',action,h,w,session,catalog,summary,page,title,tostring(now),
            tostring(redis.call('HEXISTS',catalog,'workspace:'..w)),preference}
    end
    if ARGV[13] == '' then
        -- 仅溢出时由 Go 重建独立候选，完整版本自带目标页和所有成员索引。
        if redis.call('HLEN',KEYS[3]) ~= tonumber(ARGV[11]) then return {'conflict'} end
    else
        if redis.call('EXISTS',KEYS[3]) == 1 then return {'conflict'} end
        catalogBytes = tonumber(redis.call('HGET',catalog,'bytes'))
        if catalogBytes then
            catalogBytes = catalogBytes + #ARGV[11] - redis.call('HSTRLEN',catalog,'page:'..ARGV[13])
            if catalogBytes > 16*1024*1024 then return {'invalid'} end
        end
    end
end

if not over then
    for field,value in pairs(parts) do redis.call('HSET',t,field,value) end
end
for _,e in ipairs(pending) do
    if e.kind == 'bound' then
        local suffix = target(h,w,e.sid)
        redis.call('SET',prefix..'lock:'..suffix,r,'PX',leaseMs)
        redis.call('SET',prefix..'latest:'..suffix,r)
        redis.call('HSET',t,'sessionId',e.sid,'boundTitle',e.title)
    elseif e.kind == 'user' then
        redis.call('HSET',t,'userMessageId',userMessage)
    end
    redis.call('XADD',stream,e.seq..'-0','data',e.data)
    redis.call('HSET',t,'seq:'..e.seq,e.digest)
    last = e.seq
end
charge(r,extra)
redis.call('HSET',t,'lastSeq',last,'updatedAt',now)
if over then
    redis.call('HSET',t,'limitBatch',ARGV[8])
    failTask(r,'output_limit')
    state, last = 'failed', last+1
elseif terminal == 'error' then
    local reason = pending[#pending].reason
    state = reason == 'interrupted' and 'interrupted' or 'failed'
    finish(r,state,reason)
elseif terminal == 'done' then
    if change then
        if ARGV[13] == '' then
            redis.call('PEXPIRE',KEYS[3],redis.call('PTTL',m))
            redis.call('UNLINK',catalog)
        else
            redis.call('RENAME',catalog,KEYS[3])
            redis.call('HSET',KEYS[3],'page:'..ARGV[13],ARGV[11])
            if catalogBytes then redis.call('HSET',KEYS[3],'bytes',catalogBytes) end
        end
        local web = webPreference(h,w,session)
        if preference ~= '' then redis.call('HSET',m,web,preference) end
        if ARGV[12] ~= '' then
            redis.call('HSET',KEYS[3],'session:'..session,ARGV[12],'part:'..session,ARGV[13])
        elseif action == 'archive' then
            redis.call('HDEL',m,web)
            redis.call('HDEL',KEYS[3],'session:'..session,'part:'..session)
        end
        redis.call('HSET',m,h..':catalog',KEYS[3],h..':summary',ARGV[10])
        redis.call('HDEL',m,h..':content',h..':contentKey')
        redis.call('HINCRBY',m,h..':revision',1)
    end
    state = 'succeeded'
    finish(r,state)
    if action == 'archive' then
        -- 扫描可能先于 bound 发现会话。只标记此刻同目标范围内尚未绑定的 create，随任务到期。
        for _,other in ipairs(redis.call('ZRANGE',active,0,maxTasks-1)) do
            local k = taskKey(other)
            local c = redis.call('HMGET',k,'action','harness','workspaceId','sessionId')
            if c[1] == 'create' and c[2] == h and c[3] == w and c[4] == '' then
                redis.call('HSET',k,'archived:'..s,1)
            end
        end
        local suffix = target(h,w,s)
        local index = prefix..'sessionTasks:'..suffix
        redis.call('DEL',prefix..'latest:'..suffix)
        if redis.call('ZREM',index,r) == 1 and redis.call('ZCARD',index) > 0 then redis.call('RENAME',index,retired) end
    end
else
    renew(r)
end
return reply()
