-- 各入口共用同一用户槽、设备和 Redis 时钟，结算与后续读写不可分割。
local machines, m = KEYS[1], KEYS[2]
local op, id = ARGV[1], ARGV[2]
local prefix = machines:match('^(.*:)machines$')
local queue, active = prefix..'queue:'..id, prefix..'active:'..id
local clock = redis.call('TIME')
local now = clock[1]*1000 + math.floor(clock[2]/1000)
local leaseMs, maxTasks = 60000, 16

local function get(field)
    return redis.call('HGET',m,field) or ''
end
local boot = get('boot')
local seen = tonumber(get('seen')) or 0
local online = get('offline') ~= '1' and now-seen < leaseMs

local function heartbeat()
    local ttl = 7*86400
    redis.call('HSET',m,'seen',now)
    redis.call('EXPIRE',m,ttl)
    redis.call('ZADD',machines,now,id)
    redis.call('EXPIRE',machines,ttl)
    for _,h in ipairs({'codex:', 'pi:'}) do
        local catalog = get(h..'catalog')
        if catalog ~= '' then redis.call('EXPIRE',catalog,ttl) end
    end
    return {'ok',tostring(now),get('codex:revision'),get('pi:revision')}
end

local function taskKey(r)
    return prefix..'task:'..r
end

local function target(h,w,s)
    return id..':'..h..':'..w..':'..s
end

local function supports(raw,action)
    if type(raw.capabilities) ~= 'table' then return false end
    for _,cap in ipairs(raw.capabilities) do
        if cap == action then return true end
    end
    return false
end

-- 入队和实际交付分别检查可见快照，history 仍受两级能力约束。
local function targetError(h,w,s,action)
    local catalog = get(h..':catalog')
    if get(h..':status') ~= 'ready' then return 'conflict' end
    local available = redis.call('HGET',catalog,'workspace:'..w)
    if not available then return 'missing' end
    if s ~= '' then
        local raw = redis.call('HGET',catalog,'session:'..s)
        if not raw then return 'missing' end
        local session = cjson.decode(raw)
        if session.workspaceId ~= w then return 'missing' end
        if not supports(session,action) or (session.busy and action ~= 'history') then return 'conflict' end
    end
    if available ~= 'true' and action ~= 'history' then return 'conflict' end
    if not supports(cjson.decode(get(h..':summary')),action) then return 'conflict' end
end

local function summary(r)
    local v = redis.call('HMGET',taskKey(r),'action','machineId','harness','workspaceId','sessionId',
        'state','lastSeq','createdAt','updatedAt','reason')
    return cjson.encode({taskId=r,action=v[1],machineId=v[2],harness=v[3],workspaceId=v[4],sessionId=v[5],
        state=v[6],lastSeq=tonumber(v[7]),createdMs=tonumber(v[8]),updatedMs=tonumber(v[9]),reason=v[10] or ''})
end

-- 活动时预留租约过期后的回放窗口。终态只释放自己持有的锁。
local function retain(r,isActive)
    local t = taskKey(r)
    local v = redis.call('HMGET',t,'action','harness','workspaceId','sessionId')
    local seconds = v[1] == 'history' and 600 or 86400
    if isActive then seconds = seconds + leaseMs/1000 end
    redis.call('EXPIRE',t,seconds)
    redis.call('EXPIRE',prefix..'events:'..r,seconds)
    if v[4] == '' then return end
    local suffix = target(v[2],v[3],v[4])
    local lock = prefix..'lock:'..suffix
    if redis.call('GET',lock) == r then
        if isActive then redis.call('PEXPIREAT',lock,now+leaseMs) else redis.call('DEL',lock) end
    end
    local latest = prefix..'latest:'..suffix
    if redis.call('GET',latest) == r then redis.call('EXPIRE',latest,seconds) end
    local index = prefix..'sessionTasks:'..suffix
    redis.call('ZREMRANGEBYSCORE',index,'-inf',now)
    redis.call('ZADD',index,now+seconds*1000,r)
    redis.call('EXPIRE',index,86400+leaseMs/1000)
end

local function renew(r)
    redis.call('ZADD',active,now+leaseMs,r)
    redis.call('EXPIRE',active,86400+leaseMs/1000)
    retain(r,true)
end

local function removeActive(r)
    redis.call('ZREM',active,r)
    redis.call('ZREM',queue,r)
end

local function finish(r,state,reason)
    local t = taskKey(r)
    redis.call('HSET',t,'state',state,'reason',reason or '','updatedAt',now)
    redis.call('HDEL',t,'input')
    removeActive(r)
    retain(r,false)
end

local function failTask(r,reason)
    local seq = tonumber(redis.call('HGET',taskKey(r),'lastSeq'))+1
    local data = cjson.encode({taskId=r,seq=seq,type='error',reason=reason})
    redis.call('XADD',prefix..'events:'..r,seq..'-0','data',data)
    redis.call('HSET',taskKey(r),'lastSeq',seq)
    finish(r,reason == 'interrupted' and 'interrupted' or 'failed',reason)
end

-- active 的分数是排队或运行截止毫秒，只有下线和换批次会强制结算未过期任务。
local function settle(force)
    local due = redis.call('ZRANGEBYSCORE',active,'-inf',force and '+inf' or now,'WITHSCORES','LIMIT',0,maxTasks)
    for i=1,#due,2 do
        local r = due[i]
        local fields = redis.call('HMGET',taskKey(r),'machineId','state')
        if fields[1] ~= id then
            removeActive(r)
        elseif fields[2] == 'queued' then
            failTask(r,tonumber(due[i+1]) <= now and 'queue_timeout' or 'target_changed')
        elseif fields[2] == 'running' then
            failTask(r,'interrupted')
        else
            removeActive(r)
        end
    end
end
