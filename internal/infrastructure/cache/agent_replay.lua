-- 查询只结算已到期的任务，不续期机器、任务或会话锁。
if boot == '' then return {'missing'} end
settle(false)
local r = ARGV[3]
if op ~= 'latest' and not readable(r) then return {'missing'} end
-- 握手、XREAD 前后及阻塞写后的复核共用此入口，离线不返回已缓存的事件或摘要。
if not online then return {'conflict'} end
if op == 'latest' then
    local h,w,s = ARGV[3],ARGV[4],ARGV[5]
    r = redis.call('GET',prefix..'latest:'..target(h,w,s))
    if not r or not readable(r) then return {'ok'} end
    local v = redis.call('HMGET',taskKey(r),'harness','workspaceId','sessionId','action')
    if v[1] ~= h or v[2] ~= w or v[3] ~= s or (v[4] ~= 'send' and v[4] ~= 'create') then
        return {'ok'}
    end
end
local last = tonumber(redis.call('HGET',taskKey(r),'lastSeq'))
if redis.call('XLEN',prefix..'events:'..r) ~= last then
    if op == 'latest' then return {'ok'} end
    return {'missing'}
end
if op ~= 'latest' and tonumber(ARGV[4]) > last then return {'invalid'} end

-- 同一用户的所有实例共享名额。实例异常退出时由截止时间回收。
if op == 'subscribe' then
    local readers = prefix..'readers'
    local ttl = tonumber(ARGV[6])
    redis.call('ZREMRANGEBYSCORE',readers,'-inf',now)
    -- 同一请求的网络重试不再占位，也不延长原截止时间。
    if redis.call('ZSCORE',readers,ARGV[5]) then return {'ok'} end
    if redis.call('ZCARD',readers) >= tonumber(ARGV[7]) then return {'limited'} end
    redis.call('ZADD',readers,now+ttl,ARGV[5])
    redis.call('PEXPIRE',readers,ttl)
    return {'ok'}
end
return {'ok',summary(r)}
